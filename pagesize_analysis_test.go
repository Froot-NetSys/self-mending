package self_mending

import (
	"runtime"
	"sort"
	"testing"
)

// This file measures how the page-size knob (pageSizeFloats) trades internal
// fragmentation against page-table overhead, over a realistic population of
// sub-sketch widths produced by actual window adaptation.
//
// Run with:  go test -run 'PageSize' -v .

// subSize is one allocated CountMinSketch (a sub-sketch of a window).
type subSize struct{ row, col int }

const sliceHeaderBytes = 24 // a []float64 header (ptr,len,cap) in the [][]float64 page table

// modelAlloc returns, for a (row,col) sub-sketch at the given page size, the
// bytes of page payload, page-table headers, and the useful (minimum) cell bytes.
// This mirrors NewCountMinSketch exactly: total = 3*row*col + 2*row cells,
// npages = ceil(total/pageSize).
func modelAlloc(row, col, pageSize int) (pageBytes, tableBytes, usefulBytes int) {
	total := 3*row*col + 2*row
	npages := (total + pageSize - 1) / pageSize
	return npages * pageSize * 8, npages * sliceHeaderBytes, total * 8
}

// buildAdaptedPopulation ingests a spread of per-series cardinalities so the
// width controller drives windows to a range of widths, then returns the
// (row,col) of every live sub-sketch (current + retained windows, both
// sub-sketches each).
func buildAdaptedPopulation(t *testing.T) []subSize {
	t.Helper()
	cfg := TumblingConfig{
		WindowSize:         1000,
		Origin:             0,
		Row:                CM_ROW_NO,
		Seed1:              testSeeds(CM_ROW_NO),
		SplitSeed:          0x1234,
		InitCol:            64,
		MaxCol:             2 * CM_COL_NO,
		Retain:             4,
		global_min_cms_col: 16,
	}
	m, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatal(err)
	}

	const numSeries = 200
	const numWindows = 8 // > Retain so we exercise full retention + adaptation
	const samplesPerWindow = 600

	ids := make([]string, numSeries)
	cards := make([]int, numSeries)
	for s := 0; s < numSeries; s++ {
		ids[s] = "series-" + itoa(s)
		// Cardinalities from 4 to ~4096, so some windows stay narrow and others
		// are driven wide by collisions.
		cards[s] = 4 << uint(s%11)
	}

	for w := 0; w < numWindows; w++ {
		for s := 0; s < numSeries; s++ {
			c := cards[s]
			for i := 0; i < samplesPerWindow; i++ {
				ts := int64(w)*cfg.WindowSize + int64(i%900)
				if err := m.Insert(ids[s], ts, float64(i%c)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	var pop []subSize
	for _, ws := range m.series {
		if ws.cur != nil {
			pop = append(pop, subSizeFor(ws.cur)...)
		}
		for _, win := range ws.closed {
			pop = append(pop, subSizeFor(win)...)
		}
	}

	_ = m.Free()
	return pop
}

func subSizeFor(win *TumblingWindow) []subSize {
	n := win.cms.NumSubSketches()
	out := make([]subSize, n)
	for k := 0; k < n; k++ {
		out[k] = subSize{row: win.cms.Row(), col: win.cms.SubSketchCol()}
	}
	return out
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	return string(b[p:])
}

func kib(b int) float64 { return float64(b) / 1024 }
func pct(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return 100 * float64(part) / float64(whole)
}

// TestPageSizeFragmentationSweep prints, for a realistic adapted population, how
// internal fragmentation and total memory move as the page size changes.
func TestPageSizeFragmentationSweep(t *testing.T) {
	pop := buildAdaptedPopulation(t)
	if len(pop) == 0 {
		t.Fatal("empty population")
	}

	cols := make([]int, len(pop))
	for i, s := range pop {
		cols[i] = s.col
	}
	sort.Ints(cols)
	t.Logf("population: %d sub-sketches, col min=%d median=%d max=%d (row=%d)",
		len(pop), cols[0], cols[len(cols)/2], cols[len(cols)-1], CM_ROW_NO)
	t.Logf("current pageSizeFloats = %d", pageSizeFloats)
	t.Logf("%-7s %-6s | %10s %9s %10s | %10s %12s %10s",
		"pgFloat", "bytes", "data(KiB)", "tbl(KiB)", "total(KiB)", "useful(KiB)", "intFrag", "overhead")

	for _, pgs := range []int{16, 32, 64, 128, 256, 512, 1024, 2048} {
		var pageB, tableB, useful int
		for _, s := range pop {
			pb, tb, uc := modelAlloc(s.row, s.col, pgs)
			pageB += pb
			tableB += tb
			useful += uc
		}
		total := pageB + tableB
		intFrag := pageB - useful
		overhead := total - useful
		t.Logf("%-7d %-6d | %10.1f %9.1f %10.1f | %10.1f %6.1fK %4.1f%% %7.1f%%",
			pgs, pgs*8, kib(pageB), kib(tableB), kib(total),
			kib(useful), kib(intFrag), pct(intFrag, useful), pct(overhead, useful))
	}
}

// TestPageSizeRealHeap validates the model against real live heap for the
// page size compiled in, by keeping an adapted population alive and reading
// HeapAlloc. The measured figure should land near the model's total for the
// current pageSizeFloats.
func TestPageSizeRealHeap(t *testing.T) {
	if raceEnabled {
		t.Skip("heap accounting is perturbed under -race")
	}
	pop := buildAdaptedPopulation(t)

	// Model total (page payload + table) for the compiled-in page size.
	var pageB, tableB, useful int
	for _, s := range pop {
		pb, tb, uc := modelAlloc(s.row, s.col, pageSizeFloats)
		pageB += pb
		tableB += tb
		useful += uc
	}

	seeds := testSeeds(CM_ROW_NO)
	var m1, m2 runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m1)

	live := make([]CountMinSketch, len(pop))
	for i, s := range pop {
		cms, err := NewCountMinSketch(s.row, s.col, seeds, s.col)
		if err != nil {
			t.Fatal(err)
		}
		live[i] = cms
	}
	runtime.GC()
	runtime.ReadMemStats(&m2)
	measured := int64(m2.HeapAlloc) - int64(m1.HeapAlloc)

	t.Logf("pageSizeFloats=%d  population=%d sub-sketches", pageSizeFloats, len(pop))
	t.Logf("useful=%.1f KiB  model total=%.1f KiB  measured live heap=%.1f KiB",
		kib(useful), kib(pageB+tableB), kib(int(measured)))
	t.Logf("model internal frag=%.1f%%  model total overhead=%.1f%%",
		pct(pageB-useful, useful), pct(pageB+tableB-useful, useful))

	for i := range live {
		live[i].FreeCountSketch()
	}
	runtime.KeepAlive(live)

	// The analytical model should track real live heap closely; allow headroom
	// for Go allocator size-class rounding and per-object overhead.
	model := int64(pageB + tableB)
	if measured > model*5/4 || measured < model*3/4 {
		t.Errorf("measured live heap %.1f KiB diverges from model %.1f KiB (>25%%)",
			kib(int(measured)), kib(int(model)))
	}
}
