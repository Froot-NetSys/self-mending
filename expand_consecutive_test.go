package self_mending

import "testing"

// TestExpandConsecutive guards the consecutive-expansion case: a CHAIN of small
// expansions (A->B->C->...) must never undercount after any step. Expand keeps
// no state beyond col, so this proves the segment index alone carries enough
// routing history for repeated growth.
func TestExpandConsecutive(t *testing.T) {
	const numKeys = 600
	for _, start := range []int{128, 256, 384, 512} {
		s, err := NewCountMinSketch(CM_ROW_NO, start, testSeeds(CM_ROW_NO))
		if err != nil {
			t.Fatal(err)
		}
		want := fillKnown(t, &s, numKeys)
		for w := start + CM_MIN_COL_NO; w <= 2048; w += CM_MIN_COL_NO {
			if err := s.Expand(CM_MIN_COL_NO); err != nil {
				t.Fatalf("start=%d step ->%d: %v", start, w, err)
			}
			if s.Col() != w {
				t.Fatalf("Col=%d want %d", s.Col(), w)
			}
			under := 0
			for k, c := range want {
				if s.EstimateStringCount(k) < c {
					under++
				}
			}
			if under > 0 {
				t.Fatalf("start=%d after chain ->%d: %d/%d undercount", start, w, under, numKeys)
			}
		}
		s.FreeCountSketch()
	}
}

// TestExpandPathIndependence proves expansion is path-independent: reaching a
// width by many small steps yields the SAME estimates as one direct jump, so no
// per-step state is needed for consecutive expansions to stay consistent.
func TestExpandPathIndependence(t *testing.T) {
	const numKeys = 600
	const start = CM_MIN_COL_NO
	for target := start + CM_MIN_COL_NO; target <= 2048; target += CM_MIN_COL_NO {
		fill := func() (CountMinSketch, map[string]float64) {
			s, err := NewCountMinSketch(CM_ROW_NO, start, testSeeds(CM_ROW_NO))
			if err != nil {
				t.Fatal(err)
			}
			return s, fillKnown(t, &s, numKeys)
		}

		chained, want := fill()
		for w := start + CM_MIN_COL_NO; w <= target; w += CM_MIN_COL_NO {
			if err := chained.Expand(CM_MIN_COL_NO); err != nil {
				t.Fatal(err)
			}
		}

		direct, _ := fill()
		if err := direct.Expand(target - start); err != nil {
			t.Fatal(err)
		}

		diff := 0
		for k := range want {
			if chained.EstimateStringCount(k) != direct.EstimateStringCount(k) {
				diff++
			}
		}
		if diff > 0 {
			t.Errorf("target=%d: %d/%d estimates differ between chained and direct expand", target, diff, numKeys)
		}
		chained.FreeCountSketch()
		direct.FreeCountSketch()
	}
}

// TestExpandNonSegmentAligned covers expansion by an amount that is not a
// multiple of minCol, leaving a partial trailing segment. columnFromHash only
// routes keys into that partial range when their offset fits, so the copy must
// still never undercount.
func TestExpandNonSegmentAligned(t *testing.T) {
	const numKeys = 600
	for _, c := range [][2]int{{128, 130}, {128, 200}, {256, 300}, {256, 448}, {384, 500}} {
		oc, nc := c[0], c[1]
		s, err := NewCountMinSketch(CM_ROW_NO, oc, testSeeds(CM_ROW_NO))
		if err != nil {
			t.Fatal(err)
		}
		want := fillKnown(t, &s, numKeys)
		if err := s.Expand(nc - oc); err != nil {
			t.Fatalf("%d->%d: %v", oc, nc, err)
		}
		under := 0
		for k, cnt := range want {
			if s.EstimateStringCount(k) < cnt {
				under++
			}
		}
		if under > 0 {
			t.Errorf("%d->%d (non-aligned): %d/%d undercount", oc, nc, under, numKeys)
		}
		s.FreeCountSketch()
	}
}
