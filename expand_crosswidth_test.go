package self_mending

import (
	"fmt"
	"testing"
)

// expandWidths are the (oldCol -> newCol) pairs a merge would exercise: every
// width is a power-of-two multiple of CM_MIN_COL_NO, since that is the routing
// granularity sketches are expanded to before a merge.
var expandWidths = [][2]int{
	{128, 256},   // from minCol (the only case the buggy version got right)
	{128, 512},
	{256, 512},   // from an already-grown width (the broken cases)
	{256, 1024},
	{512, 1024},
	{512, 2048},
	// Non-power-of-two multiples of minCol (128): previously rejected by the
	// "must be power-of-two multiples of minCol" restriction. Exercise a
	// pow2->non-pow2 grow, non-pow2->pow2, non-pow2->non-pow2, and a partial
	// grow that stays within the same base level.
	{128, 384},
	{256, 640},
	{384, 512},
	{384, 896},
	{256, 384},
}

// fillKnown inserts keys with deterministic, distinct true counts and returns
// the ground truth so a reader can assert the CMS never undercounts.
func fillKnown(t *testing.T, s *CountMinSketch, n int) map[string]float64 {
	t.Helper()
	want := make(map[string]float64, n)
	for i := 0; i < n; i++ {
		k := fmt.Sprintf("key-%d", i)
		c := float64((i % 13) + 1)
		for j := 0; j < int(c); j++ {
			s.CMProcessing(k, 1)
		}
		want[k] = c
	}
	return want
}

// TestExpandPreservesCountsAcrossWidths is the regression guard for the
// expand/merge routing: after Expand, every key's estimate must still be >= its
// true count (the defining CMS invariant). The buggy duplication undercounts for
// every pair whose oldCol > minCol.
func TestExpandPreservesCountsAcrossWidths(t *testing.T) {
	const numKeys = 800
	for _, w := range expandWidths {
		oldCol, newCol := w[0], w[1]
		t.Run(fmt.Sprintf("%d_to_%d", oldCol, newCol), func(t *testing.T) {
			s, err := NewCountMinSketch(CM_ROW_NO, oldCol, testSeeds(CM_ROW_NO))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { s.FreeCountSketch() }() // closure: free post-Expand state, not the pre-Expand snapshot

			want := fillKnown(t, &s, numKeys)

			// Sanity: a CMS never undercounts before expansion either.
			for k, c := range want {
				if got := s.EstimateStringCount(k); got < c {
					t.Fatalf("pre-expand undercount for %s: got %v, want >= %v", k, got, c)
				}
			}

			if err := s.Expand(newCol - oldCol); err != nil {
				t.Fatalf("Expand(%d): %v", newCol-oldCol, err)
			}
			if s.Col() != newCol {
				t.Fatalf("Col after Expand = %d, want %d", s.Col(), newCol)
			}

			under := 0
			for k, c := range want {
				if got := s.EstimateStringCount(k); got < c {
					under++
					if under <= 3 {
						t.Errorf("post-expand undercount for %s: got %v, want >= %v", k, got, c)
					}
				}
			}
			if under > 0 {
				t.Fatalf("%d/%d keys undercount after Expand %d->%d (CMS invariant violated)",
					under, numKeys, oldCol, newCol)
			}
		})
	}
}

// TestExpandToCommonWidthForMerge mirrors the real merge precondition: two
// sketches that adapted to different widths are expanded to a common width, and
// each must still answer >= its own true counts afterward (the prerequisite for
// summing two aligned sketches cell-by-cell).
func TestExpandToCommonWidthForMerge(t *testing.T) {
	const numKeys = 500
	const common = 1024

	makeAt := func(col int, salt string) (CountMinSketch, map[string]float64) {
		s, err := NewCountMinSketch(CM_ROW_NO, col, testSeeds(CM_ROW_NO))
		if err != nil {
			t.Fatal(err)
		}
		want := make(map[string]float64, numKeys)
		for i := 0; i < numKeys; i++ {
			k := salt + fmt.Sprintf("-%d", i)
			c := float64((i % 7) + 1)
			for j := 0; j < int(c); j++ {
				s.CMProcessing(k, 1)
			}
			want[k] = c
		}
		return s, want
	}

	a, wantA := makeAt(256, "a")
	defer func() { a.FreeCountSketch() }()
	b, wantB := makeAt(512, "b")
	defer func() { b.FreeCountSketch() }()

	if err := a.Expand(common - a.Col()); err != nil {
		t.Fatalf("Expand a: %v", err)
	}
	if err := b.Expand(common - b.Col()); err != nil {
		t.Fatalf("Expand b: %v", err)
	}
	if a.Col() != common || b.Col() != common {
		t.Fatalf("widths after expand: a=%d b=%d, want %d", a.Col(), b.Col(), common)
	}

	for k, c := range wantA {
		if got := a.EstimateStringCount(k); got < c {
			t.Fatalf("a undercount after expand for %s: got %v, want >= %v", k, got, c)
		}
	}
	for k, c := range wantB {
		if got := b.EstimateStringCount(k); got < c {
			t.Fatalf("b undercount after expand for %s: got %v, want >= %v", k, got, c)
		}
	}
}
