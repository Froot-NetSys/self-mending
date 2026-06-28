package self_mending

import "testing"

const (
	testHelpersCount = iota
	testHelpersSum
	testHelpersSum2
)

func testHelpersRefreshNorms(t *testing.T, s *CountMinSketch) {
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

func testHelpersScale(vals []float64, factor float64) []float64 {
	scaled := make([]float64, len(vals))
	for i, v := range vals {
		scaled[i] = v * factor
	}
	return scaled
}

func testHelpersScale2D(rows [][]float64, factor float64) [][]float64 {
	scaled := make([][]float64, len(rows))
	for r := range rows {
		scaled[r] = make([]float64, len(rows[r]))
		for c, v := range rows[r] {
			scaled[r][c] = v * factor
		}
	}
	return scaled
}

func testHelpersRegionOffset(s *CountMinSketch, region int) int {
	switch region {
	case testHelpersCount:
		return 0
	case testHelpersSum:
		return s.n
	case testHelpersSum2:
		return 2 * s.n
	default:
		panic("unknown expand test region")
	}
}

func testHelpersReadRegionRow(s *CountMinSketch, region, row int) []float64 {
	got := make([]float64, s.col)
	base := testHelpersRegionOffset(s, region) + row*s.col

	for col := 0; col < s.col; col++ {
		idx := base + col
		got[col] = s.pages[idx>>pageShift][idx&pageMask]
	}

	return got
}

func testHelpersSetRegionCell(s *CountMinSketch, region, row, col int, value float64) {
	idx := testHelpersRegionOffset(s, region) + row*s.col + col
	s.pages[idx>>pageShift][idx&pageMask] = value
}

func testHelpersReadCell(s *CountMinSketch, region, row, col int) float64 {
	idx := testHelpersRegionOffset(s, region) + row*s.col + col
	return s.pages[idx>>pageShift][idx&pageMask]
}

// ------------ Assertions ------------

func testHelpersAssertNorms(t *testing.T, s *CountMinSketch, wantRows [][]float64) {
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

func testHelpersAssertRows(t *testing.T, s *CountMinSketch, region int, want [][]float64) {
	t.Helper()

	for r := range want {
		for c, wantCell := range want[r] {
			if got := testHelpersReadCell(s, region, r, c); got != wantCell {
				t.Fatalf("region %d row %d col %d = %v, want %v", region, r, c, got, wantCell)
			}
		}
	}
}
