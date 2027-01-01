package sketchcache

import (
	"fmt"
	"math"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func eq(name, value string) *labels.Matcher {
	return labels.MustNewMatcher(labels.MatchEqual, name, value)
}

// flowCache keys "flow" by (dst, src) and ingests two windows of
// [0,1000) and [1000,2000): per (src,dst) a few samples on two instances.
func flowCache(t *testing.T, cfg Config) *Cache {
	t.Helper()
	cfg.WindowMS, cfg.Retain, cfg.Row, cfg.InitCol, cfg.TargetError = 1000, 8, 5, 64, 1.0
	cfg.TopKGroupBy = map[string][]string{"flow": {"src", "dst"}}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, ts := range []int64{100, 1100} {
		for _, s := range []struct {
			src, dst, inst string
			v              float64
		}{
			{"a", "x", "i1", 10}, {"a", "x", "i2", 5}, {"a", "y", "i1", 7}, {"b", "x", "i1", 3},
		} {
			lset := labels.FromStrings("__name__", "flow", "src", s.src, "dst", s.dst, "instance", s.inst)
			if err := c.InsertOrCreate(lset, ts, s.v); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}
	return c
}

func TestPointSumAndCount(t *testing.T) {
	for _, tc := range []struct {
		rollup string
		want1w float64 // (a,x) over one window
	}{
		{"sum_over_time", 15},
		{"count_over_time", 2},
	} {
		t.Run(tc.rollup, func(t *testing.T) {
			c := flowCache(t, Config{TopKRollup: tc.rollup})
			for _, g := range []struct {
				by   []string
				want labels.Labels
			}{
				{[]string{"src", "dst"}, labels.FromStrings("dst", "x", "src", "a")},
				{[]string{"src"}, labels.FromStrings("src", "a")},
				{nil, labels.EmptyLabels()},
			} {
				q := PointQuery{Metric: "flow", Func: tc.rollup, RangeMS: 1000, Grouping: g.by,
					Matchers: []*labels.Matcher{eq("__name__", "flow"), eq("src", "a"), eq("dst", "x")}}
				if !c.PointCanAnswer(q) {
					t.Fatalf("by %v: must be answerable", g.by)
				}
				groups, stats, ok := c.Point(q, 1000)
				if !ok || len(groups) != 1 {
					t.Fatalf("by %v: ok=%v groups=%+v", g.by, ok, groups)
				}
				if groups[0].Value != tc.want1w || !labels.Equal(groups[0].Labels, g.want) {
					t.Errorf("by %v: got %v %v, want %v %v", g.by, groups[0].Labels, groups[0].Value, g.want, tc.want1w)
				}
				if stats.Windows != 1 || stats.Samples != 4 {
					t.Errorf("stats = %+v, want 1 window of 4 samples", stats)
				}
			}
			// Two windows merge.
			q := PointQuery{Metric: "flow", Func: tc.rollup, RangeMS: 2000, Grouping: []string{"src"},
				Matchers: []*labels.Matcher{eq("src", "a"), eq("dst", "x")}}
			groups, stats, ok := c.Point(q, 2000)
			if !ok || len(groups) != 1 || groups[0].Value != 2*tc.want1w || stats.Windows != 2 {
				t.Fatalf("two windows: ok=%v groups=%+v stats=%+v, want %v", ok, groups, stats, 2*tc.want1w)
			}
		})
	}
}

func TestPointNeverSeenKeyIsEmpty(t *testing.T) {
	c := flowCache(t, Config{})
	q := PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: 1000, Grouping: []string{"src"},
		Matchers: []*labels.Matcher{eq("src", "b"), eq("dst", "y")}}
	groups, _, ok := c.Point(q, 1000)
	if !ok || len(groups) != 0 {
		t.Fatalf("never-seen key: ok=%v groups=%+v, want an empty answer", ok, groups)
	}
}

// TestPointKeySeenOnlyOutsideRangeIsEmpty: never-seen is decided per range.
// A key inserted only in window 0 has no sample in window 1, so a query over
// window 1 answers empty, as the engine would, rather than the key's
// collision mass; over both windows it is seen. That holds for a closed
// window and the open one.
func TestPointKeySeenOnlyOutsideRangeIsEmpty(t *testing.T) {
	c := flowCache(t, Config{})
	ins := func(src string, ts int64) {
		lset := labels.FromStrings("__name__", "flow", "src", src, "dst", "z", "instance", "i1")
		if err := c.InsertOrCreate(lset, ts, 4); err != nil {
			t.Fatal(err)
		}
	}
	ins("early", 1500) // window 1 only
	ins("late", 2500)  // window 2 only; closes window 1
	q := func(src string, rangeMS, tMS int64) []TopKGroup {
		groups, _, ok := c.Point(PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: rangeMS,
			Grouping: []string{"src"}, Matchers: []*labels.Matcher{eq("src", src), eq("dst", "z")}}, tMS)
		if !ok {
			t.Fatalf("%s over [%d, %d): declined", src, tMS-rangeMS, tMS)
		}
		return groups
	}
	if g := q("early", 1000, 3000); len(g) != 0 {
		t.Errorf("key seen only in window 1, queried over open window 2: %+v, want empty", g)
	}
	if g := q("late", 1000, 2000); len(g) != 0 {
		t.Errorf("key seen only in window 2, queried over closed window 1: %+v, want empty", g)
	}
	if g := q("early", 1000, 2000); len(g) != 1 || g[0].Value != 4 {
		t.Errorf("key in closed window 1: %+v, want 4", g)
	}
	if g := q("late", 1000, 3000); len(g) != 1 || g[0].Value != 4 {
		t.Errorf("key in open window 2: %+v, want 4", g)
	}
	if g := q("early", 2000, 3000); len(g) != 1 || g[0].Value != 4 {
		t.Errorf("key in one of two windows: %+v, want 4", g)
	}
}

// TestPointDeclinesOffWindowGrid: [tMS-range, tMS) must be exactly a run of
// whole windows; a mid-window tMS straddles two windows and falls through.
func TestPointDeclinesOffWindowGrid(t *testing.T) {
	c := flowCache(t, Config{})
	q := PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: 1000, Grouping: []string{"src"},
		Matchers: []*labels.Matcher{eq("src", "a"), eq("dst", "x")}}
	if groups, _, ok := c.Point(q, 2000); !ok || len(groups) != 1 || groups[0].Value != 15 {
		t.Errorf("aligned t=2000: ok=%v %+v, want 15", ok, groups)
	}
	for _, tMS := range []int64{1500, 1999, 2001} {
		if groups, _, ok := c.Point(q, tMS); ok {
			t.Errorf("t=%d: answered %+v, want a decline", tMS, groups)
		}
	}
}

func TestPointDeclines(t *testing.T) {
	c := flowCache(t, Config{})
	base := func() PointQuery {
		return PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: 1000, Grouping: []string{"src"},
			Matchers: []*labels.Matcher{eq("src", "a"), eq("dst", "x")}}
	}
	cases := map[string]func(q *PointQuery){
		"key label missing from matchers": func(q *PointQuery) { q.Matchers = q.Matchers[:1] },
		"regex matcher on a key label": func(q *PointQuery) {
			q.Matchers[1] = labels.MustNewMatcher(labels.MatchRegexp, "dst", "x")
		},
		"not-equal matcher on a key label": func(q *PointQuery) {
			q.Matchers[1] = labels.MustNewMatcher(labels.MatchNotEqual, "dst", "y")
		},
		"empty value": func(q *PointQuery) { q.Matchers[1] = eq("dst", "") },
		"two matchers on one key label": func(q *PointQuery) {
			q.Matchers = append(q.Matchers, eq("dst", "y"))
		},
		"extra matcher on a non-key label": func(q *PointQuery) {
			q.Matchers = append(q.Matchers, eq("instance", "i1"))
		},
		"by label not in the key":  func(q *PointQuery) { q.Grouping = []string{"instance"} },
		"wrong rollup":             func(q *PointQuery) { q.Func = "count_over_time" },
		"unknown rollup":           func(q *PointQuery) { q.Func = "rate" },
		"range not a whole window": func(q *PointQuery) { q.RangeMS = 1500 },
		"metric without group_by":  func(q *PointQuery) { q.Metric = "other" },
		"no metric name":           func(q *PointQuery) { q.Metric = "" },
		"other __name__ matcher type": func(q *PointQuery) {
			q.Matchers = append(q.Matchers, labels.MustNewMatcher(labels.MatchRegexp, "__name__", "flow"))
		},
	}
	for name, mutate := range cases {
		q := base()
		mutate(&q)
		if c.PointCanAnswer(q) {
			t.Errorf("%s: PointCanAnswer = true, want a decline", name)
		}
		if _, _, ok := c.Point(q, 1000); ok {
			t.Errorf("%s: Point answered, want a decline", name)
		}
	}
	// Answerable shape, but the range is not covered by retained windows.
	q := base()
	if _, _, ok := c.Point(q, 10_000); ok {
		t.Errorf("uncovered range answered")
	}
	q.RangeMS = 3000
	if _, _, ok := c.Point(q, 2000); ok {
		t.Errorf("range reaching before the first window answered")
	}
	// A metric with a group_by entry but no samples yet has no bucket.
	c2 := newGroupKeyedCache(t, map[string][]string{"flow": {"src"}})
	if _, _, ok := c2.Point(PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: 1000,
		Matchers: []*labels.Matcher{eq("src", "a")}}, 1000); ok {
		t.Errorf("empty bucket answered")
	}
	// The shared sketches disabled.
	c3, err := New(Config{WindowMS: 1000, TopKDisabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if c3.PointCanAnswer(base()) {
		t.Errorf("disabled cache answers")
	}
}

// TestPointFromHeap: the sketch estimates any key, so a heap-backed bucket
// answers a key its heap holds, and declines one it evicted or never saw --
// it cannot tell those apart.
func TestPointFromHeap(t *testing.T) {
	c := newHeapCache(t, 3)
	for i := 0; i < 20; i++ {
		lset := labels.FromStrings("__name__", "reqs", "path", fmt.Sprintf("p%02d", i))
		if err := c.InsertOrCreate(lset, int64(i)+1, float64(i+1)); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	at := func(path string) ([]TopKGroup, TopKStats, bool) {
		return c.Point(PointQuery{Metric: "reqs", Func: "sum_over_time", RangeMS: 1000, Grouping: []string{"path"},
			Matchers: []*labels.Matcher{eq("path", path)}}, 1000)
	}
	groups, stats, ok := at("p19")
	if !ok || len(groups) != 1 || groups[0].Value < 20 || !stats.FromHeap {
		t.Fatalf("heavy key: ok=%v groups=%+v stats=%+v, want >= 20 from the heap", ok, groups, stats)
	}
	if _, _, ok := at("p00"); ok {
		t.Errorf("evicted key answered; the heap cannot tell it from a never-seen one")
	}
	if _, _, ok := at("nope"); ok {
		t.Errorf("never-seen key answered from a heap")
	}
}

// TestPointKeyIDReuse: a key entry evicted with its last window frees its
// id for the next new key. The never-seen check must still be per key and
// per window: the new key is seen only where it was inserted, and the
// evicted key, inserted again later, only in its new window.
func TestPointKeyIDReuse(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 1, InitCol: 64,
		TopKGroupBy: map[string][]string{"flow": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	ins := func(src string, ts int64) {
		if err := c.InsertOrCreate(labels.FromStrings("__name__", "flow", "src", src), ts, 3); err != nil {
			t.Fatal(err)
		}
	}
	seen := func(src string, tMS int64) bool {
		groups, _, ok := c.Point(PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: 1000,
			Grouping: []string{"src"}, Matchers: []*labels.Matcher{eq("src", src)}}, tMS)
		if !ok {
			t.Fatalf("%s at %d: declined", src, tMS)
		}
		return len(groups) == 1
	}
	ins("x", 500)  // window (0, 1000]
	ins("z", 1500) // (1000, 2000]
	ins("y", 2500) // (2000, 3000]: evicts (0, 1000], freeing x's id for y
	if !seen("y", 3000) || seen("y", 2000) || seen("x", 2000) || !seen("z", 2000) {
		t.Errorf("after reuse: y@3000=%v y@2000=%v x@2000=%v z@2000=%v, want true false false true",
			seen("y", 3000), seen("y", 2000), seen("x", 2000), seen("z", 2000))
	}
	ins("x", 3500) // (3000, 4000]: x again, with a new entry
	if !seen("x", 4000) || seen("x", 3000) || !seen("y", 3000) {
		t.Errorf("x back: x@4000=%v x@3000=%v y@3000=%v, want true false true", seen("x", 4000), seen("x", 3000), seen("y", 3000))
	}
}

// TestPointStatsFollowLayerSketch: a point answer's stats describe the
// layer's sketch kind. A cms layer reports no unseen error and its whole
// width as SubCol; a self-mending layer splits its width over its
// sub-sketches.
func TestPointStatsFollowLayerSketch(t *testing.T) {
	q := PointQuery{Metric: "flow", Func: "sum_over_time", RangeMS: 2000, Grouping: []string{"src"},
		Matchers: []*labels.Matcher{eq("src", "a"), eq("dst", "x")}}

	cms := flowCache(t, Config{TopKSketch: SketchCMS, TopKInitCol: 256})
	groups, stats, ok := cms.Point(q, 2000)
	if !ok || len(groups) != 1 || groups[0].Value != 30 {
		t.Fatalf("cms: ok=%v groups=%+v, want (a,x)=30", ok, groups)
	}
	if stats.Sketch != SketchCMS || stats.Unseen != 0 {
		t.Errorf("cms: sketch=%q unseen=%v, want cms with no unseen error", stats.Sketch, stats.Unseen)
	}
	if stats.SubCol != 256 || stats.Epsilon != math.E/256 {
		t.Errorf("cms: subCol=%d epsilon=%v, want the whole width 256 and e/256", stats.SubCol, stats.Epsilon)
	}
	if got, want := stats.Envelope(q.Func, groups[0].Keys), math.E/256*stats.AbsMass; got != want {
		t.Errorf("cms: envelope=%v, want epsilon x L1 = %v", got, want)
	}

	sm := flowCache(t, Config{TopKInitCol: 256})
	_, stats, ok = sm.Point(q, 2000)
	if !ok || stats.Sketch != SketchSelfMending {
		t.Fatalf("self-mending: ok=%v sketch=%q", ok, stats.Sketch)
	}
	if stats.SubCol != 256/selfMendingSubSketches {
		t.Errorf("self-mending: subCol=%d, want %d", stats.SubCol, 256/selfMendingSubSketches)
	}
}
