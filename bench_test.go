package self_mending

import (
	"fmt"
	"runtime"
	"testing"
)

// Benchmarks and memory measurements for CountMinSketch and
// SelfMendingCountMinSketch.
//
//   - Insertion / estimation throughput and CPU cost come from the Benchmark*
//     functions: ns/op is the per-operation CPU cost, and a custom
//     "inserts/sec" / "estimates/sec" metric reports throughput directly.
//   - Allocation behaviour (B/op, allocs/op) is reported via b.ReportAllocs().
//   - Steady-state heap footprint of a constructed sketch is measured by the
//     Test*MemoryFootprint functions.
//
// Examples:
//
//	go test -bench=. -benchmem -run='^$'             # throughput + allocations
//	go test -run='MemoryFootprint' -v                # heap footprint
//	go test -bench=. -run='^$' -cpuprofile=cpu.out   # CPU profile (pprof)
//	go test -bench=. -run='^$' -memprofile=mem.out   # allocation profile

const (
	benchRow      = CM_ROW_NO
	benchCol      = CM_COL_NO
	benchKeyCount = 100_000
	benchSplit    = 0xABCDEF
)

// benchSink keeps estimate results from being optimised away by the compiler.
var benchSink float64

func benchKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("key-%08d", i)
	}
	return keys
}

// --- CountMinSketch ---

func BenchmarkCMSInsert(b *testing.B) {
	seeds := testSeeds(benchRow)
	s, err := NewCountMinSketch(benchRow, benchCol, seeds, benchCol)
	if err != nil {
		b.Fatal(err)
	}
	defer s.FreeCountSketch()
	keys := benchKeys(benchKeyCount)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.CMProcessing(keys[i%len(keys)], 1)
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "inserts/sec")
}

func BenchmarkCMSEstimate(b *testing.B) {
	seeds := testSeeds(benchRow)
	s, err := NewCountMinSketch(benchRow, benchCol, seeds, benchCol)
	if err != nil {
		b.Fatal(err)
	}
	defer s.FreeCountSketch()
	keys := benchKeys(benchKeyCount)
	for _, k := range keys {
		s.CMProcessing(k, 1)
	}

	b.ReportAllocs()
	b.ResetTimer()
	var sink float64
	for i := 0; i < b.N; i++ {
		sink += s.EstimateStringCount(keys[i%len(keys)])
	}
	benchSink = sink
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "estimates/sec")
}

func BenchmarkCMSNew(b *testing.B) {
	seeds := testSeeds(benchRow)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := NewCountMinSketch(benchRow, benchCol, seeds, benchCol)
		if err != nil {
			b.Fatal(err)
		}
		s.FreeCountSketch()
	}
}

// --- SelfMendingCountMinSketch ---

func BenchmarkSelfMendingInsert(b *testing.B) {
	seeds := testSeeds(benchRow)
	s, err := NewSelfMeasuringCountMinSketch(benchRow, benchCol, seeds, benchSplit, CM_MIN_COL_NO*2)
	if err != nil {
		b.Fatal(err)
	}
	defer s.FreeCountSketch()
	keys := benchKeys(benchKeyCount)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.SelfMendingCMProcessing(keys[i%len(keys)], 1)
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "inserts/sec")
}

func BenchmarkSelfMendingEstimate(b *testing.B) {
	seeds := testSeeds(benchRow)
	s, err := NewSelfMeasuringCountMinSketch(benchRow, benchCol, seeds, benchSplit, CM_MIN_COL_NO*2)
	if err != nil {
		b.Fatal(err)
	}
	defer s.FreeCountSketch()
	keys := benchKeys(benchKeyCount)
	for _, k := range keys {
		s.SelfMendingCMProcessing(k, 1)
	}

	b.ReportAllocs()
	b.ResetTimer()
	var sink float64
	for i := 0; i < b.N; i++ {
		sink += s.EstimateStringCount(keys[i%len(keys)])
	}
	benchSink = sink
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "estimates/sec")
}

func BenchmarkSelfMendingNew(b *testing.B) {
	seeds := testSeeds(benchRow)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := NewSelfMeasuringCountMinSketch(benchRow, benchCol, seeds, benchSplit, CM_MIN_COL_NO*2)
		if err != nil {
			b.Fatal(err)
		}
		s.FreeCountSketch()
	}
}

// --- Memory footprint ---

// perSketchHeap constructs n sketches that are kept alive, then reports the
// average live heap growth per sketch. Two GC cycles before the baseline drain
// any arrays the sync.Pool-backed memory pools were holding from earlier tests,
// so the measurement does not depend on test ordering.
func perSketchHeap(t *testing.T, n int, construct func() func()) int64 {
	t.Helper()

	var m1, m2 runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m1)

	frees := make([]func(), n)
	for i := 0; i < n; i++ {
		frees[i] = construct()
	}

	runtime.GC()
	runtime.ReadMemStats(&m2)

	per := (int64(m2.HeapAlloc) - int64(m1.HeapAlloc)) / int64(n)

	for _, free := range frees {
		free()
	}
	runtime.KeepAlive(frees)
	return per
}

func TestCMSMemoryFootprint(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	per := perSketchHeap(t, 100, func() func() {
		s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
		if err != nil {
			t.Fatal(err)
		}
		return func() { s.FreeCountSketch() }
	})

	// count + sum + sum2 are each a row x col matrix of float64.
	theoretical := int64(3 * CM_ROW_NO * CM_COL_NO * 8)
	t.Logf("CMS per-sketch heap ~%d bytes (%.1f KiB); theoretical matrices=%d bytes; row=%d col=%d",
		per, float64(per)/1024, theoretical, CM_ROW_NO, CM_COL_NO)

	if per < theoretical/2 {
		t.Errorf("per-sketch heap %d below half of theoretical %d (allocation regression?)", per, theoretical)
	}
}

func TestSelfMendingMemoryFootprint(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	per := perSketchHeap(t, 100, func() func() {
		s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, benchSplit, CM_MIN_COL_NO*2)
		if err != nil {
			t.Fatal(err)
		}
		return func() { s.FreeCountSketch() }
	})

	// Two sub-sketches of col/2 columns each => the same total width (and so
	// roughly the same matrix memory) as one CM_COL_NO-wide CMS.
	theoretical := int64(3 * CM_ROW_NO * CM_COL_NO * 8)
	t.Logf("self-mending per-sketch heap ~%d bytes (%.1f KiB); theoretical matrices=%d bytes; row=%d col=%d (2 x %d)",
		per, float64(per)/1024, theoretical, CM_ROW_NO, CM_COL_NO, CM_COL_NO/2)

	if per < theoretical/2 {
		t.Errorf("per-sketch heap %d below half of theoretical %d (allocation regression?)", per, theoretical)
	}
}
