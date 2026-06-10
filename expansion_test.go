package self_mending

import (
	"reflect"
	"testing"
)

const (
	expandTestCount = iota
	expandTestSum
	expandTestSum2
)

func TestCountMinSketchExpandMultipleExpansionsWithMutatedCounters(t *testing.T) {
	s, err := NewCountMinSketch(2, 4, []uint32{1, 2}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	expandTestSetCounterRow(t, &s, 0, []float64{3, 5, 4, 9})
	expandTestSetCounterRow(t, &s, 1, []float64{13, 17, 23, 29})
	expandTestRefreshNorms(t, &s)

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
	expandTestRefreshNorms(t, &s)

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
	expandTestRefreshNorms(t, &s)

	expandTestMustExpand(t, &s, 5)
	expandTestAssertCounterRows(t, &s, [][]float64{
		{6, 8, 4, 9, 11, 10, 4, 9, 6, 8, 4, 9, 11},
		{41, 43, 23, 29, 47, 37, 23, 29, 41, 43, 23, 29, 47},
	})
}

func TestCountMinSketchExpandCopiesCellsAppendedEarlierInSameCall(t *testing.T) {
	s, err := NewCountMinSketch(1, 2, []uint32{1}, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	expandTestSetCounterRow(t, &s, 0, []float64{3, 5})
	expandTestRefreshNorms(t, &s)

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
	expandTestSetRegionCell(s, expandTestCount, row, col, count)
	expandTestSetRegionCell(s, expandTestSum, row, col, count*10)
	expandTestSetRegionCell(s, expandTestSum2, row, col, count*100)
}

func expandTestAssertCounterRows(t *testing.T, s *CountMinSketch, want [][]float64) {
	t.Helper()

	for r := range want {
		if got := expandTestReadRegionRow(s, expandTestCount, r); !reflect.DeepEqual(got, want[r]) {
			t.Fatalf("count row %d = %v, want %v", r, got, want[r])
		}
		if got, wantSum := expandTestReadRegionRow(s, expandTestSum, r), expandTestScale(want[r], 10); !reflect.DeepEqual(got, wantSum) {
			t.Fatalf("sum row %d = %v, want %v", r, got, wantSum)
		}
		if got, wantSum2 := expandTestReadRegionRow(s, expandTestSum2, r), expandTestScale(want[r], 100); !reflect.DeepEqual(got, wantSum2) {
			t.Fatalf("sum2 row %d = %v, want %v", r, got, wantSum2)
		}
	}

	expandTestAssertNorms(t, s, want)

	wantBase, wantBits := indexLevel(s.col, s.global_min_col)
	if s.index_base_size != wantBase || s.index_base_bits != wantBits || s.expand_from != s.col-wantBase {
		t.Fatalf("bad index state: base=%d bits=%d expand_from=%d", s.index_base_size, s.index_base_bits, s.expand_from)
	}
}

func expandTestSetRegionCell(s *CountMinSketch, region, row, col int, value float64) {
	idx := expandTestRegionOffset(s, region) + row*s.col + col
	s.pages[idx>>pageShift][idx&pageMask] = value
}

func expandTestReadRegionRow(s *CountMinSketch, region, row int) []float64 {
	got := make([]float64, s.col)
	base := expandTestRegionOffset(s, region) + row*s.col

	for col := 0; col < s.col; col++ {
		idx := base + col
		got[col] = s.pages[idx>>pageShift][idx&pageMask]
	}

	return got
}

func expandTestRegionOffset(s *CountMinSketch, region int) int {
	switch region {
	case expandTestCount:
		return 0
	case expandTestSum:
		return s.n
	case expandTestSum2:
		return 2 * s.n
	default:
		panic("unknown expand test region")
	}
}

func expandTestScale(vals []float64, factor float64) []float64 {
	scaled := make([]float64, len(vals))
	for i, v := range vals {
		scaled[i] = v * factor
	}
	return scaled
}

func expandTestRefreshNorms(t *testing.T, s *CountMinSketch) {
	t.Helper()

	l1Off := 3 * s.n
	l2Off := l1Off + s.row

	for row := 0; row < s.row; row++ {
		var l1 float64
		var l2 float64

		for col := 0; col < s.col; col++ {
			idx := row*s.col + col
			v := s.pages[idx>>pageShift][idx&pageMask]
			l1 += v
			l2 += v * v
		}

		s.pages[(l1Off+row)>>pageShift][(l1Off+row)&pageMask] = l1
		s.pages[(l2Off+row)>>pageShift][(l2Off+row)&pageMask] = l2
	}
}

func expandTestAssertNorms(t *testing.T, s *CountMinSketch, wantRows [][]float64) {
	t.Helper()

	l1Off := 3 * s.n
	l2Off := l1Off + s.row

	for row, want := range wantRows {
		var wantL1 float64
		var wantL2 float64

		for _, v := range want {
			wantL1 += v
			wantL2 += v * v
		}

		gotL1 := s.pages[(l1Off+row)>>pageShift][(l1Off+row)&pageMask]
		gotL2 := s.pages[(l2Off+row)>>pageShift][(l2Off+row)&pageMask]

		if gotL1 != wantL1 {
			t.Fatalf("l1 row %d = %v, want %v", row, gotL1, wantL1)
		}
		if gotL2 != wantL2 {
			t.Fatalf("l2 row %d = %v, want %v", row, gotL2, wantL2)
		}
	}
}
