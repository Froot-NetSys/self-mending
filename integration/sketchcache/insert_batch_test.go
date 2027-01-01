package sketchcache

import (
	"math"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func newBatchTestCache(t *testing.T) *Cache {
	t.Helper()
	c, err := New(Config{
		WindowMS: 1000, Retain: 4, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKOverTimeHeavyHitters: 4,
		TopKGroupBy: map[string][]string{
			"bytes": {"src"},
			"reqs":  {"path"},
		},
		TopKHeavyHitters: 3,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// TestInsertBatchMatchesInsertOrCreate feeds the same samples through
// InsertBatch and through InsertOrCreate one by one, and checks every answer
// agrees: interleaved metrics (registry-keyed, heap-keyed and series-keyed),
// window rollovers, a late sample, negative and -0.0 values, and a sample
// without a metric name.
func TestInsertBatchMatchesInsertOrCreate(t *testing.T) {
	var samples []Sample
	add := func(ls labels.Labels, ts int64, v float64) {
		samples = append(samples, Sample{Labels: ls, T: ts, V: v})
	}
	for ts := int64(1); ts < 4000; ts += 37 {
		i := int(ts)
		add(labels.FromStrings("__name__", "bytes", "src", "s"+strconv.Itoa(i%7), "dst", "d"+strconv.Itoa(i%3)), ts, float64(i%11))
		add(labels.FromStrings("__name__", "reqs", "path", "/p"+strconv.Itoa(i%5)), ts, float64(i%4))
		add(labels.FromStrings("__name__", "temp", "host", "h"+strconv.Itoa(i%2)), ts, float64(i%3)-1)
		add(labels.FromStrings("host", "nameless"), ts, 1)
	}
	add(labels.FromStrings("__name__", "bytes", "src", "s1"), 5, 100) // late by then
	add(labels.FromStrings("__name__", "temp", "host", "h0"), 3990, math.Copysign(0, -1))

	batched, single := newBatchTestCache(t), newBatchTestCache(t)
	if failed, err := batched.InsertBatch(samples[:100]); failed != 0 || err != nil {
		t.Fatalf("InsertBatch: %d failed, %v", failed, err)
	}
	if failed, err := batched.InsertBatch(samples[100:]); failed != 0 || err != nil {
		t.Fatalf("InsertBatch: %d failed, %v", failed, err)
	}
	for _, s := range samples {
		if err := single.InsertOrCreate(s.Labels, s.T, s.V); err != nil {
			t.Fatalf("InsertOrCreate: %v", err)
		}
	}

	queries := []TopKQuery{
		{Metric: "bytes", Func: "sum_over_time", RangeMS: 1000, K: 3, Agg: true, Grouping: []string{"src"}},
		{Metric: "bytes", Func: "sum_over_time", RangeMS: 3000, K: 5, Agg: true, Grouping: []string{"src"}},
		{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}},
		{Metric: "temp", Func: "sum_over_time", RangeMS: 2000, K: 2},
	}
	for _, q := range queries {
		for tMS := int64(1000); tMS <= 4000; tMS += 1000 {
			got, gotStats, gotOK, gotErr := batched.TopK(q, tMS)
			want, wantStats, wantOK, wantErr := single.TopK(q, tMS)
			if !reflect.DeepEqual(got, want) || gotStats != wantStats || gotOK != wantOK || gotErr != wantErr {
				t.Errorf("TopK(%s/%d, t=%d): batch %v %+v %v %v, one by one %v %+v %v %v",
					q.Metric, q.RangeMS, tMS, got, gotStats, gotOK, gotErr, want, wantStats, wantOK, wantErr)
			}
		}
	}
	for _, ls := range []labels.Labels{
		labels.FromStrings("__name__", "temp", "host", "h0"),
		labels.FromStrings("host", "nameless"),
	} {
		got, gotStats, gotOK := batched.TopKOverTime(ls, 2, 3000, 3999)
		want, wantStats, wantOK := single.TopKOverTime(ls, 2, 3000, 3999)
		if !reflect.DeepEqual(got, want) || gotStats != wantStats || gotOK != wantOK || !gotOK {
			t.Errorf("TopKOverTime(%s): batch %v %+v %v, one by one %v %+v %v", ls, got, gotStats, gotOK, want, wantStats, wantOK)
		}
	}
}

// TestTopKQueriesRaceInsertsAndEviction runs topk queries while writers
// insert batches that roll windows over and evict them (Retain 1), so a query
// scoring a snapshot outside the bucket lock overlaps both. Run with -race.
func TestTopKQueriesRaceInsertsAndEviction(t *testing.T) {
	for _, heap := range []int{0, 4} {
		c, err := New(Config{
			WindowMS: 100, Retain: 1, InitCol: 64,
			TopKGroupBy:      map[string][]string{"bytes": {"src"}},
			TopKHeavyHitters: heap,
		})
		if err != nil {
			t.Fatal(err)
		}
		const writers, batches, perBatch = 4, 200, 50
		var wg sync.WaitGroup
		for w := range writers {
			wg.Go(func() {
				batch := make([]Sample, perBatch)
				for n := range batches {
					for j := range batch {
						batch[j] = Sample{
							Labels: labels.FromStrings("__name__", "bytes", "src", "s"+strconv.Itoa((w*perBatch+j)%300)),
							T:      int64(n * 5), V: 1,
						}
					}
					if _, err := c.InsertBatch(batch); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		q := TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: 100, K: 3, Agg: true, Grouping: []string{"src"}}
		for range 2 {
			wg.Go(func() {
				for n := range 400 {
					groups, _, ok, err := c.TopK(q, int64(n%10)*100+100)
					if err != nil {
						t.Error(err)
						return
					}
					for _, g := range groups {
						if ok && g.Value < 1 {
							t.Errorf("group %s scored %v, below its one sample", g.Labels, g.Value)
						}
					}
				}
			})
		}
		wg.Wait()
	}
}
