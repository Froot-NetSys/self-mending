package sketchcache

import (
	sm "github.com/froot-netsys/self-mending"
	"github.com/prometheus/prometheus/model/labels"
)

// PointQuery describes `sum by (Grouping) (Func(Metric{Matchers}[RangeMS]))`
// whose matchers pin one key of the metric's shared sketch (pattern P5), e.g.
// `sum by (src_ip) (sum_over_time(m{src_ip="10.0.0.1"}[10m]))`. Grouping nil
// is `sum (...)`, which yields one series with no labels.
//
// It is answerable (Cache.PointCanAnswer) when:
//   - Func is the rollup the shared sketches accumulate (topk.rollup);
//   - RangeMS is a positive whole number of windows;
//   - the metric has a topk.group_by entry;
//   - every key label has exactly one equality matcher with a non-empty value,
//     and there is no other matcher (besides __name__="Metric"), so the
//     selected series are exactly the ones folded into that one key;
//   - every Grouping label is a key label, so the matchers fix the one output
//     group's labels.
type PointQuery struct {
	Metric   string            // the metric name selecting the bucket
	Func     string            // the inner rollup: "sum_over_time" or "count_over_time"
	RangeMS  int64             // the inner rollup's range
	Matchers []*labels.Matcher // matchers on the inner selector; a __name__ one is ignored
	Grouping []string          // the by label list; nil for sum(...)
}

// PointCanAnswer reports whether q can be answered from the shared per-metric
// sketch; see PointQuery for the rule.
func (c *Cache) PointCanAnswer(q PointQuery) bool {
	if c.topk == nil {
		return false
	}
	_, _, ok := c.topk.pointKey(q)
	return ok
}

// Point answers q at instant tMS from the Count-Min estimate of the one key
// q's matchers pin, merged over the windows covering (tMS-q.RangeMS, tMS], as
// in PromQL and MetricsQL. The result has at most one group, labelled with
// q.Grouping's matcher values. The stats describe the layer's sketch (see
// TopKStats: a cms layer reports no unseen error).
//
// A key no window of the range inserted yields an empty answer (ok=true, no
// group), matching the engine's empty result: the range holds no sample of
// it, wherever else the key was seen. Only a key registry can tell that: a
// heavy-hitters heap holds only each window's top keys, so a heap-backed
// bucket answers a key that is in a covered window's heap and declines
// (ok=false) any other key, which the engine then evaluates.
//
// The bool is false when the cache declines: q is not answerable, the range
// (tMS-q.RangeMS, tMS] is not exactly a run of whole windows (tMS off the
// window grid), or the metric's windows do not cover it.
func (c *Cache) Point(q PointQuery, tMS int64) ([]TopKGroup, TopKStats, bool) {
	if c.topk == nil {
		return nil, TopKStats{}, false
	}
	key, out, ok := c.topk.pointKey(q)
	if !ok {
		return nil, TopKStats{}, false
	}
	est, seen, stats, ok := c.topk.point(q.Metric, key, tMS-q.RangeMS, tMS-1)
	if !ok {
		return nil, TopKStats{}, false
	}
	if !seen {
		return nil, stats, true
	}
	return []TopKGroup{{Labels: out, Value: est, Keys: 1}}, stats, true
}

// pointKey returns the sketch key q pins and the labels of its one output
// group, or false when q is not a point query this index can answer.
func (i *topkIndex) pointKey(q PointQuery) (string, labels.Labels, bool) {
	if q.Metric == "" || q.RangeMS <= 0 || q.RangeMS%i.cfg.WindowMS != 0 {
		return "", labels.EmptyLabels(), false
	}
	if q.Func != "sum_over_time" && q.Func != "count_over_time" {
		return "", labels.EmptyLabels(), false
	}
	if hhMetricFor(q.Func) != i.cfg.Rollup {
		return "", labels.EmptyLabels(), false
	}
	names, configured := i.grouping(q.Metric)
	if !configured {
		return "", labels.EmptyLabels(), false
	}
	inKey := make(map[string]bool, len(names))
	for _, n := range names {
		inKey[n] = true
	}
	values := make(map[string]string, len(names))
	for _, m := range q.Matchers {
		if m.Name == labels.MetricName {
			if m.Type != labels.MatchEqual || m.Value != q.Metric {
				return "", labels.EmptyLabels(), false
			}
			continue
		}
		if !inKey[m.Name] || m.Type != labels.MatchEqual || m.Value == "" {
			return "", labels.EmptyLabels(), false
		}
		if _, dup := values[m.Name]; dup {
			return "", labels.EmptyLabels(), false
		}
		values[m.Name] = m.Value
	}
	if len(values) != len(names) {
		return "", labels.EmptyLabels(), false
	}
	b := labels.NewScratchBuilder(len(q.Grouping))
	added := make(map[string]bool, len(q.Grouping))
	for _, l := range q.Grouping {
		if !inKey[l] {
			return "", labels.EmptyLabels(), false
		}
		if !added[l] {
			added[l] = true
			b.Add(l, values[l])
		}
	}
	b.Sort()
	return i.encodeKey(q.Metric, labels.FromMap(values)), b.Labels(), true
}

// point estimates one key of bucket id over [mint, maxt]. seen reports whether
// a window covering the range inserted key; ok is false when the range is not
// exactly a run of whole windows, the windows do not cover it, or the bucket
// keeps a heap and no covered window's heap holds key.
func (i *topkIndex) point(id, key string, mint, maxt int64) (est float64, seen bool, stats TopKStats, ok bool) {
	if !onWindowGrid(mint, maxt, i.cfg.WindowMS) {
		return 0, false, TopKStats{}, false
	}
	b := i.existingBucket(id)
	if b == nil {
		return 0, false, TopKStats{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	wins := b.coveredWindows(mint, maxt)
	if len(wins) == 0 {
		return 0, false, TopKStats{}, false
	}
	entry := b.keys[key] // nil for a heap-backed bucket, or a key no retained window holds
	for _, w := range wins {
		if b.usesHeap() {
			seen = w.hh != nil && heapHolds(w.hh, key)
		} else {
			seen = entry != nil && w.hasKeyID(entry.id)
		}
		if seen {
			break
		}
	}
	if b.usesHeap() && !seen {
		return 0, false, TopKStats{}, false
	}
	stats, _ = i.windowStats(b, wins)
	if seen {
		sketches := make([]sm.SelfMendingCountMinSketch, len(wins))
		for j, w := range wins {
			sketches[j] = w.cms
		}
		est = sm.RangeEstimate(key, sketches)
	}
	return est, seen, stats, true
}

func heapHolds(h *sm.TopKHeap, key string) bool {
	for _, k := range h.Keys() {
		if k == key {
			return true
		}
	}
	return false
}
