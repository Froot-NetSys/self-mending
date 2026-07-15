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

	expandTestMustExpand(t, &s, 5)
	expandTestAssertCounterRows(t, &s, [][]float64{
		{3, 5, 3, 5, 3, 5, 3},
	})
}

func TestVirtualExpandedColumnSources(t *testing.T) {
	tests := []struct {
		name         string
		col          int
		globalMinCol int
		targetCol    int
		want         []int
	}{
		{
			name:         "no expansion",
			col:          4,
			globalMinCol: 2,
			targetCol:    4,
			want:         []int{0, 1, 2, 3},
		},
		{
			name:         "expand base row by one",
			col:          4,
			globalMinCol: 2,
			targetCol:    5,
			want:         []int{0, 1, 2, 3, 0},
		},
		{
			name:         "expand base row by two",
			col:          4,
			globalMinCol: 2,
			targetCol:    6,
			want:         []int{0, 1, 2, 3, 0, 1},
		},
		{
			name:         "expand base row across repeated base",
			col:          4,
			globalMinCol: 2,
			targetCol:    9,
			want:         []int{0, 1, 2, 3, 0, 1, 2, 3, 0},
		},
		{
			name:         "expand row with partial tail",
			col:          6,
			globalMinCol: 2,
			targetCol:    8,
			want:         []int{0, 1, 2, 3, 4, 5, 2, 3},
		},
		{
			name:         "expand partial tail and cross next base boundary",
			col:          6,
			globalMinCol: 2,
			targetCol:    10,
			want:         []int{0, 1, 2, 3, 4, 5, 2, 3, 0, 1},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			indexBaseSize, indexBaseBits := indexLevel(tc.col, tc.globalMinCol)

			s := CountMinSketch{
				col:             tc.col,
				global_min_col:  tc.globalMinCol,
				index_base_size: indexBaseSize,
				index_base_bits: indexBaseBits,
			}

			got, err := s.virtualExpandedColumnSources(tc.targetCol)
			if err != nil {
				t.Fatalf("virtualExpandedColumnSources: %v", err)
			}

			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("sources = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestVirtualExpandedColumnSourcesRejectsSmallerTarget(t *testing.T) {
	indexBaseSize, indexBaseBits := indexLevel(6, 2)

	s := CountMinSketch{
		col:             6,
		global_min_col:  2,
		index_base_size: indexBaseSize,
		index_base_bits: indexBaseBits,
	}

	if _, err := s.virtualExpandedColumnSources(5); err == nil {
		t.Fatalf("virtualExpandedColumnSources smaller target error = nil, want error")
	}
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
	testHelpersSetCell(s, row, col, count)
}

func expandTestAssertCounterRows(t *testing.T, s *CountMinSketch, want [][]float64) {
	t.Helper()

	for r := range want {
		if got := testHelpersReadRow(s, r); !reflect.DeepEqual(got, want[r]) {
			t.Fatalf("row %d = %v, want %v", r, got, want[r])
		}
	}

	wantBase, wantBits := indexLevel(s.col, s.global_min_col)
	if s.index_base_size != wantBase || s.index_base_bits != wantBits {
		t.Fatalf("bad index state: base=%d bits=%d", s.index_base_size, s.index_base_bits)
	}
}
