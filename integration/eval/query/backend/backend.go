// Package backend measures the OTHER path a sketch-cached deployment takes
// when a multi-window range query arrives.
//
// Everything in the parent eval/query package compares in-process Go mechanisms
// against each other -- sm.EfficientMerge, sm.Merge, per-window EstimateString
// summed, sm.RangeEstimate -- at nanosecond scale, with zero I/O. That is one
// half of the decision. The other half is the engine's own exact evaluation
// over raw samples, which is what a query the sketch cache cannot answer gets.
// Both Prometheus and VictoriaMetrics expose /api/v1/query, so a single reader
// serves both; only the base URL and name differ.
//
// So this package is not a fifth and sixth entry in Figure 2's apples-to-apples
// comparison, and its numbers must never be read as "self-mending's algorithm
// is Nx faster than Prometheus's." It measures the two paths a deployment picks
// between:
//
//   - answer in-process from the warm tier -- what all of Figure 2 up to now
//     measures, a pure-CPU cost; versus
//   - fall back over HTTP to the real backend -- what this package measures, a
//     wall-clock system cost that includes TCP, HTTP, JSON serialisation and a
//     completely different storage engine's own query execution.
//
// The two are different kinds of number. Forcing them onto one nanosecond-scale
// axis would be misleading, which is why this produces its own CSV, its own
// figure (fig2d) and its own table section rather than extra lines on
// fig2a/fig2b/fig2c.
//
// # No width_diff axis
//
// The parent sweep varies three axes; this one varies two, windows and keys,
// and drops width_diff deliberately rather than by omission. Sketch width has
// no analog in how a real TSDB answers a query: a Count-Min sketch's counter
// array width is what a merge has to expand or remap, whereas Prometheus and
// VictoriaMetrics cost is driven by how many samples and series the range
// touches and how the index finds them. There is nothing for a width spread to
// vary on this side, so the column is absent from figure2_backends.csv on
// purpose.
//
// # Fewer points, fewer reps
//
// The in-process sweep is 60 points x 20 reps because each point costs
// nanoseconds. Each point here costs a real HTTP round trip on top of a real
// ingestion wait, so the default is 9 points (windows 1/4/16 x keys 1/64/512)
// x 10 timed reps. Ten is enough for a stable minimum: a round trip's
// distribution is a tight floor with a long tail of scheduler and GC
// interference, so the min converges within a handful of samples while the mean
// keeps drifting. MinTotalNs is the headline number here for the same reason it
// is in the parent package -- interference can only inflate a timing, never
// deflate it.
//
// # What is timed
//
// Only the QUERY phase. Each (windows) shape's synthetic data is pushed into
// each backend ONCE up front and then polled until the backend actually returns
// it (ingestion latency is not deterministic, so this waits on a condition
// rather than sleeping a fixed amount). The timed repetitions are then pure
// HTTP query round trips against already-ingested data. This mirrors the parent
// package's Config.Warmup at a coarser grain: ingest once, query many.
package backend

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/froot-netsys/self-mending/integration/eval/query"
)

// Backend names. Stable strings, because they are a CSV column.
const (
	Prometheus      = "prometheus"
	VictoriaMetrics = "victoriametrics"
)

// Target is one running backend to measure.
//
// BaseURL is the backend root (http://localhost:9090 for Prometheus,
// http://localhost:8428 for VictoriaMetrics). Both accept the Prometheus remote_write protocol at
// BaseURL + "/api/v1/write" and answer BaseURL + "/api/v1/query" identically,
// which is the whole reason one harness serves both.
type Target struct {
	Name    string
	BaseURL string
}

// DefaultTargets are the two backends at the ports eval/backends/run.sh starts
// them on, which are also the ports this repo's own configs point at.
func DefaultTargets() []Target {
	return []Target{
		{Name: Prometheus, BaseURL: "http://localhost:9090"},
		{Name: VictoriaMetrics, BaseURL: "http://localhost:8428"},
	}
}

// Config is one backend-comparison run.
type Config struct {
	// Workload is the SAME synthetic data model the in-process sweep uses. The
	// values pushed into each backend come from query.WindowValues, so both
	// halves of Figure 2 measure the same draws (see that function's doc).
	Workload query.WorkloadConfig

	// Windows and Keys are the two swept axes. There is no width-diff axis; see
	// this package's doc for why that is a decision rather than an omission.
	Windows []int
	Keys    []int

	Targets []Target

	// Reps is how many timed query round trips each (target, windows, keys)
	// triple gets. Warmup round trips run first and are discarded: the very
	// first query to a backend also pays for TCP connection setup and for
	// whatever index and chunk caches that backend fills on first touch, none
	// of which a steady-state fallback would pay again.
	Reps   int
	Warmup int

	// Metric is the metric name every synthetic sample is written under.
	Metric string

	// SampleIntervalMS is the wall-clock spacing between consecutive samples in
	// a shape's stream. The in-memory generator has no notion of real time, so
	// this is what maps it onto one: sample i of a shape lands at
	// EndMS - (total-1-i)*SampleIntervalMS, one tumbling window becomes
	// InsertsPerWindow*SampleIntervalMS of wall clock, and a windows=N query
	// becomes a count_over_time over that many real time buckets.
	//
	// 10ms is the default because it keeps even the widest
	// default shape (16 windows x 4000 samples) inside about 10 minutes of
	// wall clock -- comfortably within Prometheus's 1-hour head append window,
	// so backdated ingestion is never rejected as out of bounds.
	SampleIntervalMS int64

	// IngestLag is how far before now() the ingested range ENDS, and therefore
	// how far in the past every query is evaluated. It is not a settling delay
	// (readiness is polled, not slept): it exists because VictoriaMetrics only
	// makes samples visible to search once they are older than its own
	// -search.latencyOffset, 30s by default. Querying at now-IngestLag keeps
	// this harness backend-agnostic instead of retuning one backend's flags.
	IngestLag time.Duration

	// EndMS pins the end of the ingested range instead of deriving it from
	// now()-IngestLag. Zero means derive it. Tests set it; a real run does not.
	EndMS int64

	// WriteBatchSamples caps how many samples go into one remote_write request.
	WriteBatchSamples int

	// ReadyTimeout bounds the post-ingest poll; ReadyPoll is the interval
	// between attempts.
	ReadyTimeout time.Duration
	ReadyPoll    time.Duration

	HTTPTimeout time.Duration

	// AccuracyCheck turns on the verification side-report, off by default,
	// exactly as query.Config.AccuracyCheck does for the in-process sweep. It
	// adds two things to every row, both untimed and both computed once up
	// front, before a single query round trip is measured:
	//
	//   - the exact ground-truth count of the queried keys, replayed from the
	//     same draws, so the CSV states outright that each backend's
	//     count_over_time really did return the truth (it is an exact
	//     aggregate over stored samples, so it must), and the corresponding
	//     in-process sketch's checksum next to it, which must land at or above
	//     that truth because a Count-Min sketch never undershoots. That
	//     cross-check used to exist only as prose in a report; this makes it a
	//     column;
	//   - the in-process sketch's own unseen_error for the same workload.
	//     Prometheus and VictoriaMetrics have no analog and produce nothing of
	//     the kind -- they do not run a sketch. It is carried here strictly as
	//     "what self-mending's own diagnostic would have said about this
	//     workload", and every column name, doc and table says so.
	//
	// Off by default for the same reason as in the parent package: these rows
	// are a latency measurement, and building sketches to check an answer has
	// no business happening on the run that produces the paper's numbers.
	AccuracyCheck bool

	// Log, if set, receives one-line progress notes. Ingesting tens of
	// thousands of samples into two backends takes long enough that a silent
	// run looks hung.
	Log func(format string, args ...any)
}

// DefaultConfig is the 9-point, 10-rep sweep described in this package's doc.
func DefaultConfig() Config {
	return Config{
		Workload:          query.DefaultWorkloadConfig(),
		Windows:           []int{1, 4, 16},
		Keys:              []int{1, 64, 512},
		Targets:           DefaultTargets(),
		Reps:              10,
		Warmup:            2,
		Metric:            "smi_eval_samples",
		SampleIntervalMS:  10,
		IngestLag:         120 * time.Second,
		WriteBatchSamples: 5000,
		ReadyTimeout:      120 * time.Second,
		ReadyPoll:         250 * time.Millisecond,
		HTTPTimeout:       60 * time.Second,
	}
}

func (c Config) logf(format string, args ...any) {
	if c.Log != nil {
		c.Log(format, args...)
	}
}

func (c Config) validate() error {
	switch {
	case len(c.Targets) == 0:
		return errors.New("backend: Config.Targets is empty; nothing to measure")
	case len(c.Windows) == 0:
		return errors.New("backend: Config.Windows is empty")
	case len(c.Keys) == 0:
		return errors.New("backend: Config.Keys is empty")
	case c.Reps < 1:
		return fmt.Errorf("backend: Config.Reps must be at least 1, got %d", c.Reps)
	case c.Warmup < 0:
		return fmt.Errorf("backend: Config.Warmup must be non-negative, got %d", c.Warmup)
	case c.Metric == "":
		return errors.New("backend: Config.Metric is empty")
	case c.SampleIntervalMS < 1:
		return fmt.Errorf("backend: Config.SampleIntervalMS must be at least 1ms, got %d", c.SampleIntervalMS)
	case c.WriteBatchSamples < 1:
		return fmt.Errorf("backend: Config.WriteBatchSamples must be at least 1, got %d", c.WriteBatchSamples)
	case c.ReadyPoll <= 0:
		return errors.New("backend: Config.ReadyPoll must be positive")
	case c.Workload.InsertsPerWindow < 1:
		return errors.New("backend: Workload.InsertsPerWindow must be at least 1")
	}
	for _, t := range c.Targets {
		if t.Name == "" || t.BaseURL == "" {
			return fmt.Errorf("backend: target %+v needs both a name and a base URL", t)
		}
	}
	for _, w := range c.Windows {
		if w < 1 {
			return fmt.Errorf("backend: Config.Windows entry %d must be at least 1", w)
		}
	}
	for _, k := range c.Keys {
		if k < 1 {
			return fmt.Errorf("backend: Config.Keys entry %d must be at least 1", k)
		}
		if k > c.Workload.Domain {
			return fmt.Errorf("backend: Config.Keys entry %d exceeds Workload.Domain (%d): "+
				"there are not that many distinct keys to score", k, c.Workload.Domain)
		}
	}
	return nil
}

// Row is one (backend, windows, keys) measurement -- one data point of the
// fig2d table. It deliberately mirrors query.Row's shape (reps, mean, min,
// checksum) so the two tables read the same way, minus the columns that have no
// meaning here: there is no width_diff, and no merge/score/free split, because
// an HTTP round trip has no phases this side can see.
type Row struct {
	Backend string
	Windows int
	Keys    int

	Reps int

	// TotalNs is the mean wall-clock round trip: build the request, send it,
	// wait for the backend to execute the query, read and decode the response,
	// and sum the returned per-key counts. MinTotalNs is the fastest of the
	// repetitions and is the number to plot, for the same reason as in the
	// parent package. MaxTotalNs is reported because the mean-to-max spread on
	// a network path is far wider than on a pure-CPU one and hiding it would
	// misrepresent how these numbers behave.
	TotalNs    float64
	MinTotalNs float64
	MaxTotalNs float64

	// Checksum is the sum of every queried key's count, the same role
	// query.Row.Checksum plays. It will NOT equal the in-process checksum at
	// the same point, and is not supposed to: a real TSDB's count_over_time
	// over exactly the stored samples is the ground truth, while a Count-Min
	// sketch returns an upper bound on it. Reading them side by side is a check
	// that both halves ingested the same data, not an equality assertion.
	Checksum float64

	// Series is how many series the query matched. It is below Keys whenever a
	// queried key was never drawn in this shape's windows -- the tail of the
	// Zipf domain at small window counts -- in which case the TSDB has no
	// series for it at all while the sketch still returns an estimate.
	Series int

	// RangeSeconds is the count_over_time range this point queried:
	// windows x InsertsPerWindow x SampleIntervalMS.
	RangeSeconds float64
	// IngestedSamples is how many samples this shape put into the backend.
	IngestedSamples int
	// Query is the exact PromQL that was sent, truncated by nothing. It is in
	// the CSV so a reader can paste it into the backend and get the same answer.
	Query string

	// AccuracyChecked reports whether the fields below hold a measurement.
	// They are all zero, and absent from the CSV entirely, unless
	// Config.AccuracyCheck was set.
	AccuracyChecked bool

	// TrueTotal is the exact ground-truth count of the queried keys over this
	// shape's windows, replayed from the same draws that were written into the
	// backend. Checksum should equal it exactly: count_over_time is an exact
	// aggregate over stored samples, so a backend that disagrees either did not
	// ingest what this harness thinks it did or was queried over the wrong
	// range.
	TrueTotal float64

	// SketchChecksum is what self-mending's in-process sketch answers for the
	// SAME workload and the same key set, and SketchVsTruePct is how far above
	// TrueTotal that lands. The backends do not produce it -- it is the
	// in-process half of Figure 2 evaluated at this point, carried here so the
	// exact-vs-upper-bound comparison is a column rather than a claim in a
	// report. It must never be below TrueTotal.
	SketchChecksum  float64
	SketchVsTruePct float64

	// UnseenError and UnseenErrorEWMA are SELF-MENDING'S OWN collision-noise
	// diagnostic for this workload, not anything either backend measures or
	// could measure. A TSDB stores samples; it has no sub-sketch to probe and
	// no notion of phantom mass. These are here to answer "what would
	// self-mending's own diagnostic have said about the data these backends
	// were queried over", and for nothing else. See query.Accuracy's doc.
	UnseenError     float64
	UnseenErrorEWMA float64
}

// Run ingests every shape into every target once, waits for each to become
// queryable, then times the query round trips.
func Run(ctx context.Context, cfg Config) ([]Row, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	endMS := cfg.EndMS
	if endMS == 0 {
		endMS = time.Now().Add(-cfg.IngestLag).UnixMilli()
	}
	// A run id in the labels makes re-running against long-lived containers
	// safe: a second run writes fresh series rather than colliding with the
	// first run's samples at overlapping timestamps (which a TSDB would reject
	// as duplicates) or silently double-counting an overlapping range.
	runID := fmt.Sprintf("r%d", endMS)

	windows := dedupSorted(cfg.Windows)
	keys := dedupSorted(cfg.Keys)

	datasets := make(map[int]*Dataset, len(windows))
	for _, w := range windows {
		datasets[w] = BuildDataset(cfg, runID, w, endMS)
	}

	// The accuracy side-report, when it is on at all, is built entirely here:
	// before any container is written to, and long before any query round trip
	// is timed. It runs its own in-process sketches over the same draws, which
	// is real work -- and precisely why it is gated. Everything below is
	// untouched by the flag except for copying finished numbers onto finished
	// rows. See Config.AccuracyCheck.
	accuracy, err := measureAccuracy(cfg, windows, keys)
	if err != nil {
		return nil, err
	}

	var rows []Row
	for _, t := range cfg.Targets {
		rd := newReader(t, cfg.HTTPTimeout)
		wr := newWriter(t.BaseURL, cfg.HTTPTimeout)

		for _, w := range windows {
			d := datasets[w]
			start := time.Now()
			if err := wr.ingest(ctx, d, cfg.WriteBatchSamples); err != nil {
				return nil, fmt.Errorf("%s: ingesting %s: %w", t.Name, d.Shape, err)
			}
			cfg.logf("%s: wrote %d samples across %d series for %s in %s",
				t.Name, d.Samples, len(d.Series), d.Shape, time.Since(start).Round(time.Millisecond))
		}
		for _, w := range windows {
			d := datasets[w]
			start := time.Now()
			if err := waitQueryable(ctx, rd, cfg, d); err != nil {
				return nil, fmt.Errorf("%s: waiting for %s to become queryable: %w", t.Name, d.Shape, err)
			}
			cfg.logf("%s: %s queryable after %s", t.Name, d.Shape, time.Since(start).Round(time.Millisecond))
		}

		for _, w := range windows {
			d := datasets[w]
			for _, k := range keys {
				row, err := measure(ctx, rd, t.Name, cfg, d, k)
				if err != nil {
					return nil, fmt.Errorf("%s: querying %s at keys=%d: %w", t.Name, d.Shape, k, err)
				}
				cfg.logf("%s: windows=%d keys=%d min=%.3fms mean=%.3fms series=%d checksum=%.0f",
					t.Name, w, k, row.MinTotalNs/1e6, row.TotalNs/1e6, row.Series, row.Checksum)
				if a, ok := accuracy[shape{w, k}]; ok {
					row.AccuracyChecked = true
					row.TrueTotal = a.TrueTotal
					row.SketchChecksum = a.SketchChecksum
					row.SketchVsTruePct = query.OverestimatePct(a.SketchChecksum, a.TrueTotal)
					row.UnseenError = a.UnseenError
					row.UnseenErrorEWMA = a.UnseenErrorEWMA
					cfg.logf("%s: windows=%d keys=%d accuracy: exact=%.0f sketch=%.0f (%+.1f%%) unseen_error=%.4f",
						t.Name, w, k, a.TrueTotal, a.SketchChecksum,
						query.OverestimatePct(a.SketchChecksum, a.TrueTotal), a.UnseenError)
				}
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}

// measure runs one (target, shape, key count) point: Warmup discarded round
// trips, then Reps timed ones, reduced to a Row.
func measure(ctx context.Context, rd *reader, name string, cfg Config, d *Dataset, keyCount int) (Row, error) {
	expr := d.CountExpr(queriedKeys(keyCount))

	for i := 0; i < cfg.Warmup; i++ {
		if _, _, err := instant(ctx, rd, expr, d.EndMS); err != nil {
			return Row{}, fmt.Errorf("warm-up %d: %w", i, err)
		}
	}

	row := Row{
		Backend: name, Windows: d.Windows, Keys: keyCount, Reps: cfg.Reps,
		MinTotalNs:      math.MaxFloat64,
		RangeSeconds:    float64(d.RangeMS) / 1000,
		IngestedSamples: d.Samples,
		Query:           expr,
	}

	var totalNs float64
	for i := 0; i < cfg.Reps; i++ {
		start := time.Now()
		sum, series, err := instant(ctx, rd, expr, d.EndMS)
		elapsed := float64(time.Since(start).Nanoseconds())
		if err != nil {
			return Row{}, fmt.Errorf("repetition %d: %w", i, err)
		}
		totalNs += elapsed
		if elapsed < row.MinTotalNs {
			row.MinTotalNs = elapsed
		}
		if elapsed > row.MaxTotalNs {
			row.MaxTotalNs = elapsed
		}
		// Every repetition asks the same question of already-ingested,
		// immutable data, so a differing answer would mean the backend was
		// still absorbing writes -- which waitQueryable is there to rule out.
		// Recording the last is therefore recording all of them.
		row.Checksum, row.Series = sum, series
	}
	row.TotalNs = totalNs / float64(cfg.Reps)
	return row, nil
}

// shape identifies one (windows, keys) point of this sweep.
type shape struct{ windows, keys int }

// measureAccuracy builds the accuracy side-report for every point, or returns
// nil if the check is off.
//
// Returning nil rather than an empty map when disabled is deliberate: a nil map
// makes every lookup in Run miss, so the flag-off path never even reaches the
// assignment block, and the default run cannot pick up an accidentally-zero
// accuracy row.
//
// The ground truth these rows need already exists on the backend side --
// count_over_time IS the exact count. What does not exist on this side is a
// sketch: Prometheus and VictoriaMetrics do not run one. So this builds the
// corresponding in-process workload for each point through query.AccuracyFor,
// which fills real self-mending sketches from the identical draws that were
// written into the containers, and reads both its answer and its own
// unseen-error diagnostic off them.
//
// The points are taken at width_diff = 0. This side has no width axis to vary
// (see this package's doc), and uniform width is also the condition
// plot_backends.py already draws its in-process reference line from, so the two
// stay the same comparison.
func measureAccuracy(cfg Config, windows, keys []int) (map[shape]query.Accuracy, error) {
	if !cfg.AccuracyCheck {
		return nil, nil
	}
	out := make(map[shape]query.Accuracy, len(windows)*len(keys))
	for _, w := range windows {
		for _, k := range keys {
			a, err := query.AccuracyFor(cfg.Workload, query.Point{Windows: w, Keys: k, WidthDiff: 0})
			if err != nil {
				return nil, fmt.Errorf("accuracy check at windows=%d keys=%d: %w", w, k, err)
			}
			out[shape{w, k}] = a
		}
	}
	return out, nil
}

// queriedKeys is the same key set the in-process sweep scores: the head of the
// Zipf distribution, formatted through query.FormatKey so a value written here
// carries the identical label that value would hash to in a sketch.
func queriedKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = query.FormatKey(float64(i))
	}
	return keys
}

func dedupSorted(in []int) []int {
	seen := make(map[int]bool, len(in))
	out := make([]int, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out
}
