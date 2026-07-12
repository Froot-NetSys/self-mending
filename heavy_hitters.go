package self_mending

import (
	"container/heap"
	"sort"
)

// KeyCount is a key and its estimated score, returned by the top-k /
// heavy-hitters queries. The score's unit is whatever the sketch that produced it
// accumulates: insertion counts for a frequency sketch, value mass for a sum one.
type KeyCount struct {
	Key   string
	Count float64
}

// hhItem is one entry in a TopKHeap. idx is the item's position in the heap
// slice, kept up to date by the heap.Interface methods so heap.Fix can reheapify
// after an in-place count update.
type hhItem struct {
	key   string
	count float64
	idx   int
}

// TopKHeap is a bounded min-heap of the highest-count keys seen so far, paired
// with a map for O(1) membership and update. It implements the classic
// Count-Min-Sketch + heap heavy-hitters scheme: the sketch supplies each key's
// estimated count, and the heap retains only the top `cap` of them, using O(cap)
// space regardless of how many distinct keys are inserted.
//
// Because CMS estimates for a key are non-decreasing within a window, an already
// tracked key only ever moves *down* a min-heap keyed by count, and a key that
// was evicted while small is re-admitted the next time it is offered with an
// estimate above the current minimum — the estimate reflects all of the key's
// insertions (the sketch never forgets them), so re-admission recovers the true
// heavy hitter rather than restarting its count from zero.
type TopKHeap struct {
	cap   int
	items []*hhItem
	byKey map[string]*hhItem
}

func NewTopKHeap(capacity int) *TopKHeap {
	return &TopKHeap{cap: capacity, byKey: make(map[string]*hhItem, capacity)}
}

// heap.Interface: a min-heap ordered by count, so items[0] is the smallest.
func (h *TopKHeap) Len() int           { return len(h.items) }
func (h *TopKHeap) Less(i, j int) bool { return h.items[i].count < h.items[j].count }
func (h *TopKHeap) Swap(i, j int) {
	h.items[i], h.items[j] = h.items[j], h.items[i]
	h.items[i].idx = i
	h.items[j].idx = j
}

func (h *TopKHeap) Push(x any) {
	it := x.(*hhItem)
	it.idx = len(h.items)
	h.items = append(h.items, it)
}

func (h *TopKHeap) Pop() any {
	n := len(h.items)
	it := h.items[n-1]
	h.items[n-1] = nil // avoid leaking the evicted item
	h.items = h.items[:n-1]
	return it
}

// Offer records that key now has the given estimated score. If key is already
// tracked its count is updated in place; otherwise it is admitted when there is
// spare capacity, or when its count exceeds the current minimum (whose entry is
// then evicted). It is a no-op for a zero-capacity heap.
func (h *TopKHeap) Offer(key string, score float64) {
	if h.cap <= 0 {
		return
	}
	if it, ok := h.byKey[key]; ok {
		it.count = score
		heap.Fix(h, it.idx)
		return
	}
	if len(h.items) < h.cap {
		it := &hhItem{key: key, count: score}
		h.byKey[key] = it
		heap.Push(h, it)
		return
	}
	if score > h.items[0].count {
		old := h.items[0]
		delete(h.byKey, old.key)
		it := &hhItem{key: key, count: score, idx: 0}
		h.byKey[key] = it
		h.items[0] = it
		heap.Fix(h, 0)
	}
}

// Keys returns the tracked candidate keys (unordered). Callers that want a
// definitive ranking over a query range re-estimate these against the relevant
// (possibly merged) sketch, since a key's within-window estimate is only a lower
// bound on its count over a wider range.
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
		out = append(out, KeyCount{Key: it.key, Count: it.count})
	}
	return out
}

// sortDescTopK sorts pairs by descending count (ties broken by key for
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
