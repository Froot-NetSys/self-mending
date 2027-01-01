package sketchcache

import (
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// TestTopKOverTimeSmallDistinct: with far fewer distinct values than
// sketch columns, the sketched answer equals the exact ranking.
func TestTopKOverTimeSmallDistinct(t *testing.T) {
	c := newTestCache(t) // window 1000ms
	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	// value 7 occurs 5x, value 3 occurs 3x, value 1 occurs 2x, value 9 once.
	for _, v := range []float64{7, 7, 7, 7, 7, 3, 3, 3, 1, 1, 9} {
		if err := c.InsertOrCreate(lset, 100, v); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	got, stats, ok := c.TopKOverTime(lset, 3, 0, 999)
	if !ok {
		t.Fatalf("TopKOverTime declined")
	}
	want := []ValueCount{{7, 5}, {3, 3}, {1, 2}}
	if len(got) != 3 {
		t.Fatalf("got %d rows, want 3: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rank %d = %+v, want %+v", i+1, got[i], want[i])
		}
	}
	if stats.Samples != 11 {
		t.Errorf("samples = %d, want 11", stats.Samples)
	}
}

// TestTopKOverTimeTieBreak: equal counts must order deterministically, so a
// repeated query is stable.
func TestTopKOverTimeTieBreak(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")
	for _, v := range []float64{5, 5, 2, 2, 9, 9} { // all tied at 2
		c.InsertOrCreate(lset, 100, v)
	}
	for i := 0; i < 5; i++ { // repeat: the order must not drift
		got, _, ok := c.TopKOverTime(lset, 3, 0, 999)
		if !ok || len(got) != 3 || got[0].Value != 2 || got[1].Value != 5 || got[2].Value != 9 {
			t.Fatalf("iteration %d: %+v, want values 2,5,9 in order", i, got)
		}
	}
}

// TestTopKOverTimeTieBreakNumeric: ties break on the numeric value, as both
// engines do, not on the formatted key -- "10" sorts before "9" as a string,
// so k=1 over 9 and 10 tied must keep 9.
func TestTopKOverTimeTieBreakNumeric(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")
	for _, v := range []float64{10, 10, 9, 9, 100, 100} { // all tied at 2
		c.InsertOrCreate(lset, 100, v)
	}
	got, _, ok := c.TopKOverTime(lset, 1, 0, 999)
	if !ok || len(got) != 1 || got[0] != (ValueCount{9, 2}) {
		t.Fatalf("k=1: %+v ok=%v, want 9=2", got, ok)
	}
	got, _, ok = c.TopKOverTime(lset, 3, 0, 999)
	if !ok || len(got) != 3 || got[0].Value != 9 || got[1].Value != 10 || got[2].Value != 100 {
		t.Fatalf("k=3: %+v ok=%v, want values 9,10,100 in order", got, ok)
	}
}

// TestTopKOverTimeMultiWindow merges every window in the range, per series.
func TestTopKOverTimeMultiWindow(t *testing.T) {
	c := newTestCache(t) // window 1000ms
	lset := labels.FromStrings("__name__", "reqs")
	// window 0: 4 -> 2x ; window 1: 4 -> 1x, 8 -> 3x  => 4 occurs 3x, 8 occurs 3x
	for _, s := range []struct {
		t int64
		v float64
	}{{100, 4}, {200, 4}, {1100, 4}, {1200, 8}, {1300, 8}, {1400, 8}} {
		c.InsertOrCreate(lset, s.t, s.v)
	}
	got, _, ok := c.TopKOverTime(lset, 2, 0, 1999)
	if !ok || len(got) != 2 {
		t.Fatalf("got %+v ok=%v, want 2 rows", got, ok)
	}
	// Both at 3; tie-break on the value ascending puts 4 first.
	if got[0] != (ValueCount{4, 3}) || got[1] != (ValueCount{8, 3}) {
		t.Errorf("merged = %+v, want 4=3 then 8=3", got)
	}
}

// TestTopKOverTimeFewerDistinctThanK: k exceeds the distinct-value count,
// return them all.
func TestTopKOverTimeFewerDistinctThanK(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")
	c.InsertOrCreate(lset, 100, 1)
	c.InsertOrCreate(lset, 200, 2)

	got, _, ok := c.TopKOverTime(lset, 5, 0, 999)
	if !ok {
		t.Fatalf("declined")
	}
	if len(got) != 2 {
		t.Errorf("got %d rows, want 2 (only 2 distinct values)", len(got))
	}
}

// TestTopKOverTimeMultipleSeries: each series is ranked independently.
func TestTopKOverTimeMultipleSeries(t *testing.T) {
	c := newTestCache(t)
	a := labels.FromStrings("__name__", "reqs", "pod", "a")
	b := labels.FromStrings("__name__", "reqs", "pod", "b")
	c.InsertOrCreate(a, 100, 1)
	c.InsertOrCreate(a, 200, 1)
	c.InsertOrCreate(b, 100, 9)

	gotA, _, ok := c.TopKOverTime(a, 1, 0, 999)
	if !ok || len(gotA) != 1 || gotA[0] != (ValueCount{1, 2}) {
		t.Errorf("pod a = %+v ok=%v, want [{1 2}]", gotA, ok)
	}
	gotB, _, ok := c.TopKOverTime(b, 1, 0, 999)
	if !ok || len(gotB) != 1 || gotB[0] != (ValueCount{9, 1}) {
		t.Errorf("pod b = %+v ok=%v, want [{9 1}]", gotB, ok)
	}
}

// TestTopKOverTimeLateSampleDropped: a late sample is dropped, as
// self-mending's LatePolicy=LateDrop documents.
func TestTopKOverTimeLateSampleDropped(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")
	c.InsertOrCreate(lset, 100, 5)  // window 0
	c.InsertOrCreate(lset, 1100, 7) // advances to window 1, closing window 0
	c.InsertOrCreate(lset, 200, 5)  // late: must be dropped
	got, _, ok := c.TopKOverTime(lset, 1, 0, 999)
	if !ok || len(got) != 1 || got[0].Count != 1 {
		t.Errorf("got %+v ok=%v, want value 5 counted once (the late sample is dropped)", got, ok)
	}
}

func TestTopKOverTimeDeclines(t *testing.T) {
	c := newTestCache(t)
	c.InsertOrCreate(labels.FromStrings("__name__", "reqs"), 100, 1)

	// Unknown series.
	if _, _, ok := c.TopKOverTime(labels.FromStrings("__name__", "other"), 1, 0, 999); ok {
		t.Errorf("an unknown series must decline")
	}
	// Uncovered range.
	if _, _, ok := c.TopKOverTime(labels.FromStrings("__name__", "reqs"), 1, 100_000, 100_999); ok {
		t.Errorf("an uncovered range must decline")
	}
}

// TestTopKOverTimeNaNAndNegativeZero: every NaN is one value (NaN != NaN must
// not give each its own entry), and -0.0 and +0.0 are one value in PromQL --
// both as the engines' native topk_over_time counts them.
func TestTopKOverTimeNaNAndNegativeZero(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs")
	nan := math_NaN()
	c.InsertOrCreate(lset, 100, nan)
	c.InsertOrCreate(lset, 110, nan)
	c.InsertOrCreate(lset, 120, nan)
	c.InsertOrCreate(lset, 130, 0)
	c.InsertOrCreate(lset, 140, negZero())

	got, _, ok := c.TopKOverTime(lset, 2, 0, 999)
	if !ok || len(got) != 2 {
		t.Fatalf("got %+v ok=%v, want 2 rows", got, ok)
	}
	if !isNaN(got[0].Value) || got[0].Count != 3 {
		t.Errorf("rank 1 = %+v, want NaN counted 3 times, not once each", got[0])
	}
	if got[1].Count != 2 {
		t.Errorf("rank 2 = %+v, want -0.0 and +0.0 folded into one value counted twice", got[1])
	}
}

func math_NaN() float64    { var z float64; return z / z }
func negZero() float64     { z := 0.0; return -z }
func isNaN(f float64) bool { return f != f }

// newSketchTopKOverTimeCache answers TopKOverTime from a per-series
// Count-Min sketch of the given width and a heavy-hitters heap of capacity cap.
func newSketchTopKOverTimeCache(t *testing.T, cap, initCol int) *Cache {
	t.Helper()
	c, err := New(Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: initCol, TargetError: 1.0,
		TopKOverTimeHeavyHitters: cap,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// TestTopKOverTimeSketchMatchesExact is the accuracy contract: under
// collisions the sketch still ranks the true top k, within its envelope.
func TestTopKOverTimeSketchMatchesExact(t *testing.T) {
	sketch := newSketchTopKOverTimeCache(t, 16, 128) // narrow: 304 values into 64 columns/row

	lset := labels.FromStrings("__name__", "reqs")
	counts := map[float64]int{0: 800, 1: 400, 2: 200, 3: 100}
	for v := 4; v < 304; v++ {
		counts[float64(v)] = 1 // a long, flat tail
	}
	for v, n := range counts {
		for i := 0; i < n; i++ {
			ts := int64((int(v)*13+i)%900) + 1
			if err := sketch.InsertOrCreate(lset, ts, v); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}

	const k = 4
	want := []ValueCount{{0, 800}, {1, 400}, {2, 200}, {3, 100}}
	got, stats, ok := sketch.TopKOverTime(lset, k, 0, 999)
	if !ok {
		t.Fatalf("sketch declined")
	}
	if len(got) != k {
		t.Fatalf("rows: sketch=%d, want %d", len(got), k)
	}

	if stats.Envelope <= 0 {
		t.Fatalf("expected a positive envelope, got %v", stats.Envelope)
	}
	for _, gap := range []float64{800 - 400, 400 - 200, 200 - 100, 100 - 1} {
		if gap <= stats.Envelope {
			t.Fatalf("gap %v <= envelope %v: this distribution cannot guarantee recovery", gap, stats.Envelope)
		}
	}

	for i := range want {
		if got[i].Value != want[i].Value {
			t.Errorf("rank %d: sketch says value %v, exact says %v", i+1, got[i].Value, want[i].Value)
		}
		if got[i].Count < want[i].Count {
			t.Errorf("rank %d value %v: sketch count %v < exact %v (Count-Min must not undercount)",
				i+1, got[i].Value, got[i].Count, want[i].Count)
		}
		if got[i].Count > want[i].Count+stats.Envelope {
			t.Errorf("rank %d value %v: sketch count %v exceeds exact %v + envelope %v",
				i+1, got[i].Value, got[i].Count, want[i].Count, stats.Envelope)
		}
	}
	t.Logf("%d distinct values, envelope %.1f; sketch counts %v", len(counts), stats.Envelope, got)
}

// TestTopKOverTimeSketchDeclinesLargeK: a bounded heap never retained more
// than its capacity, so TopKOverTimeCanAnswer must decline rather than let a
// caller ask for fewer values than the heap could ever return correctly.
// (TopKOverTime itself does not self-enforce this, matching CountOverTime/
// SumOverTime/TopK's pattern: eligibility is the caller's pre-check, data
// coverage is Cache's own.)
func TestTopKOverTimeSketchDeclinesLargeK(t *testing.T) {
	c := newSketchTopKOverTimeCache(t, 4, 256)
	lset := labels.FromStrings("__name__", "reqs")
	c.InsertOrCreate(lset, 100, 1)
	if !c.TopKOverTimeCanAnswer(4, 1000) {
		t.Errorf("k == cap must be answerable")
	}
	if c.TopKOverTimeCanAnswer(5, 1000) {
		t.Errorf("k > cap must decline; the heap never retained that many values")
	}
	// A range wider than one window must decline too (see
	// TopKOverTimeCanAnswer's doc for why a heap-tracked bucket can't
	// answer it soundly).
	if c.TopKOverTimeCanAnswer(4, 2000) {
		t.Errorf("a heap-tracked cache must decline a range spanning more than one window")
	}
	// Without the per-series layer nothing is answerable: the engine
	// evaluates topk_over_time natively.
	off, err := New(Config{WindowMS: 1000, Retain: 8})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	off.InsertOrCreate(lset, 100, 1)
	if off.TopKOverTimeCanAnswer(1, 1000) {
		t.Errorf("a cache without the per-series layer must decline every topk_over_time")
	}
}

// TestTopKOverTimeModeIsK1: mode_over_time(m[W]) is TopKOverTime(lset, 1,
// ...)'s single result's Value, not Count -- no separate method needed.
func TestTopKOverTimeModeIsK1(t *testing.T) {
	c := newTestCache(t)
	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	for _, v := range []float64{7, 7, 7, 7, 7, 3, 3, 3, 1, 1, 9} {
		c.InsertOrCreate(lset, 100, v)
	}
	got, _, ok := c.TopKOverTime(lset, 1, 0, 999)
	if !ok || len(got) != 1 {
		t.Fatalf("got %+v ok=%v, want 1 row", got, ok)
	}
	if got[0].Value != 7 {
		t.Errorf("mode = %v, want 7 (the most frequent value)", got[0].Value)
	}
}

func TestTopKOverTimeConcurrentIngestAndQuery(t *testing.T) {
	c := newSketchTopKOverTimeCache(t, 8, 64)
	lset := labels.FromStrings("__name__", "reqs")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 2000; i++ {
			c.InsertOrCreate(lset, int64(i%900)+1, float64(i%20))
		}
	}()
	for i := 0; i < 500; i++ {
		c.TopKOverTime(lset, 3, 0, 999)
	}
	<-done
}
