package sketchcache

import (
	"reflect"
	"sort"
	"strconv"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// topKReference is TopK as it was before groups were folded by hash: one
// groupLabels and label string per key, a map by label string, and a full
// sort. TopK must answer exactly as it does.
func topKReference(c *Cache, q TopKQuery, tMS int64) ([]TopKGroup, TopKStats, bool, error) {
	type acc struct {
		labels labels.Labels
		sig    string
		value  float64
		keys   int
	}
	var (
		groups []acc
		stats  TopKStats
	)
	ok, err := c.topk.withRange(q.Metric, tMS-q.RangeMS, tMS-1, func(v *topkView) error {
		stats = v.stats
		byGroup := make(map[string]*acc, len(v.keys))
		var order []*acc
		for _, k := range v.keys {
			if !matchesTopK(k.labels, q.Matchers) {
				continue
			}
			g := groupLabels(k.labels, q)
			sig := g.String()
			row := byGroup[sig]
			if row == nil {
				row = &acc{labels: g, sig: sig}
				byGroup[sig] = row
				order = append(order, row)
			}
			row.value += v.estimate(k.key)
			row.keys++
		}
		for _, g := range order {
			groups = append(groups, *g)
		}
		return nil
	})
	if err != nil || !ok || len(groups) == 0 {
		return nil, TopKStats{}, false, err
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].value != groups[j].value {
			return groups[i].value > groups[j].value
		}
		return groups[i].sig < groups[j].sig
	})
	if len(groups) > q.K {
		groups = groups[:q.K]
	}
	out := make([]TopKGroup, len(groups))
	for i, g := range groups {
		out[i] = TopKGroup{Labels: g.labels, Value: g.value, Keys: g.keys}
	}
	return out, stats, true, nil
}

// TestTopKMatchesReference checks TopK against topKReference over by,
// without and unaggregated groupings, matchers, K from 0 to beyond the group
// count, and small integer values so that many groups tie.
func TestTopKMatchesReference(t *testing.T) {
	c, err := New(Config{
		WindowMS: 1000, Retain: 4, InitCol: 64,
		TopKGroupBy: map[string][]string{"reqs": {"code", "path"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var batch []Sample
	for i := range 3000 {
		ts := int64(i % 2000)
		path, code, inst := "/p"+strconv.Itoa(i%13), strconv.Itoa(200+i%4), "i"+strconv.Itoa(i%5)
		v := float64(i % 3)
		batch = append(batch,
			Sample{Labels: labels.FromStrings("__name__", "http", "path", path, "code", code, "instance", inst), T: ts, V: v},
			Sample{Labels: labels.FromStrings("__name__", "reqs", "path", path, "code", code, "instance", inst), T: ts, V: v},
		)
	}
	// Sorted by time so nothing is dropped late.
	sort.SliceStable(batch, func(i, j int) bool { return batch[i].T < batch[j].T })
	if failed, err := c.InsertBatch(batch); failed != 0 || err != nil {
		t.Fatalf("InsertBatch: %d failed, %v", failed, err)
	}

	pathRe := labels.MustNewMatcher(labels.MatchRegexp, "path", "/p(1|2|3).*")
	codeNe := labels.MustNewMatcher(labels.MatchNotEqual, "code", "201")
	shapes := []TopKQuery{
		{Metric: "http", Agg: true, Grouping: []string{"path"}},
		{Metric: "http", Agg: true, Grouping: []string{"path", "code", "path"}},
		{Metric: "http", Agg: true, Grouping: []string{"instance"}, Without: true},
		{Metric: "http", Agg: true, Grouping: nil, Without: true},
		{Metric: "http", Agg: true},
		{Metric: "http"},
		{Metric: "http", Agg: true, Grouping: []string{"code"}, Matchers: []*labels.Matcher{pathRe, codeNe}},
		{Metric: "http", Matchers: []*labels.Matcher{pathRe}},
		{Metric: "reqs", Agg: true, Grouping: []string{"code"}},
		{Metric: "reqs", Agg: true, Grouping: []string{"path", "code"}, Matchers: []*labels.Matcher{codeNe}},
	}
	for _, shape := range shapes {
		for _, k := range []int{0, 1, 3, 10, 1000} {
			for _, rangeMS := range []int64{1000, 2000} {
				q := shape
				q.Func, q.RangeMS, q.K = "sum_over_time", rangeMS, k
				got, gotStats, gotOK, gotErr := c.TopK(q, 2000)
				want, wantStats, wantOK, wantErr := topKReference(c, q, 2000)
				if !reflect.DeepEqual(got, want) || gotStats != wantStats || gotOK != wantOK || gotErr != wantErr {
					t.Errorf("%+v:\n got %v %v %v\nwant %v %v %v", q, got, gotOK, gotErr, want, wantOK, wantErr)
				}
				if wantOK && k > 0 && len(want) == 0 {
					t.Errorf("%+v: reference answered nothing", q)
				}
			}
		}
	}
}

// TestSameGroupAgreesWithGroupLabels checks the hash-collision fallback:
// sameGroup(a, b) holds exactly when groupLabels(a) equals groupLabels(b).
func TestSameGroupAgreesWithGroupLabels(t *testing.T) {
	sets := []labels.Labels{
		labels.FromStrings("__name__", "m", "a", "1", "b", "x"),
		labels.FromStrings("__name__", "m", "a", "1", "b", "y"),
		labels.FromStrings("__name__", "n", "a", "1", "b", "x"),
		labels.FromStrings("__name__", "m", "a", "2", "b", "x"),
		labels.FromStrings("__name__", "m", "a", "1"),
		labels.FromStrings("__name__", "m", "a", "1", "c", "z"),
		labels.FromStrings("a", "1", "b", "x"),
	}
	queries := []TopKQuery{
		{},
		{Agg: true},
		{Agg: true, Grouping: []string{"a"}},
		{Agg: true, Grouping: []string{"b", "a"}},
		{Agg: true, Grouping: []string{"__name__"}},
		{Agg: true, Without: true},
		{Agg: true, Without: true, Grouping: []string{"b"}},
		{Agg: true, Without: true, Grouping: []string{"b", "c"}},
	}
	for _, q := range queries {
		for _, a := range sets {
			for _, b := range sets {
				want := labels.Equal(groupLabels(a, q), groupLabels(b, q))
				if got := sameGroup(a, b, q); got != want {
					t.Errorf("%+v: sameGroup(%s, %s) = %v, want %v", q, a, b, got, want)
				}
			}
		}
	}
}
