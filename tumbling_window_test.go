package self_mending

import (
	"math/rand"
	"strconv"
	"testing"
)

func baseConfig() TumblingConfig {
	return TumblingConfig{
		WindowSize:      100,
		Origin:          0,
		Row:             4,
		Seed:            testSeed,
		SplitSeed:       0x1234,
		InitCol:         64,
		Retain:          3,
		GlobalMinCMSCol: 16,
	}
}

func newManager(t *testing.T, cfg TumblingConfig) *TumblingWindowManager {
	t.Helper()
	m, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatalf("NewTumblingWindowManager: %v", err)
	}
	return m
}

func TestConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*TumblingConfig)
	}{
		{"zero window", func(c *TumblingConfig) { c.WindowSize = 0 }},
		{"zero row", func(c *TumblingConfig) { c.Row = 0 }},
		{"zero initcol", func(c *TumblingConfig) { c.InitCol = 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseConfig()
			tc.mut(&cfg)
			if _, err := NewTumblingWindowManager(cfg); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestDefaultsApplied(t *testing.T) {
	m := newManager(t, baseConfig())
	if m.cfg.MaxCol != 2*CM_COL_NO {
		t.Errorf("MaxCol default = %d, want %d", m.cfg.MaxCol, 2*CM_COL_NO)
	}
	if m.cfg.TargetError != 1.0 {
		t.Errorf("TargetError default = %v, want 1.0", m.cfg.TargetError)
	}
	if m.cfg.Key == nil || m.cfg.Adapt == nil {
		t.Errorf("Key/Adapt defaults not filled")
	}
}

func TestRoutingByTimestamp(t *testing.T) {
	m := newManager(t, baseConfig())
	// Window 0 = [0,100): insert the value 5 three times.
	for _, ts := range []int64{0, 10, 99} {
		if err := m.Insert("s", ts, 5); err != nil {
			t.Fatal(err)
		}
	}
	w, ok := m.CurrentWindow("s")
	if !ok || w.Index() != 0 {
		t.Fatalf("expected current window index 0, got %v ok=%v", w, ok)
	}
	if w.Samples() != 3 {
		t.Fatalf("samples = %d, want 3", w.Samples())
	}
	key := strconv.FormatFloat(5, 'g', -1, 64)
	if got := w.Estimate(key); got != 3 {
		t.Fatalf("Estimate = %v, want 3", got)
	}
}

func TestWindowAdvanceAndQueryHistory(t *testing.T) {
	m := newManager(t, baseConfig())
	key := strconv.FormatFloat(7, 'g', -1, 64)

	// Two samples in window 0, then cross into window 2 (skipping window 1).
	if err := m.Insert("s", 0, 7); err != nil {
		t.Fatal(err)
	}
	if err := m.Insert("s", 50, 7); err != nil {
		t.Fatal(err)
	}
	if err := m.Insert("s", 210, 7); err != nil { // window 2 = [200,300)
		t.Fatal(err)
	}

	cur, _ := m.CurrentWindow("s")
	if cur.Index() != 2 {
		t.Fatalf("current index = %d, want 2", cur.Index())
	}

	// Closed window 0 must still be queryable by a timestamp inside it.
	got, ok := m.EstimateAt("s", key, 25)
	if !ok || got != 2 {
		t.Fatalf("historical count at t=25 = %v ok=%v, want 2", got, ok)
	}
	// Window 1 was never opened (gap); a timestamp there has no window.
	if _, ok := m.EstimateAt("s", key, 150); ok {
		t.Fatalf("expected no window for skipped index 1")
	}
}

func TestRingEviction(t *testing.T) {
	cfg := baseConfig()
	cfg.Retain = 2
	m := newManager(t, cfg)

	// Open windows 0..4 by inserting one sample each, then a final sample in
	// window 5 to close window 4. After this, only windows 4 (cur) and 3,? are
	// retained — Retain=2 closed windows => indices 3 and 4 closed... track count.
	for idx := int64(0); idx <= 5; idx++ {
		if err := m.Insert("s", idx*100+1, 1); err != nil {
			t.Fatal(err)
		}
	}
	s := m.series["s"]
	if len(s.closed) != 2 {
		t.Fatalf("retained closed windows = %d, want 2", len(s.closed))
	}
	// The two retained closed windows must be the most recent ones (3 and 4).
	if s.closed[0].Index() != 3 || s.closed[1].Index() != 4 {
		t.Fatalf("retained indices = %d,%d, want 3,4", s.closed[0].Index(), s.closed[1].Index())
	}
	if cur, _ := m.CurrentWindow("s"); cur.Index() != 5 {
		t.Fatalf("current index = %d, want 5", cur.Index())
	}
}

func TestLatePolicyDrop(t *testing.T) {
	m := newManager(t, baseConfig())
	if err := m.Insert("s", 250, 1); err != nil { // window 2
		t.Fatal(err)
	}
	if err := m.Insert("s", 50, 1); err != nil { // late -> dropped
		t.Fatalf("drop policy should not error: %v", err)
	}
	if m.DroppedLate("s") != 1 {
		t.Fatalf("DroppedLate = %d, want 1", m.DroppedLate("s"))
	}
}

func TestLatePolicyError(t *testing.T) {
	cfg := baseConfig()
	cfg.LatePolicy = LateError
	m := newManager(t, cfg)
	if err := m.Insert("s", 250, 1); err != nil {
		t.Fatal(err)
	}
	if err := m.Insert("s", 50, 1); err == nil {
		t.Fatalf("expected error for late sample under LateError")
	}
	if m.DroppedLate("s") != 1 {
		t.Fatalf("DroppedLate = %d, want 1", m.DroppedLate("s"))
	}
}

func TestKeyFuncCustom(t *testing.T) {
	cfg := baseConfig()
	// Key everything to a constant so all samples collide on one key.
	cfg.Key = func(_ string, _ int64, _ float64) string { return "K" }
	m := newManager(t, cfg)
	for i := 0; i < 5; i++ {
		if err := m.Insert("s", int64(i), float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := m.Estimate("s", "K"); got != 5 {
		t.Fatalf("Estimate(K) = %v, want 5", got)
	}
}

// TestAdaptGrowsUnderCollision feeds a high-cardinality stream into a tiny
// window so the unseen-error estimate is large, and asserts the next window's
// width grows.
func TestAdaptGrowsUnderCollision(t *testing.T) {
	cfg := baseConfig()
	cfg.InitCol = 8 // tiny -> heavy collisions
	cfg.GlobalMinCMSCol = 8
	cfg.MaxCol = 4096
	cfg.TargetError = 1.0
	m := newManager(t, cfg)

	// Window 0: many distinct keys -> collisions -> high unseen error.
	for i := 0; i < 2000; i++ {
		if err := m.Insert("s", 0, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	// Cross into window 1 to trigger close+adapt.
	if err := m.Insert("s", 100, 0); err != nil {
		t.Fatal(err)
	}
	cur, _ := m.CurrentWindow("s")
	if cur.stats().Col <= cfg.InitCol {
		t.Fatalf("expected widened next window (>%d), got %d", cfg.InitCol, cur.stats().Col)
	}
}

// TestAdaptShrinksWhenClean feeds a single repeated key so unseen error stays
// ~0, and asserts the next window's width shrinks.
func TestAdaptShrinksWhenClean(t *testing.T) {
	cfg := baseConfig()
	cfg.InitCol = 256
	cfg.TargetError = 1.0
	m := newManager(t, cfg)

	for i := 0; i < 100; i++ {
		if err := m.Insert("s", 0, 42); err != nil { // one key, no collisions
			t.Fatal(err)
		}
	}
	if err := m.Insert("s", 100, 42); err != nil {
		t.Fatal(err)
	}
	cur, _ := m.CurrentWindow("s")
	if cur.stats().Col >= cfg.InitCol {
		t.Fatalf("expected shrunk next window (<%d), got %d", cfg.InitCol, cur.stats().Col)
	}
}

// TestProportionalControllerFactor checks the dynamic grow/shrink factor: above
// target the next width is roughly col*(error/target), below target it shrinks
// by the same ratio, and an empty/zero-target window holds.
func TestProportionalControllerFactor(t *testing.T) {
	c := proportionalErrController{target: 2.0, minFactor: 0.1, maxFactor: 10}
	cases := []struct {
		name string
		prev WindowStats
		want int
	}{
		{"grow 2x", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMAUnseenError: 4.0}, 200},
		{"shrink half", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMAUnseenError: 1.0}, 50},
		{"hold at target", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMAUnseenError: 2.0}, 100},
		{"clamp max", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMAUnseenError: 1000}, 1000},
		{"clamp min", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMAUnseenError: 0}, 10},
		{"empty holds", WindowStats{Col: 100, Samples: 0, WeightedAvgEWMAUnseenError: 999}, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.NextCol(tc.prev); got != tc.want {
				t.Errorf("NextCol = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestProportionalRelativeControllerFactor(t *testing.T) {
	c := proportionalRelativeErrController{target: 0.02, minFactor: 0.1, maxFactor: 10}
	cases := []struct {
		name string
		prev WindowStats
		want int
	}{
		{"grow 2x", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMARelativeUnseenError: 0.04}, 200},
		{"shrink half", WindowStats{Col: 100, Samples: 1, WeightedAvgEWMARelativeUnseenError: 0.01}, 50},
		{"empty holds", WindowStats{Col: 100, Samples: 0, WeightedAvgEWMARelativeUnseenError: 1}, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.NextCol(tc.prev); got != tc.want {
				t.Errorf("NextCol = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestTargetRelativeErrorSelectsRelativeDefaultController(t *testing.T) {
	cfg := baseConfig()
	cfg.TargetRelativeError = 0.01
	m := newManager(t, cfg)
	if _, ok := m.cfg.Adapt.(relativeTargetErrController); !ok {
		t.Fatalf("default Adapt = %T, want relativeTargetErrController", m.cfg.Adapt)
	}
}

// TestProportionalControllerAdapts wires the proportional controller into a
// manager and confirms a high-collision window widens the next one.
func TestProportionalControllerAdapts(t *testing.T) {
	cfg := baseConfig()
	cfg.InitCol = 8
	cfg.GlobalMinCMSCol = 8
	cfg.MaxCol = 4096
	cfg.TargetError = 1.0
	cfg.Adapt = NewProportionalErrController(cfg.TargetError, 0, 0)
	m := newManager(t, cfg)

	for i := 0; i < 2000; i++ {
		if err := m.Insert("s", 0, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Insert("s", 100, 0); err != nil {
		t.Fatal(err)
	}
	cur, _ := m.CurrentWindow("s")
	if cur.stats().Col <= cfg.InitCol {
		t.Fatalf("expected widened next window (>%d), got %d", cfg.InitCol, cur.stats().Col)
	}
}

func TestProportionalRelativeControllerAdapts(t *testing.T) {
	cfg := baseConfig()
	cfg.InitCol = 8
	cfg.GlobalMinCMSCol = 8
	cfg.MaxCol = 4096
	cfg.TargetRelativeError = 0.0001
	cfg.Adapt = NewProportionalRelativeErrController(cfg.TargetRelativeError, 0, 0)
	m := newManager(t, cfg)

	for i := 0; i < 2000; i++ {
		if err := m.Insert("s", 0, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Insert("s", 100, 0); err != nil {
		t.Fatal(err)
	}
	cur, _ := m.CurrentWindow("s")
	if cur.stats().Col <= cfg.InitCol {
		t.Fatalf("expected relative-error controller to widen next window (>%d), got %d", cfg.InitCol, cur.stats().Col)
	}
}

func TestNormalizeCol(t *testing.T) {
	cfg := &TumblingConfig{MaxCol: 100, GlobalMinCMSCol: 4}
	cases := []struct{ in, want int }{
		{1, 4},     // below min
		{3, 4},     // below min (odd)
		{7, 8},     // odd -> next even
		{200, 100}, // above max
		{99, 100},  // odd -> rounds up to even, still <= max
	}
	for _, c := range cases {
		if got := normalizeCol(c.in, cfg); got != c.want {
			t.Errorf("normalizeCol(%d) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestMultipleSeriesIsolated(t *testing.T) {
	m := newManager(t, baseConfig())
	ka := strconv.FormatFloat(1, 'g', -1, 64)
	for i := 0; i < 3; i++ {
		if err := m.Insert("a", 0, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Insert("b", 0, 1); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Estimate("a", ka); got != 3 {
		t.Fatalf("series a count = %v, want 3", got)
	}
	if got, _ := m.Estimate("b", ka); got != 1 {
		t.Fatalf("series b count = %v, want 1", got)
	}
}

func TestFreeReleasesAll(t *testing.T) {
	m := newManager(t, baseConfig())
	for idx := int64(0); idx < 5; idx++ {
		if err := m.Insert("s", idx*100, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Free(); err != nil {
		t.Fatalf("Free: %v", err)
	}
}

func TestTumblingZipfPrintsAdaptation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Zipf tumbling adaptation test in -short mode")
	}

	cfg := baseConfig()
	cfg.InitCol = CM_MIN_COL_NO
	cfg.MaxCol = 4096
	cfg.TargetError = 3.0
	cfg.GlobalMinCMSCol = CM_MIN_COL_NO
	cfg.Retain = 4
	cfg.Adapt = NewProportionalErrController(cfg.TargetError, 0, 0)
	// Keep cfg.Adapt nil so the default targetErrController is used.

	m := newManager(t, cfg)
	defer func() {
		if err := m.Free(); err != nil {
			t.Fatalf("Free: %v", err)
		}
	}()

	const (
		seriesID         = "zipf"
		numWindows       = 40
		samplesPerWindow = 15_000
		zipfSupport      = 5_000_000
		zipfS            = 1.1
		zipfV            = 1.0
		zipfSeed         = 21
	)

	rng := rand.New(rand.NewSource(zipfSeed))
	z := rand.NewZipf(rng, zipfS, zipfV, uint64(zipfSupport-1))

	var lastWindowIndex int64 = -1
	var lastCol int

	for windowIdx := int64(0); windowIdx < numWindows; windowIdx++ {
		for i := 0; i < samplesPerWindow; i++ {
			k := z.Uint64()
			timestamp := windowIdx*cfg.WindowSize + int64(i%int(cfg.WindowSize))

			if err := m.Insert(seriesID, timestamp, float64(k)); err != nil {
				t.Fatal(err)
			}

			cur, ok := m.CurrentWindow(seriesID)
			if !ok {
				t.Fatal("expected current window")
			}

			curStats := cur.stats()
			if curStats.Index == lastWindowIndex {
				continue
			}

			if lastWindowIndex >= 0 {
				change := "held"
				if curStats.Col > lastCol {
					change = "enlarged"
				} else if curStats.Col < lastCol {
					change = "shrunk"
				}

				if change != "held" {
					var prevStats WindowStats
					s := m.series[seriesID]
					if len(s.closed) > 0 {
						prevStats = s.closed[len(s.closed)-1].stats()
					}

					t.Logf(
						"window %d -> %d: CMS %s, col %d -> %d; previous window samples=%d weighted_avg_unseen=%.3f weighted_ewma_unseen=%.3f",
						lastWindowIndex,
						curStats.Index,
						change,
						lastCol,
						curStats.Col,
						prevStats.Samples,
						prevStats.WeightedAvgUnseenError,
						prevStats.WeightedAvgEWMAUnseenError,
					)
				}
			}

			lastWindowIndex = curStats.Index
			lastCol = curStats.Col
		}
	}
}
