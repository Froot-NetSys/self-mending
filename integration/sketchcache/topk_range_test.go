package sketchcache

import (
	"math"
	"strconv"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// ingestSkewed inserts n keys into window w ((w*1000, (w+1)*1000]) of
// metric "bytes", key i weighing (i%50+1) x scale.
func ingestSkewed(t *testing.T, c *Cache, w int64, n int, scale float64) {
	t.Helper()
	batch := make([]Sample, 0, n)
	for i := range n {
		batch = append(batch, Sample{
			Labels: labels.FromStrings("__name__", "bytes", "src", "s"+strconv.Itoa(i)),
			T:      w*1000 + 1 + int64(i%999), V: float64(i%50+1) * scale,
		})
	}
	if _, err := c.InsertBatch(batch); err != nil {
		t.Fatal(err)
	}
}

// TestTopKRangeStatsSumTheWindows: the unseen error and the envelope of an
// answer over W windows are the sums of the windows' own values, not their
// average, since the range estimate sums the windows' estimates.
func TestTopKRangeStatsSumTheWindows(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, InitCol: 64, TargetError: 1e9,
		TopKInitCol: 128, TopKGroupBy: map[string][]string{"bytes": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	for w := int64(0); w < 4; w++ {
		ingestSkewed(t, c, w, 3000+1000*int(w), float64(w+1))
	}
	ingestSkewed(t, c, 4, 10, 1) // open the next window so window 3 is closed
	q := func(rangeMS int64, end int64) TopKStats {
		t.Helper()
		_, st, ok, err := c.TopK(TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: rangeMS, K: 5, Agg: true, Grouping: []string{"src"}}, end)
		if err != nil || !ok {
			t.Fatalf("range %d ending %d: ok %v err %v", rangeMS, end, ok, err)
		}
		return st
	}
	var unseen, sumEnv, countEnv float64
	for w := int64(0); w < 4; w++ {
		st := q(1000, (w+1)*1000)
		if st.Unseen <= 0 {
			t.Fatalf("window %d: no unseen error measured", w)
		}
		unseen += st.Unseen
		sumEnv += st.Envelope("sum_over_time", 1)
		countEnv += st.Envelope("count_over_time", 1)
	}
	st := q(4000, 4000)
	if st.Windows != 4 {
		t.Fatalf("merged %d windows, want 4", st.Windows)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) <= 1e-9*math.Abs(want) }
	if !near(st.Unseen, unseen) {
		t.Errorf("range unseen error = %g, want the windows' sum %g", st.Unseen, unseen)
	}
	if got := st.Envelope("sum_over_time", 1); !near(got, sumEnv) {
		t.Errorf("range sum envelope = %g, want the windows' sum %g", got, sumEnv)
	}
	if got := st.Envelope("count_over_time", 2); !near(got, 2*countEnv) {
		t.Errorf("range count envelope for 2 series = %g, want %g", got, 2*countEnv)
	}
}
