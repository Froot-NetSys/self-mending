package self_mending

import (
	"container/heap"
	"fmt"
	"sort"
)

// HeavyHitterMetric selects the score a heavy-hitters heap ranks keys by.
//
// A Count-Min cell carries both an insertion count and a value-sum per key (see
// the layout comment in cms.go), so one sketch supports both rankings. One heap
// does not: it retains only its own highest-scoring keys, and the two rankings
// disagree. A key inserted often with tiny values is heavy by count and light by
// mass, so a mass-ranked heap evicts it — and a count-ranked top-k built from
// that heap's candidates never sees it at all. The failure is silent: the key is
// missing from the answer rather than merely ranked low.
//
// Whichever metric a caller ranks by, the score a key is *offered* with and the
// score it is later *re-estimated* with must be the same function. Estimate is
// the single place that mapping lives.
type HeavyHitterMetric int

const (
	// HHCount ranks by how many times a key was inserted (EstimateStringCount).
	// This is the classic frequency heavy-hitters problem, and the default.
	HHCount HeavyHitterMetric = iota
	// HHSum ranks by the total value mass inserted under a key
	// (EstimateStringSum). This is what a top-k over summed values needs, e.g.
	// PromQL's `topk(k, sum by (l) (sum_over_time(m[W])))`.
	HHSum

	numHeavyHitterMetrics
)

func (m HeavyHitterMetric) String() string {
	switch m {
	case HHCount:
		return "count"
	case HHSum:
		return "sum"
	default:
		return fmt.Sprintf("HeavyHitterMetric(%d)", int(m))
	}
}

// Valid reports whether m names a supported ranking.
func (m HeavyHitterMetric) Valid() bool { return m >= 0 && m < numHeavyHitterMetrics }

// Estimate reads this ranking's estimator for key out of a sketch. Both live in
// the same cells at the same hash positions, so neither is privileged.
func (m HeavyHitterMetric) Estimate(s SelfMendingCountMinSketch, key string) float64 {
	if m == HHSum {
		return s.EstimateStringSum(key)
	}
	return s.EstimateStringCount(key)
}

// MonotoneUnder reports whether a key's score under this ranking can only grow as
// a window ingests more samples — the admission argument a bounded min-heap
// relies on, since a key evicted while small must be re-admissible later at its
// true (larger) score.
//
// Insertion counts always grow. Value mass grows exactly when the inserted values
// are non-negative, which is also the condition for Count-Min's estimate to be a
// one-sided (upper) bound. A caller that ingests negative values must expect both
// guarantees to be void: a true heavy hitter may have been evicted and then be
// absent from the result entirely.
func (m HeavyHitterMetric) MonotoneUnder(nonNegativeValues bool) bool {
	return m == HHCount || nonNegativeValues
}

// KeyCount is a key and its estimated score under some HeavyHitterMetric,
// returned by the top-k / heavy-hitters queries.
type KeyCount struct {
	Key   string
	Count float64
}

// hhItem is one entry in a TopKHeap. idx is the item's position in the heap
// slice, kept up to date by the heap.Interface methods so heap.Fix can reheapify
// after an in-place score update.
type hhItem struct {
	key   string
	score float64
	idx   int
}

// hhHeap is the container/heap plumbing for TopKHeap. It is a separate type so
// that Push/Pop/Less/Swap need not be part of TopKHeap's public surface.
type hhHeap []*hhItem

func (h hhHeap) Len() int           { return len(h) }
func (h hhHeap) Less(i, j int) bool { return h[i].score < h[j].score }
func (h hhHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i]; h[i].idx = i; h[j].idx = j }
func (h *hhHeap) Push(x any)        { it := x.(*hhItem); it.idx = len(*h); *h = append(*h, it) }

func (h *hhHeap) Pop() any {
	old := *h
	n := len(old)
	it := old[n-1]
	old[n-1] = nil // avoid leaking the evicted item
	*h = old[:n-1]
	return it
}

// TopKHeap is a bounded min-heap of the highest-scoring keys seen so far, paired
// with a map for O(1) membership and update. It implements the classic
// Count-Min-Sketch + heap heavy-hitters scheme: the sketch supplies each key's
// estimated score, the heap retains only the top `cap` of them, and it uses
// O(cap) space regardless of how many distinct keys are inserted.
//
// The score is supplied by the caller rather than baked into the item, so one
// heap type serves HHCount, HHSum, and any other per-key score a caller can
// compute.
//
// Because a sketch's estimate for a key is non-decreasing within a window — for
// counts always, for sums when values are non-negative — an already tracked key
// only ever moves *down* a min-heap keyed by score, and a key evicted while small
// is re-admitted the next time it is offered above the current minimum. The
// estimate reflects all of that key's insertions (the sketch never forgot them),
// so re-admission recovers the true heavy hitter rather than restarting its score
// from zero. See HeavyHitterMetric.MonotoneUnder.
type TopKHeap struct {
	cap   int
	items hhHeap
	byKey map[string]*hhItem
}

// NewTopKHeap returns a heap retaining at most capacity keys. A non-positive
// capacity yields a heap that accepts nothing.
func NewTopKHeap(capacity int) *TopKHeap {
	if capacity < 0 {
		capacity = 0
	}
	return &TopKHeap{cap: capacity, byKey: make(map[string]*hhItem, capacity)}
}

// Cap returns the heap's capacity.
func (h *TopKHeap) Cap() int { return h.cap }

// Len returns how many keys the heap currently tracks.
func (h *TopKHeap) Len() int { return len(h.items) }

// Offer records that key now has the given score. A tracked key is updated in
// place; an untracked one is admitted when there is spare capacity, or when its
// score exceeds the current minimum (whose entry is then evicted).
func (h *TopKHeap) Offer(key string, score float64) {
	if h.cap <= 0 {
		return
	}
	if it, ok := h.byKey[key]; ok {
		it.score = score
		heap.Fix(&h.items, it.idx)
		return
	}
	if len(h.items) < h.cap {
		it := &hhItem{key: key, score: score}
		h.byKey[key] = it
		heap.Push(&h.items, it)
		return
	}
	if score > h.items[0].score {
		old := h.items[0]
		delete(h.byKey, old.key)
		it := &hhItem{key: key, score: score, idx: 0}
		h.byKey[key] = it
		h.items[0] = it
		heap.Fix(&h.items, 0)
	}
}

// Keys returns the tracked candidate keys (unordered). Callers that want a
// definitive ranking over a query range re-estimate these against the relevant
// (possibly merged) sketch, since a key's within-window score is only a lower
// bound on its score over a wider range.
func (h *TopKHeap) Keys() []string {
	out := make([]string, 0, len(h.items))
	for _, it := range h.items {
		out = append(out, it.key)
	}
	return out
}

// Snapshot returns all tracked (key, score) pairs, unordered.
func (h *TopKHeap) Snapshot() []KeyCount {
	out := make([]KeyCount, 0, len(h.items))
	for _, it := range h.items {
		out = append(out, KeyCount{Key: it.key, Count: it.score})
	}
	return out
}

// sortDescTopK sorts pairs by descending score (ties broken by key for
// determinism) and truncates to the first k (k < 0 means "all").
func sortDescTopK(pairs []KeyCount, k int) []KeyCount {
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Count != pairs[j].Count {
			return pairs[i].Count > pairs[j].Count
		}
		return pairs[i].Key < pairs[j].Key
	})
	if k >= 0 && k < len(pairs) {
		pairs = pairs[:k]
	}
	return pairs
}
