package sketchcache

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// TestTopKDeclinesOffWindowGrid: a range that is not exactly a run of whole
// windows declines, since the windows it touches hold samples outside it.
// An instant query at t evaluates (t-range, t], so t must be on the grid and
// the range a whole number of windows.
func TestTopKDeclinesOffWindowGrid(t *testing.T) {
	c := newTopKCache(t) // 1000 ms windows
	lset := labels.FromStrings("__name__", "reqs", "pod", "a")
	for ts := int64(0); ts < 4000; ts += 100 {
		if err := c.InsertOrCreate(lset, ts, 1); err != nil {
			t.Fatal(err)
		}
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", K: 1, Agg: true, Grouping: []string{"pod"}}
	for _, tc := range []struct {
		t, rangeMS int64
		want       float64 // 0: declines
	}{
		{t: 2000, rangeMS: 1000, want: 10},
		{t: 3000, rangeMS: 2000, want: 20},
		{t: 2500, rangeMS: 1000},
		{t: 2001, rangeMS: 1000},
		{t: 1999, rangeMS: 1000},
		{t: 3000, rangeMS: 1500},
		{t: 3000, rangeMS: 999},
	} {
		q.RangeMS = tc.rangeMS
		groups, _, ok, err := c.TopK(q, tc.t)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case tc.want == 0 && ok:
			t.Errorf("t=%d range=%d: answered %+v, want a decline", tc.t, tc.rangeMS, groups)
		case tc.want != 0 && (!ok || len(groups) != 1 || groups[0].Value != tc.want):
			t.Errorf("t=%d range=%d: ok=%v %+v, want %v", tc.t, tc.rangeMS, ok, groups, tc.want)
		}
	}
}

func TestTopKOverTimeDeclinesOffWindowGrid(t *testing.T) {
	c := newSketchTopKOverTimeCache(t, 4, 64) // 1000 ms windows
	lset := labels.FromStrings("__name__", "temp", "host", "a")
	for ts := int64(0); ts < 3000; ts += 100 {
		if err := c.InsertOrCreate(lset, ts, 7); err != nil {
			t.Fatal(err)
		}
	}
	if rows, _, ok := c.TopKOverTime(lset, 1, 1000, 1999); !ok || len(rows) != 1 || rows[0].Count != 10 {
		t.Errorf("aligned [1000, 2000): ok=%v %+v, want 7 seen 10 times", ok, rows)
	}
	for _, r := range [][2]int64{{1500, 2499}, {1001, 2000}, {999, 1998}} {
		if rows, _, ok := c.TopKOverTime(lset, 1, r[0], r[1]); ok {
			t.Errorf("misaligned [%d, %d]: answered %+v, want a decline", r[0], r[1]+1, rows)
		}
	}
}

// TestTopKCandidatesArePerWindow: a query's candidates are the keys its
// windows inserted. A key seen only in an earlier window is not a candidate
// (before, the lifetime key registry answered it with its collision mass),
// and an evicted window's keys are dropped with it.
func TestTopKCandidatesArePerWindow(t *testing.T) {
	c, err := New(Config{
		WindowMS: 1000, Retain: 1, InitCol: 64,
		TopKGroupBy: map[string][]string{"bytes": {"src"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ins := func(src string, ts int64) {
		if err := c.InsertOrCreate(labels.FromStrings("__name__", "bytes", "src", src), ts, 5); err != nil {
			t.Fatal(err)
		}
	}
	ins("old", 100)  // window 0 only
	ins("both", 200) // windows 0 and 1
	ins("both", 1200)
	ins("new", 1300) // window 1 only
	q := TopKQuery{Metric: "bytes", Func: "sum_over_time", RangeMS: 1000, K: 10, Agg: true, Grouping: []string{"src"}}
	srcs := func(tMS int64) []string {
		groups, _, ok, err := c.TopK(q, tMS)
		if err != nil || !ok {
			t.Fatalf("TopK(t=%d): ok=%v err=%v", tMS, ok, err)
		}
		var out []string
		for _, g := range groups {
			out = append(out, g.Labels.Get("src"))
		}
		return out
	}
	if got := srcs(1000); !reflect.DeepEqual(got, []string{"both", "old"}) {
		t.Errorf("window 0 candidates = %v, want [both old]", got)
	}
	if got := srcs(2000); !reflect.DeepEqual(got, []string{"both", "new"}) {
		t.Errorf("window 1 candidates = %v, want [both new]", got)
	}
	q.RangeMS = 2000
	if got := srcs(2000); !reflect.DeepEqual(got, []string{"both", "new", "old"}) {
		t.Errorf("windows 0-1 candidates = %v, want [both new old]", got)
	}

	ins("newest", 2100) // closes window 1, evicting window 0 (Retain 1)
	b := c.topk.buckets["bytes"]
	var held []string
	for _, w := range append(b.closed, b.cur) {
		for _, k := range w.keys {
			held = append(held, k.key)
		}
	}
	if want := []string{"both", "new", "newest"}; !reflect.DeepEqual(held, want) {
		t.Errorf("keys held after eviction = %v, want %v", held, want)
	}
}

// TestTopKIgnoresKeysOutsideItsWindows checks that the keys and samples of
// windows outside a query's range do not change its answer: a cache that
// also ingested other windows answers exactly like one that ingested only the
// queried windows. Widths are fixed so both build identical sketches for the
// shared windows; integer values keep every sum exact.
func TestTopKIgnoresKeysOutsideItsWindows(t *testing.T) {
	newCache := func() *Cache {
		c, err := New(Config{
			WindowMS: 1000, Retain: 8, InitCol: 128,
			TopKInitCol: 128, TopKMinCol: 128, TopKMaxCol: 128,
			TopKGroupBy: map[string][]string{"reqs": {"code", "path"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	var samples []Sample
	for ts := int64(0); ts < 6000; ts += 10 {
		i := int(ts / 10)
		w := ts / 1000 // each window mixes shared keys and its own
		path := "/p" + strconv.Itoa(i%7)
		if i%3 == 0 {
			path = "/w" + strconv.FormatInt(w, 10) + "-" + strconv.Itoa(i%11)
		}
		code, inst := strconv.Itoa(200+i%4), "i"+strconv.Itoa(i%5)
		v := float64(i % 4)
		samples = append(samples,
			Sample{Labels: labels.FromStrings("__name__", "http", "path", path, "code", code, "instance", inst), T: ts, V: v},
			Sample{Labels: labels.FromStrings("__name__", "reqs", "path", path, "code", code, "instance", inst), T: ts, V: v},
		)
	}
	full := newCache()
	if _, err := full.InsertBatch(samples); err != nil {
		t.Fatal(err)
	}
	shapes := []TopKQuery{
		{Metric: "http", Agg: true, Grouping: []string{"path"}},
		{Metric: "http", Agg: true, Grouping: []string{"instance"}, Without: true},
		{Metric: "http"},
		{Metric: "reqs", Agg: true, Grouping: []string{"code"}},
		{Metric: "reqs", Agg: true, Grouping: []string{"path", "code"},
			Matchers: []*labels.Matcher{labels.MustNewMatcher(labels.MatchRegexp, "path", "/w.*")}},
	}
	for _, r := range [][2]int64{{2000, 3000}, {3000, 5000}, {1000, 4000}} {
		only := newCache()
		var in []Sample
		for _, s := range samples {
			if s.T > r[0] && s.T <= r[1] { // the range (r0, r1]
				in = append(in, s)
			}
		}
		if _, err := only.InsertBatch(in); err != nil {
			t.Fatal(err)
		}
		for _, shape := range shapes {
			for _, k := range []int{1, 5, 1000} {
				q := shape
				q.Func, q.RangeMS, q.K = "sum_over_time", r[1]-r[0], k
				got, gotStats, gotOK, gotErr := full.TopK(q, r[1])
				want, wantStats, wantOK, wantErr := only.TopK(q, r[1])
				if !gotOK || !reflect.DeepEqual(got, want) || gotStats != wantStats || gotOK != wantOK || gotErr != wantErr {
					t.Errorf("range %v %+v:\n got %v %+v %v %v\nwant %v %+v %v %v", r, q, got, gotStats, gotOK, gotErr, want, wantStats, wantOK, wantErr)
				}
			}
		}
	}
}

// TestTopKWindowEndsAtEvalTime: the cache's windows are (kW, (k+1)W], like
// PromQL's and MetricsQL's range (t-W, t]: a sample stamped exactly t counts
// at t and one stamped t-W does not. a=1 at 500 and b=5 at 1000 make b the
// top-1 at 1000. The same holds for the per-series layer.
func TestTopKWindowEndsAtEvalTime(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 4, InitCol: 64, TopKOverTimeHeavyHitters: 4,
		TopKGroupBy: map[string][]string{"reqs": {"path"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		path string
		t    int64
		v    float64
	}{{"/zero", 0, 100}, {"/a", 500, 1}, {"/b", 1000, 5}, {"/c", 1100, 1}} {
		if err := c.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", s.path), s.t, s.v); err != nil {
			t.Fatal(err)
		}
	}
	q := TopKQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"path"}}
	groups, _, ok, err := c.TopK(q, 1000)
	if err != nil || !ok || len(groups) != 1 || groups[0].Labels.Get("path") != "/b" || groups[0].Value != 5 {
		t.Errorf("topk(1) at 1000 = %+v ok=%v err=%v, want /b 5", groups, ok, err)
	}
	b := labels.FromStrings("__name__", "reqs", "path", "/b")
	if rows, _, ok := c.TopKOverTime(b, 1, 0, 999); !ok || len(rows) != 1 || rows[0].Value != 5 {
		t.Errorf("topk_over_time of /b over (0, 1000] = %+v ok=%v, want value 5", rows, ok)
	}
	zero := labels.FromStrings("__name__", "reqs", "path", "/zero")
	if rows, _, ok := c.TopKOverTime(zero, 1, 0, 999); ok && len(rows) != 0 {
		t.Errorf("topk_over_time of /zero over (0, 1000] = %+v, want nothing: its sample at 0 is outside", rows)
	}
}
