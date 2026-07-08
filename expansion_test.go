package self_mending

import (
	"reflect"
	"testing"
)

func TestCountMinSketchExpandMultipleExpansionsWithMutatedCounters(t *testing.T) {
	s, err := NewCountMinSketch(2, 4, uint64(1)|uint64(2)<<32, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	expandTestSetCounterRow(t, &s, 0, []float64{3, 5, 4, 9})
	expandTestSetCounterRow(t, &s, 1, []float64{13, 17, 23, 29})
	testHelpersRefreshNorms(t, &s)

	expandTestMustExpand(t, &s, 2)
	expandTestAssertCounterRows(t, &s, [][]float64{
		{3, 5, 4, 9, 3, 5},
		{13, 17, 23, 29, 13, 17},
	})

	// Simulate real increments after expansion: the copied tail cells change.
	expandTestSetCounterFamily(t, &s, 0, 4, 7)
	expandTestSetCounterFamily(t, &s, 0, 5, 10)
	expandTestSetCounterFamily(t, &s, 1, 4, 31)
	expandTestSetCounterFamily(t, &s, 1, 5, 37)
	testHelpersRefreshNorms(t, &s)

	expandTestMustExpand(t, &s, 2)
	expandTestAssertCounterRows(t, &s, [][]float64{
		{3, 5, 4, 9, 7, 10, 4, 9},
		{13, 17, 23, 29, 31, 37, 23, 29},
	})

	// Mutate cells that the next expansion will copy from.
	expandTestSetCounterFamily(t, &s, 0, 0, 6)
	expandTestSetCounterFamily(t, &s, 0, 1, 8)
	expandTestSetCounterFamily(t, &s, 0, 4, 11)
	expandTestSetCounterFamily(t, &s, 1, 0, 41)
	expandTestSetCounterFamily(t, &s, 1, 1, 43)
	expandTestSetCounterFamily(t, &s, 1, 4, 47)
	testHelpersRefreshNorms(t, &s)

	expandTestMustExpand(t, &s, 5)
	expandTestAssertCounterRows(t, &s, [][]float64{
		{6, 8, 4, 9, 11, 10, 4, 9, 6, 8, 4, 9, 11},
		{41, 43, 23, 29, 47, 37, 23, 29, 41, 43, 23, 29, 47},
	})
}

func TestCountMinSketchExpandCopiesCellsAppendedEarlierInSameCall(t *testing.T) {
	s, err := NewCountMinSketch(1, 2, uint64(1), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	expandTestSetCounterRow(t, &s, 0, []float64{3, 5})
	testHelpersRefreshNorms(t, &s)

	expandTestMustExpand(t, &s, 5)
	expandTestAssertCounterRows(t, &s, [][]float64{
		{3, 5, 3, 5, 3, 5, 3},
	})
}

func expandTestMustExpand(t *testing.T, s *CountMinSketch, additionalSize int) {
	t.Helper()
	if err := s.Expand(additionalSize); err != nil {
		t.Fatalf("Expand(%d) failed: %v", additionalSize, err)
	}
}

func expandTestSetCounterRow(t *testing.T, s *CountMinSketch, row int, vals []float64) {
	t.Helper()
	if len(vals) != s.col {
		t.Fatalf("row length = %d, want %d", len(vals), s.col)
	}
	for col, v := range vals {
		expandTestSetCounterFamily(t, s, row, col, v)
	}
}

func expandTestSetCounterFamily(t *testing.T, s *CountMinSketch, row, col int, count float64) {
	t.Helper()
	testHelpersSetRegionCell(s, testHelpersCount, row, col, count)
	testHelpersSetRegionCell(s, testHelpersSum, row, col, count*10)
	testHelpersSetRegionCell(s, testHelpersSum2, row, col, count*100)
}

func expandTestAssertCounterRows(t *testing.T, s *CountMinSketch, want [][]float64) {
	t.Helper()

	for r := range want {
		if got := testHelpersReadRegionRow(s, testHelpersCount, r); !reflect.DeepEqual(got, want[r]) {
			t.Fatalf("count row %d = %v, want %v", r, got, want[r])
		}
		if got, wantSum := testHelpersReadRegionRow(s, testHelpersSum, r), testHelpersScale(want[r], 10); !reflect.DeepEqual(got, wantSum) {
			t.Fatalf("sum row %d = %v, want %v", r, got, wantSum)
		}
		if got, wantSum2 := testHelpersReadRegionRow(s, testHelpersSum2, r), testHelpersScale(want[r], 100); !reflect.DeepEqual(got, wantSum2) {
			t.Fatalf("sum2 row %d = %v, want %v", r, got, wantSum2)
		}
	}

	testHelpersAssertNorms(t, s, want)

	wantBase, wantBits := indexLevel(s.col, s.global_min_col)
	if s.index_base_size != wantBase || s.index_base_bits != wantBits {
		t.Fatalf("bad index state: base=%d bits=%d", s.index_base_size, s.index_base_bits)
	}
}
