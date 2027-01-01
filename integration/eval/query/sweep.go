package query

import (
	"fmt"
	"math"
	"time"

	sm "github.com/froot-netsys/self-mending"
)

// Config is one Figure 2 run: the synthetic workload every sweep point is
// built from, the points themselves, and how many times each measurement is
// repeated.
type Config struct {
	Workload WorkloadConfig
	Points   []Point

	// Reps is how many timed repetitions each (point, baseline) pair gets.
	// Every repetition runs against the SAME Workload, so repetition-to-
	// repetition spread is measurement noise and nothing else.
	Reps int
	// Warmup repetitions run before the timed ones and are discarded. They
	// matter more here than in a typical microbenchmark: self-mending's
	// counter pages come from a shared pool, so the very first merge of a run
	// pays for pages that every later merge gets back for free. Timing that
	// first merge would report a pool-warming cost as a merge cost.
	Warmup int
	// LatencyMode selects caller-visible timing. EndToEnd is the default;
	// Phases additionally records merge internals. Disabled is accepted for
	// control runs while the harness still measures its outer total.
	LatencyMode sm.QueryLatencyMode

	// AccuracyCheck turns on the verification side-report described in
	// Accuracy's doc: ground truth for the queried keys, and self-mending's own
	// unseen-error diagnostic, per sweep point.
	//
	// It is OFF BY DEFAULT, and that is the point of it being a flag at all.
	// The two uses are mutually exclusive:
	//
	//   - ON, to check that the queries this figure times returned correct-ish
	//     answers -- a debug signal, not a result.
	//   - OFF, for the numbers that go in the paper. Figure 2 measures query
	//     latency, and nothing that exists only to verify correctness may cost
	//     the measurement anything.
	//
	// So this must stay a strictly outer-level switch. Nothing it enables may
	// ever appear inside measure's repetition loop or inside any Baseline.Run:
	// the whole accuracy pass happens once per point, before the timed section,
	// and Run's default path does not build so much as the ground-truth map.
	// Turning it on adds columns to the output; turning it off leaves the run
	// bit-for-bit the run it would have been without this field existing.
	AccuracyCheck bool
}

// DefaultConfig is a sweep over all three axes the plan asks to vary, at a
// workload wide enough for the largest key count in it.
func DefaultConfig() Config {
	return Config{
		Workload: DefaultWorkloadConfig(),
		Points:   Sweep([]int{1, 2, 4, 8, 16}, []int{1, 8, 64, 512}, []int{0, 128, 512}),
		Reps:     20,
		Warmup:   3,
	}
}

// Sweep is the cross product of the plan's three axes -- queried windows,
// queried keys, and the width difference between the queried CMSs -- in a
// stable order.
//
// Include 0 in widthDiffs to get the plan's "Uniform CMS merge" baseline; it
// is a condition of this sweep rather than an entry in Baselines (see Point).
func Sweep(windows, keys, widthDiffs []int) []Point {
	points := make([]Point, 0, len(windows)*len(keys)*len(widthDiffs))
	for _, w := range windows {
		for _, k := range keys {
			for _, d := range widthDiffs {
				points = append(points, Point{Windows: w, Keys: k, WidthDiff: d})
			}
		}
	}
	return points
}

// Row is one (sweep point, baseline) measurement -- one data point of the
// Figure 2 table. Durations are reported in nanoseconds, as floats, because
// they are means.
type Row struct {
	Baseline string
	// PlanBaseline is false for the one reported mechanism that is not one of
	// the evaluation plan's four named baselines (RangeEstimate).
	PlanBaseline bool
	Point
	// Uniform marks the WidthDiff == 0 rows: the plan's "Uniform CMS merge"
	// baseline, realised as a sweep condition over the merge baselines rather
	// than as a separate mechanism.
	Uniform bool

	NarrowestCol int
	WidestCol    int

	Reps    int
	MergeNs float64 // mean
	ScoreNs float64 // mean
	FreeNs  float64 // mean
	TotalNs float64 // mean; MergeNs+ScoreNs+FreeNs up to rounding

	// MinTotalNs is the fastest of the repetitions. It is the noise-robust
	// summary of the same measurement: timing can only be inflated by
	// interference (a GC cycle, another tenant on the host), never deflated,
	// so the minimum is the closest estimate of the mechanism's own cost and
	// the mean-vs-min gap is a direct read on how noisy the host was.
	MinTotalNs                                 float64
	CloneNs, PhysicalExpandNs, VirtualExpandNs float64
	AccumulatorNs, CounterMergeNs              float64

	// Checksum is the sum of every queried key's estimate. The two merge
	// baselines and RangeEstimate must produce identical checksums at the same
	// point; independent queries may legitimately come in lower (see
	// runIndependent). A checksum of 0 means the point never touched a
	// populated key and the row is degenerate.
	Checksum float64

	// AccuracyChecked reports whether the fields below hold a measurement.
	// They are all zero, and absent from the CSV entirely, unless
	// Config.AccuracyCheck was set -- see that field and Accuracy's doc.
	AccuracyChecked bool
	// TrueTotal is the exact ground-truth count of the queried keys over this
	// point's windows, and ChecksumVsTruePct is how far above it this row's
	// Checksum landed, in percent. A Count-Min sketch never undershoots, so
	// ChecksumVsTruePct is >= 0 on every row.
	TrueTotal         float64
	ChecksumVsTruePct float64
	// UnseenError and UnseenErrorEWMA are self-mending's own collision-noise
	// diagnostic for this point's windows -- no ground truth involved. They are
	// a property of the sweep point's sketches, so all four baselines at a
	// point carry the same pair.
	UnseenError     float64
	UnseenErrorEWMA float64
}

// Run executes the whole sweep: for each point, build the workload once, then
// measure every baseline against it.
//
// One workload per point, shared by every baseline, is the load-bearing choice
// here. Rebuilding it per baseline would give each one a differently populated
// (though identically shaped) set of sketches, and the checksum agreement that
// makes a sweep verifiable -- see Row.Checksum -- would no longer hold. No
// baseline mutates the workload, so sharing is safe (see Workload's doc).
//
// If Config.AccuracyCheck is set, one extra pass runs per point, between
// building the workload and timing anything against it. That is the only place
// it runs. measure and every Baseline.Run below are reached identically whether
// the flag is set or not, and do not know it exists.
func Run(cfg Config) ([]Row, error) {
	if cfg.Reps < 1 {
		return nil, fmt.Errorf("query: Config.Reps must be at least 1, got %d", cfg.Reps)
	}
	if cfg.Warmup < 0 {
		return nil, fmt.Errorf("query: Config.Warmup must be non-negative, got %d", cfg.Warmup)
	}

	var rows []Row
	for _, p := range cfg.Points {
		w, err := BuildWorkload(cfg.Workload, p)
		if err != nil {
			return nil, fmt.Errorf("building workload for %s: %w", p, err)
		}
		// The accuracy side-report, when it is on at all, is computed exactly
		// here: once per point, from the workload alone, before any baseline is
		// timed against it. Everything below is then untouched by the flag
		// except for copying already-computed numbers onto the finished rows.
		// See Config.AccuracyCheck.
		var acc Accuracy
		if cfg.AccuracyCheck {
			acc = MeasureAccuracy(cfg.Workload, p, w)
		}

		for _, b := range Baselines {
			row, err := measure(b, w, p, cfg)
			if err != nil {
				_ = w.Close()
				return nil, fmt.Errorf("%s at %s: %w", b.Name, p, err)
			}
			if cfg.AccuracyCheck {
				row.AccuracyChecked = true
				row.TrueTotal = acc.TrueTotal
				row.UnseenError = acc.UnseenError
				row.UnseenErrorEWMA = acc.UnseenErrorEWMA
				row.ChecksumVsTruePct = OverestimatePct(row.Checksum, acc.TrueTotal)
			}
			rows = append(rows, row)
		}
		if err := w.Close(); err != nil {
			return nil, fmt.Errorf("closing workload for %s: %w", p, err)
		}
	}
	return rows, nil
}

// measure runs one baseline against one workload cfg.Warmup + cfg.Reps times
// and reduces the timed repetitions to a Row.
func measure(b Baseline, w *Workload, p Point, cfg Config) (Row, error) {
	mode := cfg.LatencyMode
	if mode == sm.QueryLatencyDisabled {
		mode = sm.QueryLatencyEndToEnd
	}
	for i := 0; i < cfg.Warmup; i++ {
		if _, err := runBaseline(b, w, mode); err != nil {
			return Row{}, err
		}
	}

	row := Row{
		Baseline: b.Name, PlanBaseline: b.Plan, Point: p, Uniform: p.Uniform(),
		NarrowestCol: w.NarrowestCol, WidestCol: w.WidestCol,
		Reps: cfg.Reps, MinTotalNs: math.MaxFloat64,
	}

	var mergeSum, scoreSum, freeSum, totalSum time.Duration
	var cloneSum, physicalExpandSum, virtualExpandSum, accumulatorSum, counterMergeSum time.Duration
	for i := 0; i < cfg.Reps; i++ {
		s, err := runBaseline(b, w, mode)
		if err != nil {
			return Row{}, err
		}
		mergeSum += s.Merge
		scoreSum += s.Score
		freeSum += s.Free
		totalSum += s.Total
		cloneSum += s.Clone
		physicalExpandSum += s.PhysicalExpand
		virtualExpandSum += s.VirtualExpand
		accumulatorSum += s.Accumulator
		counterMergeSum += s.CounterMerge
		if ns := float64(s.Total.Nanoseconds()); ns < row.MinTotalNs {
			row.MinTotalNs = ns
		}
		// Every repetition scores the same keys against the same sketches, so
		// a differing checksum would mean a baseline mutated the workload --
		// which none may do (see Workload's doc). Recording the last is
		// therefore recording all of them.
		row.Checksum = s.Checksum
	}

	reps := float64(cfg.Reps)
	row.MergeNs = float64(mergeSum.Nanoseconds()) / reps
	row.ScoreNs = float64(scoreSum.Nanoseconds()) / reps
	row.FreeNs = float64(freeSum.Nanoseconds()) / reps
	row.TotalNs = float64(totalSum.Nanoseconds()) / reps
	row.CloneNs = float64(cloneSum.Nanoseconds()) / reps
	row.PhysicalExpandNs = float64(physicalExpandSum.Nanoseconds()) / reps
	row.VirtualExpandNs = float64(virtualExpandSum.Nanoseconds()) / reps
	row.AccumulatorNs = float64(accumulatorSum.Nanoseconds()) / reps
	row.CounterMergeNs = float64(counterMergeSum.Nanoseconds()) / reps
	return row, nil
}
