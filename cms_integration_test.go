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

	s, err := NewCountMinSketch(1, 5, []uint32{1}, globalMinCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	// Layout:
	// seg1: [3, 5, 6, 9]
	// seg2: [20]
	columnHashCompatSetCountRow(t, &s, []float64{
		3, 5, 6, 9,
		20,
	})

	tests := []struct {
		name     string
		suffix   uint64
		offset   uint64
		afterCol int
	}{
		{
			name:     "expanded column offset 1 becomes available after expand",
			suffix:   0b01,
			offset:   1,
			afterCol: 5,
		},
		{
			name:     "expanded column offset 2 is still missing after expand",
			suffix:   0b01,
			offset:   2,
			afterCol: 2,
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

	if err := s.Expand(1); err != nil {
		t.Fatal(err)
	}

	if s.col != 6 {
		t.Fatalf("col after Expand = %d, want 6", s.col)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := hashWithRoutingSuffix(tt.suffix, tt.offset, globalMinCol)

			afterCol := s.columnFromHash(h)
			afterValue := columnHashCompatCountAt(&s, 0, afterCol)

			if afterCol != tt.afterCol {
				t.Fatalf("after column = %d, want %d", afterCol, tt.afterCol)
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
			suffix:  0b1,
			offset:  0,
			wantCol: 4,
			wantVal: 20,
		},
		{
			name:    "mutated expanded offset 1 (seg0) remains routable",
			suffix:  0b0,
			offset:  1,
			wantCol: 1,
			wantVal: 5,
		},
		{
			name:    "mutated expanded offset 1 (seg1) remains routable",
			suffix:  0b1,
			offset:  1,
			wantCol: 5,
			wantVal: 40,
		},
		{
			name:    "newly appended offset 2 copies base value",
			suffix:  0b1,
			offset:  2,
			wantCol: 6,
			wantVal: 6,
		},
		{
			name:    "newly appended offset 3 copies base value",
			suffix:  0b1,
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

func TestExpandColumnHashCompatibilityAfterMutatingExpandedCellsGlobalMinCol2(t *testing.T) {
	const globalMinCol = 2

	s, err := NewCountMinSketch(1, 7, []uint32{1}, globalMinCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	// Four 2-cell segments:
	// segment 0: [3, 5]
	// segment 1: [7, 11]
	// segment 2: [13, 17]
	// segment 3: [19, -]
	columnHashCompatSetCountRow(t, &s, []float64{
		3, 5,
		7, 11,
		13, 17,
		19,
	})

	if err := s.Expand(5); err != nil {
		t.Fatal(err)
	}

	// Mutate the newly expanded cells:
	// columns 8..11 were copied from columns 0..3.
	columnHashCompatSetCountAt(&s, 0, 8, 30)
	columnHashCompatSetCountAt(&s, 0, 9, 50)
	columnHashCompatSetCountAt(&s, 0, 10, 70)
	columnHashCompatSetCountAt(&s, 0, 11, 110)

	if err := s.Expand(3); err != nil {
		t.Fatal(err)
	}

	wantRow := []float64{
		3, 5,
		7, 11,
		13, 17,
		19, 11,
		30, 50,
		70, 110,
		13, 17,
		19,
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
			name:    "suffix 100 offset 0 routes to mutated copy of segment 0",
			suffix:  0b100,
			offset:  0,
			wantCol: 8,
			wantVal: 30,
		},
		{
			name:    "suffix 100 offset 1 routes to mutated copy of segment 0",
			suffix:  0b100,
			offset:  1,
			wantCol: 9,
			wantVal: 50,
		},
		{
			name:    "suffix 101 offset 0 routes to mutated copy of segment 1",
			suffix:  0b101,
			offset:  0,
			wantCol: 10,
			wantVal: 70,
		},
		{
			name:    "suffix 101 offset 1 routes to mutated copy of segment 1",
			suffix:  0b101,
			offset:  1,
			wantCol: 11,
			wantVal: 110,
		},
		{
			name:    "suffix 110 offset 0 routes to final copy of segment 2",
			suffix:  0b110,
			offset:  0,
			wantCol: 12,
			wantVal: 13,
		},
		{
			name:    "suffix 111 offset 1 routes to final copy of segment 3",
			suffix:  0b111,
			offset:  1,
			wantCol: 7,
			wantVal: 11,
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

func TestColumnFromHashSameElementReroutesAfterExpand(t *testing.T) {
	const globalMinCol = 4

	s, err := NewCountMinSketch(1, 6, []uint32{1}, globalMinCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()

	columnHashCompatSetCountRow(t, &s, []float64{
		3, 5, 6, 9,
		20, 40,
	})

	// suffix 01 has routing bit t = 1.
	// With col=6, segment 1 offset 2 would be column 6, which does not exist,
	// so the hash must fall back to base segment 0 offset 2.
	h := hashWithRoutingSuffix(0b01, 2, globalMinCol)

	beforeCol := s.columnFromHash(h)
	if beforeCol != 2 {
		t.Fatalf("before expand columnFromHash = %d, want 2", beforeCol)
	}

	beforeVal := columnHashCompatCountAt(&s, 0, beforeCol)
	if beforeVal != 6 {
		t.Fatalf("before expand value at column %d = %v, want 6", beforeCol, beforeVal)
	}

	if err := s.Expand(2); err != nil {
		t.Fatal(err)
	}

	// Now col=8, so segment 1 offset 2 exists as column 6.
	// Expand copied column 2 into column 6, so the same hash can safely reroute.
	afterCol := s.columnFromHash(h)
	if afterCol != 6 {
		t.Fatalf("after expand columnFromHash = %d, want 6", afterCol)
	}

	afterVal := columnHashCompatCountAt(&s, 0, afterCol)
	if afterVal != beforeVal {
		t.Fatalf("after expand value at column %d = %v, want previous value %v", afterCol, afterVal, beforeVal)
	}
}
func TestColumnFromHashSameElementReroutesWhenSuffixGrowsFromOneBitToTwoBits(t *testing.T) {
	const globalMinCol = 2

	tests := []struct {
		name      string
		h         uint64
		beforeCol int
		afterCol  int
		wantVal   float64
	}{
		{
			name:      "suffix 10 moves from segment 0 to copy of segment 0",
			h:         hashWithRoutingSuffix(0b10, 1, globalMinCol),
			beforeCol: 1,
			afterCol:  5,
			wantVal:   5,
		},
		{
			name:      "suffix 01 stays in segment 1",
			h:         hashWithRoutingSuffix(0b01, 1, globalMinCol),
			beforeCol: 3,
			afterCol:  3,
			wantVal:   11,
		},
		{
			name:      "suffix 11 moves from segment 1 to copy of segment 1",
			h:         hashWithRoutingSuffix(0b11, 1, globalMinCol),
			beforeCol: 3,
			afterCol:  7,
			wantVal:   11,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := NewCountMinSketch(1, 4, []uint32{1}, globalMinCol)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.FreeCountSketch() }()

			// Two 2-cell segments:
			// segment 0: [3, 5]
			// segment 1: [7, 11]
			columnHashCompatSetCountRow(t, &s, []float64{
				3, 5,
				7, 11,
			})

			beforeCol := s.columnFromHash(tt.h)
			if beforeCol != tt.beforeCol {
				t.Fatalf("before expand columnFromHash = %d, want %d", beforeCol, tt.beforeCol)
			}

			beforeVal := columnHashCompatCountAt(&s, 0, beforeCol)
			if beforeVal != tt.wantVal {
				t.Fatalf("before expand value at column %d = %v, want %v", beforeCol, beforeVal, tt.wantVal)
			}

			if err := s.Expand(4); err != nil {
				t.Fatal(err)
			}

			if s.col != 8 {
				t.Fatalf("col after Expand = %d, want 8", s.col)
			}

			afterCol := s.columnFromHash(tt.h)
			if afterCol != tt.afterCol {
				t.Fatalf("after expand columnFromHash = %d, want %d", afterCol, tt.afterCol)
			}

			afterVal := columnHashCompatCountAt(&s, 0, afterCol)
			if afterVal != beforeVal {
				t.Fatalf("after expand value at column %d = %v, want previous value %v", afterCol, afterVal, beforeVal)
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
