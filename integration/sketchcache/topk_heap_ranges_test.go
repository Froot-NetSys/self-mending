package sketchcache

import (
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// TestTopKHeapRangesUnionTheHeaps: with TopKHeavyHittersRanges a
// heap-tracked metric answers a multi-window range from the union of the
// windows' heaps, with each candidate's range estimate; a key below every
// window's heap cutoff stays missing (the documented approximation), and a
// heap sized for the range finds it.
func TestTopKHeapRangesUnionTheHeaps(t *testing.T) {
	run := func(heap int) []TopKGroup {
		t.Helper()
		c, err := New(Config{
			WindowMS: 1000, Retain: 8, Row: 5, InitCol: 256, TargetError: 1.0,
			TopKGroupBy:      map[string][]string{"reqs": {"path"}},
			TopKHeavyHitters: heap, TopKHeavyHittersRanges: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		ing := func(w int64, path string, v float64) {
			if err := c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", path), w*1000+1, v); err != nil {
				t.Fatal(err)
			}
		}
		for w, spikes := range [][3]string{{"s0", "s1", "s2"}, {"s3", "s1", "s2"}, {"s3", "s0", "s2"}, {"s3", "s0", "s1"}} {
			ing(int64(w), spikes[0], 1000)
			ing(int64(w), spikes[1], 900)
			ing(int64(w), spikes[2], 800)
			ing(int64(w), "steady", 790) // rank 4 in every window
		}
		q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 4000, K: 3, Agg: true, Grouping: []string{"path"}}
		if !c.TopKCanAnswer(q) {
			t.Fatal("a multi-window range must be answerable with TopKHeavyHittersRanges")
		}
		groups, st, ok, err := c.TopK(q, 4000)
		if err != nil || !ok || !st.FromHeap || st.Windows != 4 {
			t.Fatalf("ok %v err %v stats %+v", ok, err, st)
		}
		return groups
	}
	// Truth over the 4 windows: steady 3160, s3 3000, s0 2800, s1 2600, s2 2400.
	value := func(gs []TopKGroup) map[string]float64 {
		out := map[string]float64{}
		for _, g := range gs {
			out[g.Labels.Get("path")] = g.Value
		}
		return out
	}
	got := value(run(3))
	if _, ok := got["steady"]; ok || got["s3"] != 3000 || got["s0"] != 2800 || got["s1"] != 2600 {
		t.Fatalf("heap 3: %v, want s3, s0, s1 with their range sums and steady missed", got)
	}
	got = value(run(4))
	if got["steady"] != 3160 || got["s3"] != 3000 || got["s0"] != 2800 {
		t.Fatalf("heap 4: %v, want steady, s3, s0", got)
	}
}
