package sketchcache

import (
	"sort"
	"unsafe"
)

// LayerTopK names the shared per-metric layer (TopK) in MemoryUsage.
const LayerTopK = "topk"

// MemoryUsage is the memory one metric's sketches hold in one cache layer,
// for comparing sketch configurations by their own footprint rather than by
// the process RSS, which the TSDB dominates.
type MemoryUsage struct {
	Layer   string // LayerTopK
	Metric  string
	Windows int // retained windows, the open one included

	// SketchBytes is the Count-Min counters of every retained window's
	// sketch, 8 bytes each: what the sketch's width (adapted, or fixed)
	// costs. Page tail space is not counted.
	SketchBytes int64
	// BookkeepingBytes estimates what the candidate keys cost besides the
	// sketches: the key registry (each key's entry with its id, key string
	// and labels, plus its map slot, and the free-id list) and the windows'
	// key lists and key-id bitsets, or, for a metric that tracks heavy
	// hitters, the windows' heaps. It counts live registry
	// entries only: a Go map does not shrink, so after a burst of keys is
	// evicted the registry map's real footprint stays above this estimate.
	BookkeepingBytes int64
}

// Rough per-item overheads behind BookkeepingBytes.
const (
	keyEntryBytes = int64(unsafe.Sizeof(topkKey{})) + 24 // the entry, plus its registry map slot (string header + pointer)
	heapItemBytes = 64                                   // a heap item, its index slot and its map slot
)

// MemoryUsage reports, per metric, the memory the shared per-metric layer
// holds. It costs O(windows) per metric (O(heap capacity) per window for a
// heavy-hitters metric), never O(keys), and holds each metric's lock only
// while it reads that metric. Safe for concurrent use.
//
// The per-series layer (TopKOverTime) is not reported: self-mending does not
// expose its per-series sketches' sizes.
func (c *Cache) MemoryUsage() []MemoryUsage {
	if c.topk == nil {
		return nil
	}
	return c.topk.memoryUsage()
}

func (i *topkIndex) memoryUsage() []MemoryUsage {
	i.mu.RLock()
	metrics := make([]string, 0, len(i.buckets))
	buckets := make([]*topkBucket, 0, len(i.buckets))
	for m, b := range i.buckets {
		metrics = append(metrics, m)
		buckets = append(buckets, b)
	}
	i.mu.RUnlock()

	out := make([]MemoryUsage, len(buckets))
	for j, b := range buckets {
		out[j] = b.memoryUsage()
		out[j].Layer, out[j].Metric = LayerTopK, metrics[j]
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Metric < out[b].Metric })
	return out
}

func (b *topkBucket) memoryUsage() MemoryUsage {
	b.mu.Lock()
	defer b.mu.Unlock()
	u := MemoryUsage{BookkeepingBytes: b.keyBytes + 4*int64(cap(b.freeIDs))}
	add := func(w *topkWindow) {
		u.Windows++
		u.SketchBytes += 8 * int64(w.cms.CellCount())
		u.BookkeepingBytes += 8*int64(cap(w.keys)) + 8*int64(cap(w.hasID))
		if w.hh != nil {
			for _, key := range w.hh.Keys() {
				u.BookkeepingBytes += heapItemBytes + int64(len(key))
			}
		}
		for _, key := range w.aboveKeys {
			u.BookkeepingBytes += heapItemBytes + int64(len(key))
		}
	}
	for _, w := range b.closed {
		add(w)
	}
	if b.cur != nil {
		add(b.cur)
	}
	return u
}
