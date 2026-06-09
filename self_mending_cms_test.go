package self_mending

import (
	"fmt"
	"testing"
)

func TestSelfMendingValidation(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	cases := []struct {
		name  string
		row   int
		col   int
		seeds []uint32
	}{
		{"row <= 0", 0, 16, seeds},
		{"col <= 0", CM_ROW_NO, 0, seeds},
		{"odd col", CM_ROW_NO, 15, seeds},
		{"too few seeds", CM_ROW_NO, 16, seeds[:CM_ROW_NO-1]},
	}
	for _, c := range cases {
		if _, err := NewSelfMeasuringCountMinSketch(c.row, c.col, c.seeds, 99, c.col); err == nil {
			t.Errorf("%s: expected error, got nil", c.name)
		}
	}
}

func TestSelfMendingSplitDeterministic(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, 12345, CM_MIN_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	for i := 0; i < 100; i++ {
		k := fmt.Sprintf("key-%d", i)
		first := s.splitIndex(k)
		if first != cms1 && first != cms2 {
			t.Fatalf("splitIndex(%q) = %d, want 0 or 1", k, first)
		}
		for j := 0; j < 5; j++ {
			if got := s.splitIndex(k); got != first {
				t.Fatalf("splitIndex(%q) not deterministic: %d then %d", k, first, got)
			}
		}
	}
}

func TestSelfMendingBasicCount(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, 777, CM_MIN_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	const n = 50
	for i := 0; i < n; i++ {
		s.SelfMendingCMProcessing("hello", 1)
	}

	if got := s.EstimateStringCount("hello"); got < n {
		t.Errorf("count(hello) = %v, want >= %d", got, n)
	}
	// Every processed item records exactly one unseen-error sample on the
	// sibling sub-sketch, so the two counters must sum to the call count.
	if total := s.UnseenSamplesCMS1() + s.UnseenSamplesCMS2(); total != n {
		t.Errorf("total unseen samples = %d, want %d", total, n)
	}
}

func TestSelfMendingUnseenSamplesInvariant(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, 555, CM_MIN_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	const total = 1000
	for i := 0; i < total; i++ {
		s.SelfMendingCMProcessing(fmt.Sprintf("k%d", i%37), 1)
	}

	if got := s.UnseenSamplesCMS1() + s.UnseenSamplesCMS2(); got != total {
		t.Errorf("total unseen samples = %d, want %d", got, total)
	}
	if e := s.AvgUnseenErrorCMS1(); e < 0 {
		t.Errorf("avg unseen error cms1 = %v, want >= 0", e)
	}
	if e := s.AvgUnseenErrorCMS2(); e < 0 {
		t.Errorf("avg unseen error cms2 = %v, want >= 0", e)
	}
	// An out-of-range sketch index is defined to return 0.
	if e := s.AvgUnseenError(5); e != 0 {
		t.Errorf("AvgUnseenError(out-of-range) = %v, want 0", e)
	}
}

// findKeyWithSplit returns a key that routes to the requested sub-sketch.
func findKeyWithSplit(s SelfMendingCountMinSketch, want int) string {
	for i := 0; i < 1_000_000; i++ {
		k := fmt.Sprintf("probe-%d", i)
		if s.splitIndex(k) == want {
			return k
		}
	}
	panic("no key found for requested split")
}

// With col=2 each sub-sketch has a single column, so every key collides into
// that one cell and all estimates are exact. This lets us assert the exact
// unseen-error value the self-measuring mechanism reports.
//
// We insert b three times (into cms2), then a twice (into cms1). When a is
// processed, the unseen error is measured against cms2, which already holds 3
// counts in its shared cell, so each of a's two inserts records an error of 3.
func TestSelfMendingUnseenErrorDeterministic(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, 2, seeds, 31337, 2)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	if s.SubSketchCol() != 1 {
		t.Fatalf("SubSketchCol() = %d, want 1", s.SubSketchCol())
	}

	a := findKeyWithSplit(s, cms1) // routes to sub-sketch 0
	b := findKeyWithSplit(s, cms2) // routes to sub-sketch 1

	for i := 0; i < 3; i++ {
		s.SelfMendingCMProcessing(b, 1)
	}
	for i := 0; i < 2; i++ {
		s.SelfMendingCMProcessing(a, 1)
	}

	if got := s.EstimateStringCount(a); got != 2 {
		t.Errorf("count(a) = %v, want 2", got)
	}
	if got := s.EstimateStringCount(b); got != 3 {
		t.Errorf("count(b) = %v, want 3", got)
	}
	// b's inserts measured the unseen error on cms1, which was empty -> 0.
	if got := s.AvgUnseenErrorCMS1(); got != 0 {
		t.Errorf("avg unseen error cms1 = %v, want 0", got)
	}
	// a's inserts measured the unseen error on cms2, which held 3 -> avg 3.
	if got := s.AvgUnseenErrorCMS2(); got != 3 {
		t.Errorf("avg unseen error cms2 = %v, want 3", got)
	}
	if got := s.UnseenSamplesCMS1(); got != 3 {
		t.Errorf("unseen samples cms1 = %d, want 3", got)
	}
	if got := s.UnseenSamplesCMS2(); got != 2 {
		t.Errorf("unseen samples cms2 = %d, want 2", got)
	}
}
