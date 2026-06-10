package self_mending

import (
	"reflect"
	"testing"
)

func TestExpandColumnHashCompatibilityFullExpansion(t *testing.T) {
	const globalMinCol = 4

	s, err := NewCountMinSketch(1, 8, []uint32{1}, globalMinCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	// Two distinct segments:
	// segment 0: [3, 5, 6, 9]
	// segment 1: [20, 40, 60, 90]
	columnHashCompatSetCountRow(t, &s, []float64{
		3, 5, 6, 9,
		20, 40, 60, 90,
	})

	tests := []struct {
		name   string
		suffix uint64
		offset uint64
	}{
		{name: "00 keeps segment 0", suffix: 0b00, offset: 0},
		{name: "01 keeps segment 1", suffix: 0b01, offset: 1},
		{name: "10 moves to copy of segment 0", suffix: 0b10, offset: 2},
		{name: "11 moves to copy of segment 1", suffix: 0b11, offset: 3},
	}

	before := make(map[string]float64, len(tests))

	for _, tt := range tests {
		h := hashWithRoutingSuffix(tt.suffix, tt.offset, globalMinCol)

		beforeCol := s.columnFromHash(h)
		before[tt.name] = columnHashCompatCountAt(&s, 0, beforeCol)
	}

	if err := s.Expand(8); err != nil {
		t.Fatal(err)
	}

	if s.col != 16 {
		t.Fatalf("col after Expand = %d, want 16", s.col)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := hashWithRoutingSuffix(tt.suffix, tt.offset, globalMinCol)

			afterCol := s.columnFromHash(h)
			afterValue := columnHashCompatCountAt(&s, 0, afterCol)

			if afterValue != before[tt.name] {
				t.Fatalf(
					"hash compatibility failed: after col %d has value %v, want previous value %v",
					afterCol,
					afterValue,
					before[tt.name],
				)
			}
		})
	}
}

func TestExpandColumnHashCompatibilityPartialExpansion(t *testing.T) {
	const globalMinCol = 4

	s, err := NewCountMinSketch(1, 6, []uint32{1}, globalMinCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	// Layout:
	// seg1: [3, 5, 6, 9]
	// seg2: [20, 40]
	columnHashCompatSetCountRow(t, &s, []float64{
		3, 5, 6, 9,
		20, 40,
	})

	tests := []struct {
		name   string
		suffix uint64
		offset uint64
	}{
		{
			name:   "newly available expanded column copies offset 2",
			suffix: 0b01,
			offset: 2,
		},
		{
			name:   "newly available expanded column copies offset 3",
			suffix: 0b01,
			offset: 3,
		},
	}

	before := make(map[string]float64, len(tests))

	for _, tt := range tests {
		h := hashWithRoutingSuffix(tt.suffix, tt.offset, globalMinCol)

		beforeCol := s.columnFromHash(h)
		before[tt.name] = columnHashCompatCountAt(&s, 0, beforeCol)

		if beforeCol != int(tt.offset) {
			t.Fatalf("%s: before column = %d, want fallback column %d", tt.name, beforeCol, tt.offset)
		}
	}

	if err := s.Expand(2); err != nil {
		t.Fatal(err)
	}

	if s.col != 8 {
		t.Fatalf("col after Expand = %d, want 8", s.col)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := hashWithRoutingSuffix(tt.suffix, tt.offset, globalMinCol)

			afterCol := s.columnFromHash(h)
			afterValue := columnHashCompatCountAt(&s, 0, afterCol)

			wantCol := globalMinCol + int(tt.offset)
			if afterCol != wantCol {
				t.Fatalf("after column = %d, want %d", afterCol, wantCol)
			}
			if afterValue != before[tt.name] {
				t.Fatalf(
					"hash compatibility failed: after col %d has value %v, want previous value %v",
					afterCol,
					afterValue,
					before[tt.name],
				)
			}
		})
	}
}

func TestExpandColumnHashCompatibilityAfterMutatingExpandedCells(t *testing.T) {
	const globalMinCol = 4

	s, err := NewCountMinSketch(1, 4, []uint32{1}, globalMinCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	columnHashCompatSetCountRow(t, &s, []float64{
		3, 5, 6, 9,
	})

	if err := s.Expand(2); err != nil {
		t.Fatal(err)
	}

	columnHashCompatSetCountAt(&s, 0, 4, 20)
	columnHashCompatSetCountAt(&s, 0, 5, 40)

	if err := s.Expand(2); err != nil {
		t.Fatal(err)
	}

	wantRow := []float64{
		3, 5, 6, 9,
		20, 40, 6, 9,
	}
	if got := columnHashCompatReadCountRow(&s, 0); !reflect.DeepEqual(got, wantRow) {
		t.Fatalf("row after expansions = %v, want %v", got, wantRow)
	}

	tests := []struct {
		name    string
		suffix  uint64
		offset  uint64
		wantCol int
		wantVal float64
	}{
		{
			name:    "mutated expanded offset 0 remains routable",
			suffix:  0b01,
			offset:  0,
			wantCol: 4,
			wantVal: 20,
		},
		{
			name:    "mutated expanded offset 1 remains routable",
			suffix:  0b00,
			offset:  1,
			wantCol: 1,
			wantVal: 5,
		},
		{
			name:    "newly appended offset 2 copies base value",
			suffix:  0b01,
			offset:  2,
			wantCol: 6,
			wantVal: 6,
		},
		{
			name:    "newly appended offset 3 copies base value",
			suffix:  0b01,
			offset:  3,
			wantCol: 7,
			wantVal: 9,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := hashWithRoutingSuffix(tt.suffix, tt.offset, globalMinCol)

			gotCol := s.columnFromHash(h)
			if gotCol != tt.wantCol {
				t.Fatalf("columnFromHash = %d, want %d", gotCol, tt.wantCol)
			}

			gotVal := columnHashCompatCountAt(&s, 0, gotCol)
			if gotVal != tt.wantVal {
				t.Fatalf("value at column %d = %v, want %v", gotCol, gotVal, tt.wantVal)
			}
		})
	}
}

func columnHashCompatSetCountRow(t *testing.T, s *CountMinSketch, vals []float64) {
	t.Helper()

	if len(vals) != s.col {
		t.Fatalf("row length = %d, want %d", len(vals), s.col)
	}

	for col, v := range vals {
		idx := col
		s.pages[idx>>pageShift][idx&pageMask] = v
	}
}

func columnHashCompatCountAt(s *CountMinSketch, row int, col int) float64 {
	idx := row*s.col + col
	return s.pages[idx>>pageShift][idx&pageMask]
}

func columnHashCompatSetCountAt(s *CountMinSketch, row int, col int, value float64) {
	idx := row*s.col + col
	s.pages[idx>>pageShift][idx&pageMask] = value
}

func columnHashCompatReadCountRow(s *CountMinSketch, row int) []float64 {
	got := make([]float64, s.col)
	for col := 0; col < s.col; col++ {
		got[col] = columnHashCompatCountAt(s, row, col)
	}
	return got
}
