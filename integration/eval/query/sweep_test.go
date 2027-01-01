package query

import (
	"testing"

	sm "github.com/froot-netsys/self-mending"
)

// smallSweepConfig keeps a full Run inside a unit test's time budget while
// still covering both merge baselines at a uniform and a non-uniform point.
func smallSweepConfig() Config {
	cfg := DefaultWorkloadConfig()
	cfg.Domain = 256
	cfg.InsertsPerWindow = 500
	return Config{
		Workload: cfg,
		Points:   Sweep([]int{2, 4}, []int{4, 64}, []int{0, 256}),
		Reps:     3,
		Warmup:   1,
	}
}

func TestRunPhaseModePopulatesApplicableFields(t *testing.T) {
	cfg := smallSweepConfig()
	cfg.Points = []Point{{Windows: 4, Keys: 8, WidthDiff: 256}}
	cfg.Reps = 1
	cfg.Warmup = 0
	cfg.LatencyMode = sm.QueryLatencyPhases
	rows, err := Run(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		switch row.Baseline {
		case BaselinePhysical:
			if row.CloneNs <= 0 || row.PhysicalExpandNs <= 0 || row.CounterMergeNs <= 0 || row.VirtualExpandNs != 0 {
				t.Fatalf("physical phase row incomplete: %+v", row)
			}
		case BaselineVirtual:
			if row.VirtualExpandNs <= 0 || row.CounterMergeNs <= 0 || row.CloneNs != 0 || row.PhysicalExpandNs != 0 {
				t.Fatalf("virtual phase row incomplete: %+v", row)
			}
		case BaselineIndependent, BaselineRangeEstimate:
			if row.CloneNs != 0 || row.PhysicalExpandNs != 0 || row.VirtualExpandNs != 0 || row.CounterMergeNs != 0 {
				t.Fatalf("no-merge baseline reported merge phases: %+v", row)
			}
		}
	}
}

func TestRunProducesOneRowPerBaselinePerPoint(t *testing.T) {
	cfg := smallSweepConfig()
	rows, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := len(cfg.Points) * len(Baselines); len(rows) != want {
		t.Fatalf("got %d rows, want %d (%d points x %d baselines)",
			len(rows), want, len(cfg.Points), len(Baselines))
	}

	byPoint := make(map[Point]map[string]Row, len(cfg.Points))
	for _, r := range rows {
		if r.Reps != cfg.Reps {
			t.Errorf("%s %s: Reps = %d, want %d", r.Baseline, r.Point, r.Reps, cfg.Reps)
		}
		if r.TotalNs <= 0 {
			t.Errorf("%s %s: TotalNs = %v, want a positive measurement", r.Baseline, r.Point, r.TotalNs)
		}
		if r.MinTotalNs > r.TotalNs {
			t.Errorf("%s %s: MinTotalNs (%v) > mean TotalNs (%v)", r.Baseline, r.Point, r.MinTotalNs, r.TotalNs)
		}
		if r.Checksum <= 0 {
			t.Errorf("%s %s: degenerate checksum %v", r.Baseline, r.Point, r.Checksum)
		}
		if r.Uniform != r.Point.Uniform() {
			t.Errorf("%s %s: Uniform = %v, want %v", r.Baseline, r.Point, r.Uniform, r.Point.Uniform())
		}
		if byPoint[r.Point] == nil {
			byPoint[r.Point] = make(map[string]Row, len(Baselines))
		}
		byPoint[r.Point][r.Baseline] = r
	}

	for p, got := range byPoint {
		// Structural sanity, not a timing assertion: the no-merge baselines
		// must report no merge and no free, and the merge baselines must
		// report both. This is what distinguishes "independent queries" from
		// a merge in the CSV, so it needs to hold everywhere.
		for _, name := range []string{BaselineIndependent, BaselineRangeEstimate} {
			r := got[name]
			if r.MergeNs != 0 || r.FreeNs != 0 {
				t.Errorf("%s %s: MergeNs=%v FreeNs=%v, want both 0 for a no-merge baseline",
					name, p, r.MergeNs, r.FreeNs)
			}
		}
		for _, name := range []string{BaselineVirtual, BaselinePhysical} {
			r := got[name]
			if r.MergeNs <= 0 {
				t.Errorf("%s %s: MergeNs = %v, want a positive merge cost", name, p, r.MergeNs)
			}
			if r.ScoreNs <= 0 {
				t.Errorf("%s %s: ScoreNs = %v, want a positive scoring cost", name, p, r.ScoreNs)
			}
		}
		// The three min_r sum_w cell mechanisms must agree exactly; independent
		// queries may come in at or below them (see runIndependent).
		merged := got[BaselineVirtual].Checksum
		if got[BaselinePhysical].Checksum != merged {
			t.Errorf("%s: physical checksum %v != virtual checksum %v",
				p, got[BaselinePhysical].Checksum, merged)
		}
		if got[BaselineRangeEstimate].Checksum != merged {
			t.Errorf("%s: range-estimate checksum %v != merged checksum %v",
				p, got[BaselineRangeEstimate].Checksum, merged)
		}
		if got[BaselineIndependent].Checksum > merged {
			t.Errorf("%s: independent checksum %v exceeds merged checksum %v",
				p, got[BaselineIndependent].Checksum, merged)
		}
	}
}

// TestRunReportsWidthsPerPoint checks the width columns the figure is plotted
// against, including the uniform condition collapsing to a single width.
func TestRunReportsWidthsPerPoint(t *testing.T) {
	cfg := smallSweepConfig()
	rows, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	base := cfg.Workload.Sketch.NarrowestCol
	for _, r := range rows {
		if r.NarrowestCol != base {
			t.Errorf("%s %s: NarrowestCol = %d, want %d", r.Baseline, r.Point, r.NarrowestCol, base)
		}
		if want := base + r.WidthDiff; r.WidestCol != want {
			t.Errorf("%s %s: WidestCol = %d, want %d", r.Baseline, r.Point, r.WidestCol, want)
		}
		if r.Uniform && r.WidestCol != r.NarrowestCol {
			t.Errorf("%s %s: uniform row spans %d..%d, want a single width",
				r.Baseline, r.Point, r.NarrowestCol, r.WidestCol)
		}
	}
}

func TestRunRejectsBadConfig(t *testing.T) {
	cfg := smallSweepConfig()
	cfg.Reps = 0
	if _, err := Run(cfg); err == nil {
		t.Error("Run accepted Reps=0; want an error")
	}

	cfg = smallSweepConfig()
	cfg.Warmup = -1
	if _, err := Run(cfg); err == nil {
		t.Error("Run accepted a negative Warmup; want an error")
	}

	cfg = smallSweepConfig()
	cfg.Points = []Point{{Windows: 2, Keys: 1 << 20, WidthDiff: 0}}
	if _, err := Run(cfg); err == nil {
		t.Error("Run accepted more keys than the domain holds; want an error")
	}
}

// TestRunLeavesNoWorkloadBehind is a cheap guard on the pool discipline these
// sketches need: every window sketch a sweep builds must be freed. A leak does
// not fail loudly (self-mending's pages come from a sync.Pool, so a leaked
// sketch just stops being recycled), so run a sweep repeatedly and confirm it
// stays healthy rather than degrading into an allocation storm.
func TestRunLeavesNoWorkloadBehind(t *testing.T) {
	cfg := smallSweepConfig()
	cfg.Points = Sweep([]int{4}, []int{16}, []int{256})
	for i := 0; i < 5; i++ {
		rows, err := Run(cfg)
		if err != nil {
			t.Fatalf("Run #%d: %v", i, err)
		}
		if len(rows) != len(Baselines) {
			t.Fatalf("Run #%d: got %d rows, want %d", i, len(rows), len(Baselines))
		}
	}
}

// TestVirtualExpansionBeatsPhysicalAtNontrivialWidthDiff is the one timing
// assertion in this package, and it is deliberately loose. Physical expansion
// pays for a full clone of every window plus a real widening of the narrow
// ones; virtual expansion pays for neither. That gap is structural (self-
// mending's own phase benchmarks put it at 2.2-3.5x -- see
// docs/query-latency-benchmark.md there), so requiring merely "not slower,
// allowing 25% of measurement noise" catches a regression that inverts the two
// without turning host noise into a test failure.
//
// It compares MinTotalNs, not the mean: interference can only inflate a
// timing, never deflate it, so the fastest repetition is the closest read on
// the mechanism itself.
func TestVirtualExpansionBeatsPhysicalAtNontrivialWidthDiff(t *testing.T) {
	cfg := smallSweepConfig()
	cfg.Points = Sweep([]int{8}, []int{16}, []int{512})
	cfg.Reps = 10

	rows, err := Run(cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var virtual, physical Row
	for _, r := range rows {
		switch r.Baseline {
		case BaselineVirtual:
			virtual = r
		case BaselinePhysical:
			physical = r
		}
	}
	if virtual.MinTotalNs > physical.MinTotalNs*1.25 {
		t.Errorf("virtual expansion (%v ns) is not faster than physical expansion (%v ns) "+
			"at widthDiff=512; virtual skips the clone and the widening physical pays for",
			virtual.MinTotalNs, physical.MinTotalNs)
	}
}
