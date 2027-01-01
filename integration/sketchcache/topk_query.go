package sketchcache

import (
	"container/heap"
	"slices"

	"github.com/prometheus/prometheus/model/labels"
)

// TopKGroup is one output row of a topk query: the group's labels and its
// summed estimate. Callers that need a stable
// identity for a group can use Labels.String().
type TopKGroup struct {
	Labels labels.Labels
	Value  float64
	Keys   int // how many sketch keys folded into this group
}

// TopKConfigured reports whether the shared per-metric sketch tier is
// enabled at all (Config.TopKDisabled was false at construction). A caller
// should treat "not configured" the same as "declines" -- there is nothing
// to answer topk(...) from.
func (c *Cache) TopKConfigured() bool { return c.topk != nil }

// TopKCanAnswer reports whether q can be answered from the shared per-metric
// sketch -- see topkIndex.canAnswer for the full eligibility rule (rollup
// match, key coverage, heap soundness).
func (c *Cache) TopKCanAnswer(q TopKQuery) bool {
	return c.topk != nil && c.topk.canAnswer(q)
}

// TopK answers q at instant tMS: the K largest groups, ranked by their
// summed sketch estimate.
//
// Every key the covered windows inserted is probed once, the estimates are
// folded by group, and the K largest groups are returned. Count-Min
// estimates never undershoot for non-negative samples, so a heavy group
// cannot be ranked below a light one by more than the envelope in the
// returned TopKStats; ties closer than the envelope may be ordered
// arbitrarily (but deterministically, breaking on the group's label string).
//
// The range is (tMS-q.RangeMS, tMS], as in PromQL and MetricsQL. The bool is
// false when the cache declines: no key matches, the range is not exactly a
// run of whole windows (tMS off the window grid, or RangeMS not a multiple
// of the window), or the metric's retained windows do not cover it.
func (c *Cache) TopK(q TopKQuery, tMS int64) ([]TopKGroup, TopKStats, bool, error) {
	if c.topk == nil {
		return nil, TopKStats{}, false, nil
	}
	var (
		groups []topkGroupAcc
		stats  TopKStats
	)
	ok, err := c.topk.withRange(q.Metric, tMS-q.RangeMS, tMS-1, func(v *topkView) error {
		stats = v.stats
		groups = foldGroups(v, q)
		return nil
	})
	if err != nil || !ok {
		return nil, TopKStats{}, false, err
	}
	if len(groups) == 0 {
		// Nothing this metric's sketch knows about matches: a caller with a
		// real backend may still have the series, so decline rather than
		// answer with an empty result.
		return nil, TopKStats{}, false, nil
	}

	top := topGroups(groups, q)
	out := make([]TopKGroup, len(top))
	for i, g := range top {
		out[i] = TopKGroup{Labels: groupLabels(g.first, q), Value: g.value, Keys: g.keys}
	}
	return out, stats, true, nil
}

// topkGroupAcc is one group of a TopK answer while keys are folded into it.
// It keeps the first key's labels rather than the group's own: those are
// built only for the K groups returned, and the group's label string only to
// break a tie in the ranking.
type topkGroupAcc struct {
	first labels.Labels // labels of the group's first key
	sig   string        // groupLabels(first, q).String(), or "" until a tie needs it
	value float64
	keys  int
	next  int // the next group in the same hash chain, or -1
}

func (g *topkGroupAcc) signature(q TopKQuery) string {
	if g.sig == "" {
		g.sig = groupLabels(g.first, q).String()
	}
	return g.sig
}

// topGroups returns the q.K highest-ranked groups, best first: the larger
// value ranks higher, and a tie goes to the smaller label string. It keeps
// the K best seen so far in a min-heap, so a group's label string is built
// only when it ties with the heap's weakest member.
func topGroups(groups []topkGroupAcc, q TopKQuery) []*topkGroupAcc {
	h := &groupHeap{q: q}
	for i := range groups {
		g := &groups[i]
		switch {
		case len(h.groups) < q.K:
			heap.Push(h, g)
		case q.K > 0 && h.ranksBelow(h.groups[0], g):
			h.groups[0] = g
			heap.Fix(h, 0)
		}
	}
	top := make([]*topkGroupAcc, len(h.groups))
	for i := len(top) - 1; i >= 0; i-- {
		top[i] = heap.Pop(h).(*topkGroupAcc)
	}
	return top
}

// groupHeap is a min-heap of groups by rank: groups[0] is the weakest.
type groupHeap struct {
	q      TopKQuery
	groups []*topkGroupAcc
}

func (h *groupHeap) ranksBelow(a, b *topkGroupAcc) bool {
	if a.value != b.value {
		return a.value < b.value
	}
	return a.signature(h.q) > b.signature(h.q)
}

func (h *groupHeap) Len() int           { return len(h.groups) }
func (h *groupHeap) Less(i, j int) bool { return h.ranksBelow(h.groups[i], h.groups[j]) }
func (h *groupHeap) Swap(i, j int)      { h.groups[i], h.groups[j] = h.groups[j], h.groups[i] }
func (h *groupHeap) Push(x any)         { h.groups = append(h.groups, x.(*topkGroupAcc)) }
func (h *groupHeap) Pop() any {
	g := h.groups[len(h.groups)-1]
	h.groups = h.groups[:len(h.groups)-1]
	return g
}

// foldGroups probes every key of v matching q once and sums the estimates
// by group. Groups are found by a hash of the key's grouping labels, with
// sameGroup settling hash collisions, so no per-key labels or strings are
// built.
func foldGroups(v *topkView, q TopKQuery) []topkGroupAcc {
	names := slices.Clone(q.Grouping)
	slices.Sort(names)
	names = slices.Compact(names)

	var (
		groups []topkGroupAcc
		buf    []byte
		h      uint64
	)
	groups = make([]topkGroupAcc, 0, len(v.keys))
	byHash := make(map[uint64]int, len(v.keys))
	for _, k := range v.keys {
		if !matchesTopK(k.labels, q.Matchers) {
			continue
		}
		switch {
		case !q.Agg:
			h = k.labels.Hash()
		case q.Without:
			h, buf = k.labels.HashWithoutLabels(buf, names...)
		default:
			h, buf = k.labels.HashForLabels(buf, names...)
		}
		head, found := byHash[h]
		if !found {
			head = -1
		}
		i := head
		for i >= 0 && !sameGroup(groups[i].first, k.labels, q) {
			i = groups[i].next
		}
		if i < 0 {
			i = len(groups)
			groups = append(groups, topkGroupAcc{first: k.labels, next: head})
			byHash[h] = i
		}
		groups[i].value += v.estimate(k.key)
		groups[i].keys++
	}
	return groups
}

// sameGroup reports whether two keys' labels fall in the same group of q,
// i.e. groupLabels(a, q) equals groupLabels(b, q), without building either.
func sameGroup(a, b labels.Labels, q TopKQuery) bool {
	switch {
	case !q.Agg:
		return labels.Equal(a, b)
	case !q.Without:
		for _, name := range q.Grouping {
			if a.Get(name) != b.Get(name) {
				return false
			}
		}
		return true
	}
	dropped := func(name string) bool {
		return name == labels.MetricName || slices.Contains(q.Grouping, name)
	}
	same := true
	check := func(x, y labels.Labels) {
		x.Range(func(l labels.Label) {
			if same && !dropped(l.Name) && y.Get(l.Name) != l.Value {
				same = false
			}
		})
	}
	check(a, b)
	check(b, a)
	return same
}

// TopKGroupKey reports the labels the metric's shared sketch is keyed by, and
// whether a key is configured at all (false means series identity). Useful
// for a caller building the same topk_cms_key/topk_candidate_source
// diagnostics.
func (c *Cache) TopKGroupKey(metric string) ([]string, bool) {
	if c.topk == nil {
		return nil, false
	}
	return c.topk.grouping(metric)
}

// matchesTopK evaluates a query's matchers against a sketch key's labels.
// The metric name selects the bucket, so it takes no part; topkIndex.canAnswer
// has already guaranteed every other matcher names a label the key carries.
func matchesTopK(klabels labels.Labels, matchers []*labels.Matcher) bool {
	for _, m := range matchers {
		if m.Name == labels.MetricName {
			continue
		}
		if !m.Matches(klabels.Get(m.Name)) {
			return false
		}
	}
	return true
}

// groupLabels reduces a sketch key's labels to its group signature, following
// Prometheus aggregation semantics: `by (l...)` keeps only the listed labels,
// `without (l...)` drops the listed labels and __name__, and an unaggregated
// topk keeps the full label set.
func groupLabels(lset labels.Labels, q TopKQuery) labels.Labels {
	if !q.Agg {
		return lset
	}
	b := labels.NewBuilder(lset)
	if q.Without {
		b.Del(labels.MetricName)
		b.Del(q.Grouping...)
		return b.Labels()
	}
	keep := make(map[string]bool, len(q.Grouping))
	for _, name := range q.Grouping {
		keep[name] = true
	}
	lset.Range(func(l labels.Label) {
		if !keep[l.Name] {
			b.Del(l.Name)
		}
	})
	return b.Labels()
}

// ThresholdCanAnswer reports whether `sum by (G) (F(m[RangeMS])) > theta`
// (q's shape, K ignored) can be answered from the threshold-admitted
// candidate sets (Config.TopKThreshold) with every group above theta
// returned. The sets are complete for the range when theta / N >= the
// admission threshold, N = RangeMS / window: a key whose sum over N windows
// exceeds theta exceeds theta / N in at least one of them, so its running
// estimate (a Count-Min estimate never undershoots non-negative mass)
// reached the admission threshold there. It also needs the grouping to be
// the metric's whole key (each group is one key) and no label matchers.
func (c *Cache) ThresholdCanAnswer(q TopKQuery, theta float64) bool {
	if c.topk == nil {
		return false
	}
	return c.topk.thresholdSound(q, theta)
}

func (i *topkIndex) thresholdSound(q TopKQuery, theta float64) bool {
	if i.cfg.Threshold <= 0 || q.Metric == "" || !q.Agg || q.Without || hhMetricFor(q.Func) != i.cfg.Rollup {
		return false
	}
	names, ok := i.grouping(q.Metric)
	if !ok || q.RangeMS <= 0 || q.RangeMS%i.cfg.WindowMS != 0 {
		return false
	}
	for _, m := range q.Matchers {
		if m.Name != labels.MetricName {
			return false
		}
	}
	seen := make(map[string]bool, len(q.Grouping))
	for _, l := range q.Grouping {
		seen[l] = true
	}
	if len(seen) != len(names) {
		return false
	}
	for _, n := range names {
		if !seen[n] {
			return false
		}
	}
	n := float64(q.RangeMS / i.cfg.WindowMS)
	return theta/n >= i.cfg.Threshold
}

// AboveThreshold answers `sum by (G) (F(m[RangeMS])) > theta` at instant
// tMS: every group whose summed estimate over the covered windows exceeds
// theta, largest first (ties by label string). Candidates are the union of
// the covered windows' threshold-admitted sets, each estimated on the
// covered sketches as TopK estimates registry keys. The bool is false when
// the cache declines (ThresholdCanAnswer, an uncovered range, or no
// candidates and no data).
func (c *Cache) AboveThreshold(q TopKQuery, theta float64, tMS int64) ([]TopKGroup, TopKStats, bool, error) {
	if !c.ThresholdCanAnswer(q, theta) {
		return nil, TopKStats{}, false, nil
	}
	var (
		groups []topkGroupAcc
		stats  TopKStats
	)
	ok, err := c.topk.withRange(q.Metric, tMS-q.RangeMS, tMS-1, func(v *topkView) error {
		stats = v.stats
		groups = foldGroups(v, q)
		return nil
	})
	if err != nil || !ok {
		return nil, TopKStats{}, false, err
	}
	out := make([]TopKGroup, 0)
	for gi := range groups {
		g := &groups[gi]
		if g.value > theta {
			out = append(out, TopKGroup{Labels: groupLabels(g.first, q), Value: g.value, Keys: g.keys})
		}
	}
	slices.SortFunc(out, func(a, b TopKGroup) int {
		switch {
		case a.Value > b.Value:
			return -1
		case a.Value < b.Value:
			return 1
		}
		return labels.Compare(a.Labels, b.Labels)
	})
	return out, stats, true, nil
}
