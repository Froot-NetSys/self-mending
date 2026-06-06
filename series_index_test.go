package self_mending

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// indexConfig is the tumbling-window configuration shared by the index tests.
// A single large window per series keeps the coverage/estimate assertions
// independent of window adaptation.
func indexConfig() TumblingConfig {
	return TumblingConfig{
		WindowSize: 100000,
		Origin:     0,
		Row:        4,
		Seed1:      testSeeds(4),
		SplitSeed:  0x1234,
		InitCol:    64,
		Retain:     4,
	}
}

func newIndex(t *testing.T, cfg TumblingConfig) *SelfMendingSketches {
	t.Helper()
	ps, err := NewSelfMendingSketches(cfg)
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	return ps
}

// Mirrors promsketch's TestNewSketchCacheInstance: registering series instances
// for label sets should succeed and de-duplicate by label set.
func TestNewSeriesInstance(t *testing.T) {
	ps := newIndex(t, indexConfig())

	lset := labels.FromStrings("fake_metric", "machine0")
	id, err := ps.NewSeriesInstance(lset)
	if err != nil {
		t.Fatalf("NewSeriesInstance: %v", err)
	}
	if id == 0 {
		t.Fatalf("expected non-zero series id")
	}
	if got := ps.NumSeries(); got != 1 {
		t.Fatalf("NumSeries = %d, want 1", got)
	}

	// Re-registering the same label set must return the same id, not a new series.
	id2, err := ps.NewSeriesInstance(lset)
	if err != nil {
		t.Fatalf("NewSeriesInstance (repeat): %v", err)
	}
	if id2 != id {
		t.Fatalf("re-register id = %d, want %d", id2, id)
	}
	if got := ps.NumSeries(); got != 1 {
		t.Fatalf("NumSeries after repeat = %d, want 1", got)
	}

	// A different label set is a distinct series.
	if _, err := ps.NewSeriesInstance(labels.FromStrings("fake_metric", "machine1")); err != nil {
		t.Fatalf("NewSeriesInstance (other): %v", err)
	}
	if got := ps.NumSeries(); got != 2 {
		t.Fatalf("NumSeries = %d, want 2", got)
	}
}

// Mirrors promsketch's TestLookUpWithSumQuery: a lookup is false before the
// series exists / before it covers the range, and true once it has been
// populated over the queried interval.
func TestLookUp(t *testing.T) {
	ps := newIndex(t, indexConfig())
	lset := labels.FromStrings("fake_metric", "machine0")

	if ps.LookUp(lset, 0, 10) {
		t.Fatalf("LookUp before registration should be false")
	}

	if _, err := ps.NewSeriesInstance(lset); err != nil {
		t.Fatalf("NewSeriesInstance: %v", err)
	}

	// Registered but no samples yet => no windows => not covered.
	if ps.LookUp(lset, 0, 10) {
		t.Fatalf("LookUp before any insert should be false")
	}

	for ts := 0; ts < 20; ts++ {
		if err := ps.SketchInsert(lset, int64(ts), 0.5+float64(ts)); err != nil {
			t.Fatalf("SketchInsert: %v", err)
		}
	}

	if !ps.LookUp(lset, 0, 10) {
		t.Fatalf("LookUp after insert should be true")
	}
	// Outside the (single) window's range it is not covered.
	if ps.LookUp(lset, 0, 200000) {
		t.Fatalf("LookUp beyond window end should be false")
	}
}

// SketchInsert only writes to already-registered series; unknown series are
// dropped silently (mirrors promsketch's SketchInsert using getByHash).
func TestSketchInsertRequiresRegistration(t *testing.T) {
	ps := newIndex(t, indexConfig())
	lset := labels.FromStrings("fake_metric", "ghost")

	if err := ps.SketchInsert(lset, 0, 1.0); err != nil {
		t.Fatalf("SketchInsert on unknown series should be a no-op, got %v", err)
	}
	if got := ps.NumSeries(); got != 0 {
		t.Fatalf("NumSeries = %d, want 0 (no auto-create on SketchInsert)", got)
	}

	// SketchInsertOrCreate, by contrast, registers on first sight.
	if err := ps.SketchInsertOrCreate(lset, 0, 1.0); err != nil {
		t.Fatalf("SketchInsertOrCreate: %v", err)
	}
	if got := ps.NumSeries(); got != 1 {
		t.Fatalf("NumSeries = %d, want 1", got)
	}
}

// Inserting the same value repeatedly into a series and reading it back through
// the index should return an estimate >= the true count (CMS never undercounts).
func TestEstimateCountAt(t *testing.T) {
	ps := newIndex(t, indexConfig())
	lset := labels.FromStrings("fake_metric", "machine0")
	if _, err := ps.NewSeriesInstance(lset); err != nil {
		t.Fatalf("NewSeriesInstance: %v", err)
	}

	const key = "42"
	const want = 30
	for i := 0; i < want; i++ {
		if err := ps.SketchInsert(lset, int64(i), 42); err != nil {
			t.Fatalf("SketchInsert: %v", err)
		}
	}

	got, ok := ps.EstimateCountAt(lset, key, 5)
	if !ok {
		t.Fatalf("EstimateCountAt: series/window not found")
	}
	if got < want {
		t.Fatalf("EstimateCountAt = %v, want >= %d (CMS must not undercount)", got, want)
	}

	if _, ok := ps.EstimateCountAt(labels.FromStrings("fake_metric", "absent"), key, 5); ok {
		t.Fatalf("EstimateCountAt on unknown series should be (_, false)")
	}
}

// The by-hash and by-id lookups must resolve to the same series record, and
// distinct label sets must remain independently retrievable even when they land
// in the same stripe (which a small stripe count forces).
func TestByHashAndByIDLookup(t *testing.T) {
	ps, err := NewSelfMendingSketchesWithStripes(indexConfig(), 2)
	if err != nil {
		t.Fatalf("NewSelfMendingSketchesWithStripes: %v", err)
	}

	const n = 50
	ids := make(map[string]TSId, n)
	for i := 0; i < n; i++ {
		lset := labels.FromStrings("fake_metric", "machine"+strconv.Itoa(i))
		id, err := ps.NewSeriesInstance(lset)
		if err != nil {
			t.Fatalf("NewSeriesInstance: %v", err)
		}
		ids[lset.String()] = id
	}
	if got := ps.NumSeries(); got != n {
		t.Fatalf("NumSeries = %d, want %d", got, n)
	}

	for i := 0; i < n; i++ {
		lset := labels.FromStrings("fake_metric", "machine"+strconv.Itoa(i))
		byHash := ps.series.getByHash(lset.Hash(), lset)
		if byHash == nil {
			t.Fatalf("getByHash returned nil for %s", lset)
		}
		wantID := ids[lset.String()]
		if byHash.id != wantID {
			t.Fatalf("getByHash id = %d, want %d", byHash.id, wantID)
		}
		byID := ps.series.getByID(wantID)
		if byID != byHash {
			t.Fatalf("getByID and getByHash resolved to different records for %s", lset)
		}
		if !labels.Equal(byID.lset, lset) {
			t.Fatalf("getByID label set mismatch: got %s, want %s", byID.lset, lset)
		}
	}
}

// Hash collisions are resolved via the conflicts chain: two label sets with the
// same forced hash must both be retrievable by their full label set.
func TestHashMapConflicts(t *testing.T) {
	var m sketchSeriesHashMap
	m.unique = map[uint64]*memSeries{}

	a := &memSeries{id: 1, lset: labels.FromStrings("k", "a")}
	b := &memSeries{id: 2, lset: labels.FromStrings("k", "b")}
	c := &memSeries{id: 3, lset: labels.FromStrings("k", "c")}

	const h = 0xC0FFEE
	m.set(h, a)
	m.set(h, b)
	m.set(h, c)

	if got := m.get(h, a.lset); got != a {
		t.Fatalf("get(a) = %v, want a", got)
	}
	if got := m.get(h, b.lset); got != b {
		t.Fatalf("get(b) = %v, want b", got)
	}
	if got := m.get(h, c.lset); got != c {
		t.Fatalf("get(c) = %v, want c", got)
	}
	if got := m.get(h, labels.FromStrings("k", "z")); got != nil {
		t.Fatalf("get(z) = %v, want nil", got)
	}

	// Deleting the unique slot promotes a conflict; the rest stay reachable.
	m.del(h, a.id)
	if got := m.get(h, a.lset); got != nil {
		t.Fatalf("get(a) after del = %v, want nil", got)
	}
	if got := m.get(h, b.lset); got != b {
		t.Fatalf("get(b) after del(a) = %v, want b", got)
	}
	if got := m.get(h, c.lset); got != c {
		t.Fatalf("get(c) after del(a) = %v, want c", got)
	}
}

// Concurrent ingest of distinct series exercises the striped locks; the index
// must end up with exactly one series per label set and lose no inserts.
func TestConcurrentIngest(t *testing.T) {
	ps := newIndex(t, indexConfig())

	const numSeries = 64
	const samplesPer = 200

	lsets := make([]labels.Labels, numSeries)
	for j := 0; j < numSeries; j++ {
		lsets[j] = labels.FromStrings("fake_metric", "machine"+strconv.Itoa(j))
		if _, err := ps.NewSeriesInstance(lsets[j]); err != nil {
			t.Fatalf("NewSeriesInstance: %v", err)
		}
	}

	var failed atomic.Bool
	var wg sync.WaitGroup
	for j := 0; j < numSeries; j++ {
		wg.Add(1)
		go func(lset labels.Labels) {
			defer wg.Done()
			for i := 0; i < samplesPer; i++ {
				if err := ps.SketchInsert(lset, int64(i), float64(i%10)); err != nil {
					failed.Store(true)
					return
				}
			}
		}(lsets[j])
	}
	wg.Wait()

	if failed.Load() {
		t.Fatalf("a concurrent SketchInsert failed")
	}
	if got := ps.NumSeries(); got != numSeries {
		t.Fatalf("NumSeries = %d, want %d", got, numSeries)
	}
	for j := 0; j < numSeries; j++ {
		if !ps.LookUp(lsets[j], 0, int64(samplesPer-1)) {
			t.Fatalf("series %d not covered after ingest", j)
		}
	}

	if err := ps.Free(); err != nil {
		t.Fatalf("Free: %v", err)
	}
}
