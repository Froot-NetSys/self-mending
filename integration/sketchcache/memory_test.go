package sketchcache

import (
	"math/rand/v2"
	"strconv"
	"sync"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func memoryOf(t *testing.T, c *Cache, metric string) MemoryUsage {
	t.Helper()
	for _, u := range c.MemoryUsage() {
		if u.Metric == metric {
			if u.Layer != LayerTopK {
				t.Fatalf("layer = %q, want %q", u.Layer, LayerTopK)
			}
			return u
		}
	}
	t.Fatalf("no MemoryUsage for %q", metric)
	return MemoryUsage{}
}

// ingestWindow inserts one sample for each of keys src keys into window w
// ((w*1000, (w+1)*1000]). It reports a failure with t.Error, not t.Fatal,
// so concurrent writers may call it.
func ingestWindow(t *testing.T, c *Cache, w int64, keys int) {
	t.Helper()
	batch := make([]Sample, 0, keys)
	for k := range keys {
		batch = append(batch, Sample{
			Labels: labels.FromStrings("__name__", "bytes", "src", "s"+strconv.Itoa(k)),
			T:      w*1000 + 1 + int64(k%999), V: float64(k%7 + 1),
		})
	}
	if _, err := c.InsertBatch(batch); err != nil {
		t.Error(err)
	}
}

// TestMemoryUsageSelfMendingGrows: an adaptive sketch over many keys widens
// window over window, and SketchBytes follows the width actually allocated.
func TestMemoryUsageSelfMendingGrows(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, InitCol: 64, TargetError: 1,
		TopKInitCol: 64, TopKGroupBy: map[string][]string{"bytes": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	ingestWindow(t, c, 0, 2000)
	first := memoryOf(t, c, "bytes")
	// The width is clamped up to the 128-counter minimum.
	if first.Windows != 1 || first.SketchBytes != 8*5*128 {
		t.Fatalf("one window of 5x128 counters: got %+v, want %d sketch bytes", first, 8*5*128)
	}
	prev := first.SketchBytes
	for w := int64(1); w < 4; w++ {
		ingestWindow(t, c, w, 2000)
		u := memoryOf(t, c, "bytes")
		if added := u.SketchBytes - prev; added <= first.SketchBytes {
			t.Errorf("window %d added %d sketch bytes, want more than the first window's %d: the controller widens an overloaded sketch", w, added, first.SketchBytes)
		}
		prev = u.SketchBytes
	}
}

// TestMemoryUsageFixedWidthConstant: with min = max = init width every
// window costs the same, and BookkeepingBytes follows the keys, not the
// windows: recurring keys add a pointer per window, and an evicted window's
// keys leave.
func TestMemoryUsageFixedWidthConstant(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 2, InitCol: 64,
		TopKInitCol: 256, TopKMinCol: 256, TopKMaxCol: 256,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	const perWindow = 8 * 5 * 256
	var book []int64
	for w := int64(0); w < 5; w++ {
		ingestWindow(t, c, w, 1000)
		u := memoryOf(t, c, "bytes")
		wantWindows := min(int(w)+1, 3) // Retain 2 closed + the open one
		if u.Windows != wantWindows || u.SketchBytes != int64(wantWindows)*perWindow {
			t.Errorf("window %d: %+v, want %d windows of %d sketch bytes", w, u, wantWindows, perWindow)
		}
		book = append(book, u.BookkeepingBytes)
	}
	if book[1]-book[0] > 8*1000*2 || book[1] <= book[0] {
		t.Errorf("a window of the same 1000 keys added %d bookkeeping bytes, want only its key list", book[1]-book[0])
	}
	if book[4] != book[3] {
		t.Errorf("bookkeeping changed from %d to %d with the same keys and window count", book[3], book[4])
	}
	ingestWindow(t, c, 5, 10) // 10 keys; the oldest full window is evicted
	ingestWindow(t, c, 6, 10)
	ingestWindow(t, c, 7, 10)
	if u := memoryOf(t, c, "bytes"); u.BookkeepingBytes >= book[0] {
		t.Errorf("after the 1000-key windows were evicted: %d bookkeeping bytes, want below one 1000-key window's %d", u.BookkeepingBytes, book[0])
	}
}

// TestMemoryUsageConcurrent reads MemoryUsage while writers insert and
// windows roll over. Run with -race.
func TestMemoryUsageConcurrent(t *testing.T) {
	c, err := New(Config{WindowMS: 100, Retain: 2, InitCol: 64,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			for w := int64(0); w < 40; w++ {
				ingestWindow(t, c, w/10, 200)
			}
		})
	}
	wg.Go(func() {
		for range 200 {
			for _, u := range c.MemoryUsage() {
				if u.SketchBytes <= 0 || u.BookkeepingBytes < 0 {
					t.Errorf("implausible %+v", u)
				}
			}
		}
	})
	wg.Wait()
}

func TestMemoryUsageHeap(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 2, InitCol: 64,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}, TopKHeavyHitters: 8})
	if err != nil {
		t.Fatal(err)
	}
	ingestWindow(t, c, 0, 1000)
	u := memoryOf(t, c, "bytes")
	if u.BookkeepingBytes <= 0 || u.BookkeepingBytes > 8*(heapItemBytes+8) {
		t.Errorf("heap of 8: %d bookkeeping bytes, want at most %d", u.BookkeepingBytes, 8*(heapItemBytes+8))
	}
	if (&Cache{}).MemoryUsage() != nil {
		t.Errorf("a cache without the topk layer reports usage")
	}
}

// TestMemoryUsageKeyBytesNoDrift: the registry's running byte count equals a
// recount of the registry after keys come and go across many windows, with
// late samples and skipped windows, for each kind of key.
func TestMemoryUsageKeyBytesNoDrift(t *testing.T) {
	for _, groupBy := range []map[string][]string{
		nil,                       // full series identity
		{"bytes": {"src"}},        // one label: the key is cloned from the series
		{"bytes": {"dst", "src"}}, // several labels: an encoded key
	} {
		c, err := New(Config{WindowMS: 1000, Retain: 3, InitCol: 64, TopKGroupBy: groupBy})
		if err != nil {
			t.Fatal(err)
		}
		rng := rand.New(rand.NewPCG(1, 2))
		var ts int64
		for range 20000 {
			ts += rng.Int64N(400) - 50 // mostly forward, sometimes late, sometimes a gap
			if rng.IntN(500) == 0 {
				ts += 5000
			}
			k := rng.IntN(300)
			lset := labels.FromStrings("__name__", "bytes", "src", "s"+strconv.Itoa(k), "dst", "d"+strconv.Itoa(k%17))
			if err := c.InsertOrCreate(lset, ts, 1); err != nil {
				t.Fatal(err)
			}
		}
		b := c.topk.buckets["bytes"]
		b.mu.Lock()
		var want int64
		for _, k := range b.keys {
			want += k.bytes()
		}
		got := b.keyBytes
		b.mu.Unlock()
		if got != want {
			t.Errorf("group_by %v: running key bytes %d, recount %d", groupBy, got, want)
		}
	}
}

// TestMemoryUsageFixedCMS: a `sketch: cms` layer's windows are counted by
// their actual cells (CellCount): every window costs rows x init_col
// counters, even under a load that widens a self-mending sketch.
func TestMemoryUsageFixedCMS(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, InitCol: 64,
		TopKSketch: SketchCMS, TopKInitCol: 300,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	const perWindow = 8 * 5 * 300
	for w := int64(0); w < 4; w++ {
		ingestWindow(t, c, w, 2000)
		u := memoryOf(t, c, "bytes")
		if u.Windows != int(w)+1 || u.SketchBytes != int64(u.Windows)*perWindow {
			t.Errorf("window %d: %+v, want %d windows of %d sketch bytes", w, u, w+1, perWindow)
		}
		if u.BookkeepingBytes <= 0 {
			t.Errorf("window %d: %d bookkeeping bytes, want the key registry counted", w, u.BookkeepingBytes)
		}
	}
}

// TestMemoryUsageCountsKeyIDs: bookkeeping counts the point query's key-id
// structures besides the registry and key lists: every window's hasID
// bitset (one bit per bucket key id, in 8-byte words) and the bucket's
// free-id list, which grows when an evicted window's keys leave.
func TestMemoryUsageCountsKeyIDs(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 2, InitCol: 64,
		TopKGroupBy: map[string][]string{"bytes": {"src"}}})
	if err != nil {
		t.Fatal(err)
	}
	recount := func() (total, hasID, freeIDs int64) {
		b := c.topk.buckets["bytes"]
		b.mu.Lock()
		defer b.mu.Unlock()
		total = b.keyBytes
		freeIDs = 4 * int64(cap(b.freeIDs))
		for _, w := range append(append([]*topkWindow(nil), b.closed...), b.cur) {
			if w != nil {
				total += 8 * int64(cap(w.keys))
				hasID += 8 * int64(cap(w.hasID))
			}
		}
		return total + hasID + freeIDs, hasID, freeIDs
	}
	ingestWindow(t, c, 0, 1000)
	want, hasID, _ := recount()
	if hasID < 8*(1000/64) {
		t.Fatalf("1000 keys: %d hasID bytes, want at least %d", hasID, 8*(1000/64))
	}
	if u := memoryOf(t, c, "bytes"); u.BookkeepingBytes != want {
		t.Errorf("one window: %d bookkeeping bytes, recount %d", u.BookkeepingBytes, want)
	}
	// New keys each window; Retain 2 evicts window 0, freeing its 1000 ids.
	for w := int64(1); w < 4; w++ {
		ingestWindow(t, c, w, 10)
	}
	want, _, freeIDs := recount()
	if freeIDs < 4*990 {
		t.Fatalf("after eviction: %d free-id bytes, want at least %d", freeIDs, 4*990)
	}
	if u := memoryOf(t, c, "bytes"); u.BookkeepingBytes != want {
		t.Errorf("after eviction: %d bookkeeping bytes, recount %d", u.BookkeepingBytes, want)
	}
}
