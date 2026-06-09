package self_mending

import "testing"

// TestPagedReuseSteadyStateAllocs verifies the core benefit of paged storage:
// once the page pool is warm, constructing and freeing a sketch recycles its
// bulk counter memory instead of reallocating it. Before paging, every New
// reallocated the whole count/sum/sum2 matrices (~20 allocs for a plain CMS,
// ~42 for self-mending); here a warm New+Free cycle should allocate next to
// nothing.
func TestPagedReuseSteadyStateAllocs(t *testing.T) {
	if raceEnabled {
		t.Skip("AllocsPerRun is unreliable under -race")
	}
	seeds := testSeeds(CM_ROW_NO)

	// Warm the pools so the first measured cycle reuses pages.
	for i := 0; i < 64; i++ {
		s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
		if err != nil {
			t.Fatal(err)
		}
		s.FreeCountSketch()
	}

	allocs := testing.AllocsPerRun(200, func() {
		s, _ := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
		s.FreeCountSketch()
	})
	t.Logf("warm CMS New+Free: %.1f allocs/op (pre-paging was ~20)", allocs)
	if allocs > 4 {
		t.Errorf("warm New+Free = %.1f allocs/op, want <= 4 (pages not being recycled?)", allocs)
	}
}

// TestPagedReuseAcrossWidths is the variable-size analogue: cycling through a
// range of widths (as adapting tumbling windows do) must still recycle pages,
// since pages are uniform and fungible regardless of a sketch's column count.
func TestPagedReuseAcrossWidths(t *testing.T) {
	if raceEnabled {
		t.Skip("AllocsPerRun is unreliable under -race")
	}
	seeds := testSeeds(CM_ROW_NO)
	widths := []int{8, 64, 512, 2048, CM_COL_NO}

	// Warm every width once; uniform pages mean any freed page serves any width.
	for _, col := range widths {
		s, err := NewCountMinSketch(CM_ROW_NO, col, seeds, col)
		if err != nil {
			t.Fatal(err)
		}
		s.FreeCountSketch()
	}

	i := 0
	allocs := testing.AllocsPerRun(len(widths)*40, func() {
		col := widths[i%len(widths)]
		i++
		s, _ := NewCountMinSketch(CM_ROW_NO, col, seeds, col)
		s.FreeCountSketch()
	})
	t.Logf("warm New+Free cycling widths %v: %.1f allocs/op", widths, allocs)
	if allocs > 4 {
		t.Errorf("variable-width New+Free = %.1f allocs/op, want <= 4", allocs)
	}
}

// TestPagedReuseCorrectness guards against the classic pool bug: a page handed
// to a new sketch must be zeroed, so counts from a freed sketch never leak into
// the next one that reuses its pages.
func TestPagedReuseCorrectness(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

	// Fill a wide sketch, then free it so its pages return to the pool.
	hot, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		hot.CMProcessing("leak-me", 7)
	}
	if got := hot.EstimateStringCount("leak-me"); got < 1000 {
		t.Fatalf("sanity: estimate %v < 1000 before free", got)
	}
	hot.FreeCountSketch()

	// A fresh sketch that reuses those pages must see an empty table.
	fresh, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.FreeCountSketch()
	if got := fresh.EstimateStringCount("leak-me"); got != 0 {
		t.Errorf("reused sketch leaked state: EstimateStringCount = %v, want 0", got)
	}
}
