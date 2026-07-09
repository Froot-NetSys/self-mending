package self_mending

import (
	"math/rand"
	"strconv"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// exactTopKKeys computes the true top-k over a value stream, keyed exactly like
// defaultKeyFunc so keys line up with what the sketch stores.
func exactTopKKeys(vals []float64, k int) []KeyCount {
	counts := make(map[string]float64)
	for _, v := range vals {
		counts[strconv.FormatFloat(v, 'g', -1, 64)]++
	}
	pairs := make([]KeyCount, 0, len(counts))
	for key, c := range counts {
		pairs = append(pairs, KeyCount{Key: key, Count: c})
	}
	return sortDescTopK(pairs, k)
}

func keysOf(pairs []KeyCount) []string {
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p.Key
	}
	return out
}

func TestTopKHeapKeepsHighestAndReadmits(t *testing.T) {
	h := NewTopKHeap(3)
	h.Offer("a", 5)
	h.Offer("b", 3)
	h.Offer("c", 1)
	// Full at capacity 3; d=2 beats the current min (c=1), so c is evicted.
	h.Offer("d", 2)
	if got := keysOf(sortDescTopK(h.Snapshot(), -1)); !equalStrings(got, []string{"a", "b", "d"}) {
		t.Fatalf("after admitting d: keys = %v, want [a b d]", got)
	}

	// c recurs with a much larger (global) estimate and is re-admitted, evicting
	// the new min (d=2). Re-admission uses the sketch estimate, not a fresh count.
	h.Offer("c", 10)
	if got := keysOf(sortDescTopK(h.Snapshot(), -1)); !equalStrings(got, []string{"c", "a", "b"}) {
		t.Fatalf("after re-admitting c: keys = %v, want [c a b]", got)
	}

	// Updating a tracked key in place must reheapify.
	h.Offer("b", 100)
	top1 := sortDescTopK(h.Snapshot(), 1)
	if len(top1) != 1 || top1[0].Key != "b" || top1[0].Count != 100 {
		t.Fatalf("after updating b: top1 = %v, want b=100", top1)
	}
}

func TestTumblingWindowTopKMatchesExact(t *testing.T) {
	cfg := baseConfig()
	cfg.WindowSize = 1_000_000 // one window holds the whole stream
	cfg.InitCol = 512          // wide -> low collision -> ranking matches exact
	cfg.HeavyHitters = 16
	m := newManager(t, cfg)
	defer m.Free()

	rng := rand.New(rand.NewSource(7))
	z := rand.NewZipf(rng, 1.3, 1.0, 255) // heavy head over {0..255}
	var vals []float64
	for i := 0; i < 40000; i++ {
		v := float64(z.Uint64())
		vals = append(vals, v)
		if err := m.Insert("s", int64(i)+1, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}

	got, ok := m.TopKAt("s", 5, 1)
	if !ok {
		t.Fatalf("TopKAt not ok")
	}
	want := exactTopKKeys(vals, 5)
	if g, w := keysOf(got), keysOf(want); !equalStrings(g, w) {
		t.Fatalf("window top-5 = %v, want %v", g, w)
	}
}

func TestSelfMendingTopKRangeMatchesExact(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize:      100,
		Origin:          0,
		Row:             4,
		Seed:            testSeed,
		SplitSeed:       0x1234,
		InitCol:         512,
		GlobalMinCMSCol: 16,
		Retain:          10,
		HeavyHitters:    16,
	}
	ps, err := NewSelfMendingSketches(cfg)
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	defer ps.Free()
	lset := labels.FromStrings("__name__", "reqs")

	rng := rand.New(rand.NewSource(11))
	z := rand.NewZipf(rng, 1.3, 1.0, 63)
	var vals []float64
	// 5 windows (indices 0..4), 5000 dense samples each. Within a window t
	// oscillates but keeps the same window index, so nothing is late-dropped.
	for w := int64(0); w < 5; w++ {
		base := w * cfg.WindowSize
		for i := 0; i < 5000; i++ {
			v := float64(z.Uint64())
			vals = append(vals, v)
			t2 := base + int64(i%int(cfg.WindowSize))
			if err := ps.SketchInsertOrCreate(lset, t2, v); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}

	// Range covers windows 0..4 (current window 4 is still open; its end is 500).
	got, ok := ps.TopK(lset, 5, 0, 499)
	if !ok {
		t.Fatalf("TopK not ok")
	}
	want := exactTopKKeys(vals, 5)
	if g, w := keysOf(got), keysOf(want); !equalStrings(g, w) {
		t.Fatalf("range top-5 = %v, want %v", g, w)
	}
}

func TestTopKWithRangeReusesMerge(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize:      100,
		Origin:          0,
		Row:             4,
		Seed:            testSeed,
		SplitSeed:       0x1234,
		InitCol:         512,
		GlobalMinCMSCol: 16,
		Retain:          10,
		HeavyHitters:    16,
	}
	ps, err := NewSelfMendingSketches(cfg)
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	defer ps.Free()
	lset := labels.FromStrings("__name__", "reqs")

	rng := rand.New(rand.NewSource(11))
	z := rand.NewZipf(rng, 1.3, 1.0, 63)
	var vals []float64
	for w := int64(0); w < 5; w++ {
		base := w * cfg.WindowSize
		for i := 0; i < 5000; i++ {
			v := float64(z.Uint64())
			vals = append(vals, v)
			if err := ps.SketchInsertOrCreate(lset, base+int64(i%int(cfg.WindowSize)), v); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}

	// TopKWithRange must return the same ranking as TopK, plus a valid merged
	// range whose stats describe the whole span.
	top, ok := ps.TopK(lset, 5, 0, 499)
	if !ok {
		t.Fatalf("TopK not ok")
	}
	topR, mr, okR := ps.TopKWithRange(lset, 5, 0, 499)
	if !okR {
		t.Fatalf("TopKWithRange not ok")
	}
	if !equalStrings(keysOf(top), keysOf(topR)) {
		t.Fatalf("TopKWithRange ranking %v != TopK %v", keysOf(topR), keysOf(top))
	}
	if !mr.HasSketch {
		t.Fatalf("merged range has no sketch")
	}
	if mr.Windows != 5 {
		t.Fatalf("merged Windows = %d, want 5", mr.Windows)
	}
	if mr.Stats.Samples != uint64(len(vals)) {
		t.Fatalf("merged Samples = %d, want %d", mr.Stats.Samples, len(vals))
	}
}

func TestTopKDisabledByDefault(t *testing.T) {
	cfg := baseConfig() // HeavyHitters == 0
	m := newManager(t, cfg)
	defer m.Free()
	if err := m.Insert("s", 1, 1); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, ok := m.TopKAt("s", 5, 1); ok {
		t.Fatalf("TopKAt should report false when HeavyHitters == 0")
	}

	cfg2 := TumblingConfig{
		WindowSize: 100, Row: 4, Seed: testSeed, SplitSeed: 0x1234,
		InitCol: 64, GlobalMinCMSCol: 16, Retain: 3, // HeavyHitters == 0
	}
	ps, err := NewSelfMendingSketches(cfg2)
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	defer ps.Free()
	lset := labels.FromStrings("__name__", "reqs")
	if err := ps.SketchInsertOrCreate(lset, 1, 1); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, ok := ps.TopK(lset, 5, 0, 99); ok {
		t.Fatalf("TopK should report false when HeavyHitters == 0")
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestTopKByCountVsSumDisagree is the reason the ranking metric is a parameter.
//
// A key inserted once with a huge value is heavy by mass and light by count; a
// key inserted many times with tiny values is the reverse. A single heap ranked
// by one metric evicts precisely the keys the other metric's top-k needs, and the
// key is then *absent* from the answer rather than ranked low.
func TestTopKByCountVsSumDisagree(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize:      1000,
		Origin:          0,
		Row:             4,
		Seed:            testSeed,
		SplitSeed:       0x1234,
		InitCol:         512,
		GlobalMinCMSCol: 16,
		Retain:          4,
		HeavyHitters:    2, // only two keys retained per heap
		// Track both rankings.
		HeavyHitterMetrics: []HeavyHitterMetric{HHCount, HHSum},
		Key: func(_ string, _ int64, val float64) string {
			switch {
			case val >= 1000:
				return "heavy-sum"
			case val >= 100:
				return "also-sum"
			default:
				return "heavy-count"
			}
		},
	}
	ps, err := NewSelfMendingSketches(cfg)
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	lset := labels.FromStrings("__name__", "m")
	// heavy-sum  : 1 insertion  x 10000 -> count 1,  sum 10000
	// also-sum   : 1 insertion  x   500 -> count 1,  sum   500
	// heavy-count: 50 insertions x    1 -> count 50, sum    50   (the mass runt)
	if err := ps.SketchInsertOrCreate(lset, 1, 10000); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := ps.SketchInsertOrCreate(lset, 2, 500); err != nil {
		t.Fatalf("insert: %v", err)
	}
	for i := 0; i < 50; i++ {
		if err := ps.SketchInsertOrCreate(lset, int64(3+i), 1); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}

	bySum, ok := ps.TopKBy(lset, HHSum, 1, 0, 999)
	if !ok || len(bySum) != 1 {
		t.Fatalf("TopKBy(HHSum) ok=%v got=%v", ok, bySum)
	}
	if bySum[0].Key != "heavy-sum" || bySum[0].Count != 10000 {
		t.Errorf("mass ranking = %+v, want heavy-sum = 10000", bySum[0])
	}

	byCount, ok := ps.TopKBy(lset, HHCount, 1, 0, 999)
	if !ok || len(byCount) != 1 {
		t.Fatalf("TopKBy(HHCount) ok=%v got=%v", ok, byCount)
	}
	if byCount[0].Key != "heavy-count" || byCount[0].Count != 50 {
		t.Fatalf("count ranking = %+v, want heavy-count = 50 "+
			"(a mass-ranked heap would have evicted it)", byCount[0])
	}
}

// TestTopKByUntrackedMetricDeclines: asking for a ranking whose heap was never
// built must report false, not silently rank the wrong candidates.
func TestTopKByUntrackedMetricDeclines(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize: 1000, Origin: 0, Row: 4, Seed: testSeed, SplitSeed: 0x1234,
		InitCol: 64, GlobalMinCMSCol: 16, Retain: 3,
		HeavyHitters: 8, // HeavyHitterMetrics defaults to {HHCount}
	}
	ps, err := NewSelfMendingSketches(cfg)
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	lset := labels.FromStrings("__name__", "m")
	if err := ps.SketchInsertOrCreate(lset, 1, 7); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, ok := ps.TopKBy(lset, HHCount, 1, 0, 999); !ok {
		t.Errorf("HHCount is the default tracked ranking and must be answerable")
	}
	if got, ok := ps.TopKBy(lset, HHSum, 1, 0, 999); ok {
		t.Errorf("HHSum is not tracked; expected decline, got %v", got)
	}
	if _, ok := ps.TopKBy(lset, HeavyHitterMetric(42), 1, 0, 999); ok {
		t.Errorf("an unknown metric must decline")
	}
}

func TestHeavyHitterMetricsValidation(t *testing.T) {
	base := func() TumblingConfig {
		return TumblingConfig{
			WindowSize: 1000, Row: 4, Seed: testSeed, SplitSeed: 0x1234,
			InitCol: 64, GlobalMinCMSCol: 16, HeavyHitters: 4,
		}
	}
	cfg := base()
	cfg.HeavyHitterMetrics = []HeavyHitterMetric{HHCount, HHCount}
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Errorf("a repeated metric must be rejected")
	}
	cfg = base()
	cfg.HeavyHitterMetrics = []HeavyHitterMetric{HeavyHitterMetric(7)}
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Errorf("an unknown metric must be rejected")
	}
	cfg = base() // nil metrics -> defaults to {HHCount}
	m, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatalf("NewTumblingWindowManager: %v", err)
	}
	if err := m.Insert("s", 1, 3); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	w, ok := m.CurrentWindow("s")
	if !ok {
		t.Fatal("CurrentWindow")
	}
	if _, ok := w.TopKBy(HHCount, 1); !ok {
		t.Errorf("HHCount must be tracked by default")
	}
	if _, ok := w.TopKBy(HHSum, 1); ok {
		t.Errorf("HHSum must not be tracked by default")
	}
}

func TestHeavyHitterMetricMonotoneUnder(t *testing.T) {
	if !HHCount.MonotoneUnder(false) {
		t.Errorf("insertion counts grow regardless of value sign")
	}
	if HHSum.MonotoneUnder(false) {
		t.Errorf("value mass is not monotone once values may be negative")
	}
	if !HHSum.MonotoneUnder(true) {
		t.Errorf("value mass is monotone under non-negative values")
	}
}
