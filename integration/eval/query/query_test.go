package query

import (
	"math"
	"testing"

	sm "github.com/froot-netsys/self-mending"
)

// wideConfig gives every window far more columns than the test inserts
// distinct keys, so no key collides with another in any row of any window.
// Under those conditions all four baselines must return each key's EXACT
// count: a Count-Min cell that no other key ever touched holds that key's true
// total, whichever way the windows are combined. That is what makes
// TestBaselinesAgreeOnWellSeparatedKeys an assertion about the mechanisms
// rather than about hash luck.
func wideConfig() WorkloadConfig {
	cfg := DefaultWorkloadConfig()
	cfg.Sketch.NarrowestCol = 512
	cfg.Domain = 8
	cfg.InsertsPerWindow = 200
	cfg.Skew = 1.0
	return cfg
}

// countPerKey replays the same draw BuildWorkload uses, so a test can know the
// exact per-key totals across a range without asking a sketch. It mirrors
// BuildWorkload's loop deliberately: if the two ever diverge, the exactness
// tests below start failing, which is the intended alarm.
func countPerKey(t *testing.T, cfg WorkloadConfig, p Point) map[string]float64 {
	t.Helper()
	dist := newZipf(cfg.Domain, cfg.Skew)
	counts := make(map[string]float64, cfg.Domain)
	for idx := 0; idx < p.Windows; idx++ {
		rng := newRNG(cfg.Seed + int64(idx))
		for i := 0; i < cfg.InsertsPerWindow; i++ {
			counts[FormatKey(float64(dist.sample(rng)))]++
		}
	}
	return counts
}

func TestBaselinesAgreeOnWellSeparatedKeys(t *testing.T) {
	cfg := wideConfig()
	// A real width spread, so the merge baselines are actually exercising
	// expansion (physical) and remapping (virtual) rather than the trivial
	// equal-width path.
	p := Point{Windows: 4, Keys: 8, WidthDiff: 512}

	w, err := BuildWorkload(cfg, p)
	if err != nil {
		t.Fatalf("BuildWorkload: %v", err)
	}
	defer w.Close()

	truth := countPerKey(t, cfg, p)
	var wantChecksum float64
	for _, key := range w.Keys {
		wantChecksum += truth[key]
	}
	if wantChecksum <= 0 {
		t.Fatalf("degenerate fixture: no queried key was ever inserted")
	}

	for _, b := range Baselines {
		s, err := b.Run(w)
		if err != nil {
			t.Fatalf("%s: %v", b.Name, err)
		}
		if s.Checksum != wantChecksum {
			t.Errorf("%s checksum = %v, want the exact true total %v "+
				"(all four baselines must agree on the ESTIMATE for collision-free keys, "+
				"however much they differ in speed)", b.Name, s.Checksum, wantChecksum)
		}
	}
}

// TestMergeBaselinesAgreeExactly is the stronger claim: virtual expansion,
// physical expansion and RangeEstimate all compute min_r sum_w cell, so they
// must agree to the last bit even in a narrow, collision-heavy workload where
// none of them is exact.
func TestMergeBaselinesAgreeExactly(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	cfg.Sketch.NarrowestCol = 64 // deliberately far too narrow: guarantees collisions
	cfg.Sketch.GlobalMinCol = 32
	cfg.Domain = 512
	cfg.InsertsPerWindow = 2000

	for _, p := range Sweep([]int{1, 3, 8}, []int{64}, []int{0, 64, 256}) {
		w, err := BuildWorkload(cfg, p)
		if err != nil {
			t.Fatalf("BuildWorkload(%s): %v", p, err)
		}

		virtual, err := runVirtual(w)
		if err != nil {
			t.Fatalf("%s virtual: %v", p, err)
		}
		physical, err := runPhysical(w)
		if err != nil {
			t.Fatalf("%s physical: %v", p, err)
		}
		rangeEst, err := runRangeEstimate(w)
		if err != nil {
			t.Fatalf("%s range-estimate: %v", p, err)
		}

		if virtual.Checksum != physical.Checksum {
			t.Errorf("%s: virtual checksum %v != physical checksum %v; "+
				"virtual and physical expansion must be numerically identical, only faster/slower",
				p, virtual.Checksum, physical.Checksum)
		}
		if rangeEst.Checksum != virtual.Checksum {
			t.Errorf("%s: range-estimate checksum %v != merged checksum %v; "+
				"RangeEstimate computes the same min_r sum_w cell a merge does",
				p, rangeEst.Checksum, virtual.Checksum)
		}
		if virtual.Checksum <= 0 {
			t.Errorf("%s: degenerate checksum %v", p, virtual.Checksum)
		}
		w.Close()
	}
}

// TestIndependentQueriesNeverExceedMergedEstimate pins the accuracy relation
// the two no-merge baselines differ by, and the reason runIndependent must not
// be implemented with RangeEstimate: independent queries sum per-window minima
// (sum_w min_r cell) while every merge takes the minimum of the sums
// (min_r sum_w cell), and a sum of minima never exceeds the minimum of the sums.
// Both remain upper bounds on the truth.
func TestIndependentQueriesNeverExceedMergedEstimate(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	cfg.Sketch.NarrowestCol = 64 // narrow enough that collisions actually separate the two
	cfg.Sketch.GlobalMinCol = 32
	cfg.Domain = 512
	cfg.InsertsPerWindow = 2000

	p := Point{Windows: 8, Keys: 128, WidthDiff: 128}
	w, err := BuildWorkload(cfg, p)
	if err != nil {
		t.Fatalf("BuildWorkload: %v", err)
	}
	defer w.Close()

	truth := countPerKey(t, cfg, p)
	sawGap := false
	for _, key := range w.Keys {
		var independent float64
		for i := range w.Sketches {
			independent += w.Sketches[i].EstimateString(key)
		}
		merged := sm.RangeEstimate(key, w.Sketches) // == the merged estimate; see runRangeEstimate

		if independent > merged {
			t.Errorf("key %q: independent estimate %v > merged estimate %v; "+
				"sum of per-row minima must never exceed the minimum of the summed rows",
				key, independent, merged)
		}
		if independent < truth[key] {
			t.Errorf("key %q: independent estimate %v < true count %v; a CMS must never undershoot",
				key, independent, truth[key])
		}
		if independent < merged {
			sawGap = true
		}
	}
	if !sawGap {
		t.Error("no key showed independent < merged; the fixture is too wide to separate " +
			"the two estimators, so this test proved nothing")
	}
}

func TestWindowWidthsSpanTheRequestedDifference(t *testing.T) {
	cfg := DefaultSketchConfig()

	widths := WindowWidths(cfg, 5, 512)
	if got, want := widths[0], cfg.NarrowestCol; got != want {
		t.Errorf("narrowest width = %d, want %d", got, want)
	}
	if got, want := widths[len(widths)-1], cfg.NarrowestCol+512; got != want {
		t.Errorf("widest width = %d, want %d", got, want)
	}
	for i := 1; i < len(widths); i++ {
		if widths[i] < widths[i-1] {
			t.Errorf("widths not monotonically increasing: %v", widths)
		}
	}
	for i, col := range widths {
		if col%cfg.NumSubSketches != 0 {
			t.Errorf("width[%d] = %d is not divisible by NumSubSketches=%d", i, col, cfg.NumSubSketches)
		}
	}
}

// TestUniformWidthDiffGivesEqualWidths pins the plan's "Uniform CMS merge"
// baseline to what it actually is here: a sweep condition, not a mechanism.
func TestUniformWidthDiffGivesEqualWidths(t *testing.T) {
	cfg := DefaultSketchConfig()
	widths := WindowWidths(cfg, 8, 0)
	for i, col := range widths {
		if col != cfg.NarrowestCol {
			t.Errorf("uniform width[%d] = %d, want every window at %d", i, col, cfg.NarrowestCol)
		}
	}
	if !(Point{Windows: 8, WidthDiff: 0}).Uniform() {
		t.Error("Point{WidthDiff: 0}.Uniform() = false, want true")
	}
	if (Point{Windows: 8, WidthDiff: 64}).Uniform() {
		t.Error("Point{WidthDiff: 64}.Uniform() = true, want false")
	}
}

func TestBuildWorkloadShapesAndKeys(t *testing.T) {
	cfg := DefaultWorkloadConfig()
	p := Point{Windows: 4, Keys: 16, WidthDiff: 256}

	w, err := BuildWorkload(cfg, p)
	if err != nil {
		t.Fatalf("BuildWorkload: %v", err)
	}
	defer w.Close()

	if len(w.Sketches) != p.Windows {
		t.Fatalf("got %d window sketches, want %d", len(w.Sketches), p.Windows)
	}
	if len(w.Keys) != p.Keys {
		t.Fatalf("got %d query keys, want %d", len(w.Keys), p.Keys)
	}
	if w.NarrowestCol != cfg.Sketch.NarrowestCol {
		t.Errorf("NarrowestCol = %d, want %d", w.NarrowestCol, cfg.Sketch.NarrowestCol)
	}
	if want := cfg.Sketch.NarrowestCol + p.WidthDiff; w.WidestCol != want {
		t.Errorf("WidestCol = %d, want %d", w.WidestCol, want)
	}
	for i := range w.Sketches {
		total := w.Sketches[i].SubSketchCol() * w.Sketches[i].NumSubSketches()
		if total < w.NarrowestCol || total > w.WidestCol {
			t.Errorf("window %d width %d outside [%d, %d]", i, total, w.NarrowestCol, w.WidestCol)
		}
		if got := w.Sketches[i].Row(); got != cfg.Sketch.Row {
			t.Errorf("window %d row = %d, want %d", i, got, cfg.Sketch.Row)
		}
	}
	// Every queried key must actually have been inserted, or the sweep point
	// would be timing lookups of nothing.
	for _, key := range w.Keys {
		if est := sm.RangeEstimate(key, w.Sketches); est <= 0 {
			t.Errorf("query key %q estimates to %v; expected a heavy hitter", key, est)
		}
	}
}

func TestBuildWorkloadRejectsBadConfigs(t *testing.T) {
	base := DefaultWorkloadConfig()
	okPoint := Point{Windows: 2, Keys: 4, WidthDiff: 0}

	cases := []struct {
		name  string
		cfg   func(WorkloadConfig) WorkloadConfig
		point Point
	}{
		{"zero windows", nil, Point{Windows: 0, Keys: 4}},
		{"zero keys", nil, Point{Windows: 2, Keys: 0}},
		{"negative width diff", nil, Point{Windows: 2, Keys: 4, WidthDiff: -8}},
		{"more keys than domain", func(c WorkloadConfig) WorkloadConfig {
			c.Domain = 2
			return c
		}, Point{Windows: 2, Keys: 64}},
		{"narrowest below global min col", func(c WorkloadConfig) WorkloadConfig {
			c.Sketch.NarrowestCol = 16
			c.Sketch.GlobalMinCol = 64
			return c
		}, okPoint},
		{"global min col indivisible by sub-sketches", func(c WorkloadConfig) WorkloadConfig {
			c.Sketch.GlobalMinCol = 65
			return c
		}, okPoint},
		{"widest beyond self-mending's column cap", nil,
			Point{Windows: 2, Keys: 4, WidthDiff: sm.CM_COL_NO * 2}},
		{"no inserts", func(c WorkloadConfig) WorkloadConfig {
			c.InsertsPerWindow = 0
			return c
		}, okPoint},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			if tc.cfg != nil {
				cfg = tc.cfg(base)
			}
			w, err := BuildWorkload(cfg, tc.point)
			if err == nil {
				w.Close()
				t.Fatalf("BuildWorkload accepted %s; want an error", tc.name)
			}
		})
	}
}

func TestSweepIsTheCrossProduct(t *testing.T) {
	points := Sweep([]int{1, 4}, []int{8, 64}, []int{0, 128})
	if len(points) != 8 {
		t.Fatalf("Sweep produced %d points, want 8", len(points))
	}
	seen := make(map[Point]bool, len(points))
	uniform := 0
	for _, p := range points {
		if seen[p] {
			t.Errorf("duplicate point %s", p)
		}
		seen[p] = true
		if p.Uniform() {
			uniform++
		}
	}
	if uniform != 4 {
		t.Errorf("got %d uniform (widthDiff=0) points, want 4", uniform)
	}
}

func TestBaselineByName(t *testing.T) {
	for _, want := range []string{BaselineVirtual, BaselinePhysical, BaselineIndependent, BaselineRangeEstimate} {
		b, ok := BaselineByName(want)
		if !ok {
			t.Fatalf("BaselineByName(%q): not found", want)
		}
		if b.Name != want {
			t.Errorf("BaselineByName(%q).Name = %q", want, b.Name)
		}
	}
	if _, ok := BaselineByName("uniform-cms-merge"); ok {
		t.Error("uniform CMS merge must NOT be a Baselines entry: it is the WidthDiff==0 " +
			"condition of the sweep, applied to the two merge baselines")
	}
	plan := 0
	for _, b := range Baselines {
		if b.Plan {
			plan++
		}
	}
	if plan != 3 {
		t.Errorf("got %d plan-named baselines, want 3 (the plan's fourth, uniform merge, is a sweep condition)", plan)
	}
}

func TestZipfIsSkewedAndNormalised(t *testing.T) {
	z := newZipf(64, 1.5)
	if got := z.cdf[len(z.cdf)-1]; math.Abs(got-1) > 1e-9 {
		t.Errorf("cdf does not reach 1: got %v", got)
	}
	rng := newRNG(7)
	counts := make([]int, 64)
	for i := 0; i < 20000; i++ {
		counts[z.sample(rng)]++
	}
	if counts[0] <= counts[63] {
		t.Errorf("skew=1.5 should make value 0 far more frequent than value 63: %d vs %d",
			counts[0], counts[63])
	}

	uniform := newZipf(64, 0)
	for i := 1; i < len(uniform.cdf); i++ {
		step := uniform.cdf[i] - uniform.cdf[i-1]
		if math.Abs(step-1.0/64) > 1e-9 {
			t.Errorf("skew=0 should be uniform; step at %d = %v", i, step)
		}
	}
}
