package sketchcache

import (
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func newTestCache(t *testing.T) *Cache {
	t.Helper()
	c, err := New(Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0, TopKOverTimeHeavyHitters: 8})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// sampleCount is how many samples the per-series tier recorded for lset over
// [mint, maxt], read back through the sketch's exact per-window sample
// count (TopKOverTimeStats.Samples).
func sampleCount(c *Cache, lset labels.Labels, mint, maxt int64) (float64, bool) {
	_, st, ok := c.TopKOverTime(lset, 1, mint, maxt)
	if !ok {
		return 0, false
	}
	return float64(st.Samples), true
}

// TestSampleCountExact checks the per-series tier against the exact sample
// count.
func TestSampleCountExact(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	for i := int64(1); i <= 9; i++ {
		if err := c.InsertOrCreate(lset, i*100, float64(i)); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	// Range vector (t-rangeMS, t] for a 1s range at t=1000 -> mint=0, maxt=999,
	// window index 0 ((0s, 1s] in sample time), aligned to the grid.
	if !c.LookUp(lset, 0, 999) {
		t.Fatalf("expected window 0 to be covered")
	}
	got, ok := sampleCount(c, lset, 0, 999)
	if !ok {
		t.Fatalf("sampleCount declined")
	}
	if got != 9 {
		t.Errorf("count = %v, want 9", got)
	}
}

// TestSampleCountMultiWindowMerge: a range spanning several tumbling
// windows must merge them.
func TestSampleCountMultiWindowMerge(t *testing.T) {
	c := newTestCache(t) // window 1000ms
	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	// 3 samples in window 0, 4 in window 1, 2 in window 2 (window 2 open) -> 9.
	for _, ts := range []int64{100, 200, 300, 1100, 1200, 1300, 1400, 2100, 2200} {
		if err := c.InsertOrCreate(lset, ts, 1); err != nil {
			t.Fatalf("insert t=%d: %v", ts, err)
		}
	}
	// A 3s range at t=3000: mint=0, maxt=2999, covering windows 0,1,2.
	got, ok := sampleCount(c, lset, 0, 2999)
	if !ok {
		t.Fatalf("sampleCount declined")
	}
	if got != 9 {
		t.Errorf("merged count = %v, want 9 (3+4+2 across windows)", got)
	}
}

// TestSampleCountLateSampleDropped: a sample older than the series' current
// window is dropped, as self-mending's own LatePolicy documents.
func TestSampleCountLateSampleDropped(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")
	mustInsert := func(t2 *testing.T, ts int64, v float64) {
		t2.Helper()
		if err := c.InsertOrCreate(lset, ts, v); err != nil {
			t2.Fatalf("insert t=%d: %v", ts, err)
		}
	}
	mustInsert(t, 100, 10)  // window 0
	mustInsert(t, 1100, 7)  // window 1 -> window 0 now closed/current advanced
	mustInsert(t, 200, 999) // late sample for window 0: must be dropped

	got, ok := sampleCount(c, lset, 0, 999) // window 0
	if !ok {
		t.Fatalf("sampleCount declined")
	}
	if got != 1 {
		t.Errorf("count = %v, want 1 (late sample must be dropped)", got)
	}
}

// TestDeclineWhenUncovered: a range older than the series' retained windows
// must decline rather than silently answer for the wrong span.
func TestDeclineWhenUncovered(t *testing.T) {
	c := newTestCache(t) // window 1000ms, retain 8
	lset := labels.FromStrings("__name__", "reqs")
	if err := c.InsertOrCreate(lset, 100_000, 1); err != nil {
		t.Fatalf("insert: %v", err)
	}
	// Window 0 ((0s, 1s]) is long gone once the series has advanced to window
	// 99 (t=100000ms) with only 8 windows retained.
	if c.LookUp(lset, 0, 999) {
		t.Fatalf("expected window 0 to be evicted, not covered")
	}
	if _, ok := sampleCount(c, lset, 0, 999); ok {
		t.Errorf("sampleCount should decline an uncovered range")
	}
}

// TestDeclineUnknownSeries: a series that was never inserted has no windows
// at all, so any range declines rather than answering as if it had a count of
// zero (zero and "unknown" are different answers; conflating them would make
// a cache miss look like a real, if empty, series).
func TestDeclineUnknownSeries(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "never_ingested")
	if c.LookUp(lset, 0, 999) {
		t.Fatalf("expected an unknown series not to be covered")
	}
	if _, ok := sampleCount(c, lset, 0, 999); ok {
		t.Errorf("sampleCount should decline an unknown series")
	}
}

// TestInsertOrCreateAutoRegisters: the caller (a query-engine hook) never
// pre-registers a series -- InsertOrCreate must create it on first sight, the
// property that makes it safe to call directly from a hot ingest path.
func TestInsertOrCreateAutoRegisters(t *testing.T) {
	c := newTestCache(t)
	if got := c.NumSeries(); got != 0 {
		t.Fatalf("NumSeries = %d, want 0 before any insert", got)
	}
	lset := labels.FromStrings("__name__", "reqs")
	if err := c.InsertOrCreate(lset, 100, 1); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if got := c.NumSeries(); got != 1 {
		t.Errorf("NumSeries = %d, want 1 after first insert", got)
	}
}

// TestMultipleSeriesIndependent: two series' counts must not bleed into each
// other -- self-mending keys strictly on the full label set.
func TestMultipleSeriesIndependent(t *testing.T) {
	c := newTestCache(t)
	a := labels.FromStrings("__name__", "reqs", "pod", "a")
	b := labels.FromStrings("__name__", "reqs", "pod", "b")
	for i := 0; i < 3; i++ {
		if err := c.InsertOrCreate(a, int64(i)*10+1, 1); err != nil {
			t.Fatalf("insert a: %v", err)
		}
	}
	for i := 0; i < 5; i++ {
		if err := c.InsertOrCreate(b, int64(i)*10+1, 1); err != nil {
			t.Fatalf("insert b: %v", err)
		}
	}
	gotA, ok := sampleCount(c, a, 0, 999)
	if !ok || gotA != 3 {
		t.Errorf("count(a) = %v ok=%v, want 3", gotA, ok)
	}
	gotB, ok := sampleCount(c, b, 0, 999)
	if !ok || gotB != 5 {
		t.Errorf("count(b) = %v ok=%v, want 5", gotB, ok)
	}
}

// TestPerSeriesLayerOffByDefault: with TopKOverTimeHeavyHitters == 0 no
// per-series sketch is built, so every per-series read declines while the
// shared topk layer still answers from its own windows.
func TestPerSeriesLayerOffByDefault(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lset := labels.FromStrings("__name__", "reqs", "pod", "a")
	if err := c.InsertOrCreate(lset, 100, 5); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if got := c.NumSeries(); got != 0 {
		t.Errorf("NumSeries = %d, want 0 without the per-series layer", got)
	}
	if c.LookUp(lset, 0, 999) {
		t.Errorf("LookUp must decline without the per-series layer")
	}
	if c.TopKOverTimeCanAnswer(1, 1000) {
		t.Errorf("TopKOverTimeCanAnswer must decline without the per-series layer")
	}
	if _, _, ok := c.TopKOverTime(lset, 1, 0, 999); ok {
		t.Errorf("TopKOverTime must decline without the per-series layer")
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"pod"}}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok || len(groups) != 1 || groups[0].Value != 5 {
		t.Errorf("TopK = %+v ok=%v err=%v, want pod a = 5 from the shared layer alone", groups, ok, err)
	}
}
