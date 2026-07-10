package self_mending

import "testing"

func testHelpersReadRow(s *CountMinSketch, row int) []float64 {
	got := make([]float64, s.col)
	base := row * s.col
	for col := 0; col < s.col; col++ {
		idx := base + col
		got[col] = s.pages[idx>>pageShift][idx&pageMask]
	}
	return got
}

func testHelpersSetCell(s *CountMinSketch, row, col int, value float64) {
	idx := row*s.col + col
	s.pages[idx>>pageShift][idx&pageMask] = value
}

func testHelpersReadCell(s *CountMinSketch, row, col int) float64 {
	idx := row*s.col + col
	return s.pages[idx>>pageShift][idx&pageMask]
}

// ------------ Assertions ------------

func testHelpersAssertRows(t *testing.T, s *CountMinSketch, want [][]float64) {
	t.Helper()

	for r := range want {
		for c, wantCell := range want[r] {
			if got := testHelpersReadCell(s, r, c); got != wantCell {
				t.Fatalf("row %d col %d = %v, want %v", r, c, got, wantCell)
			}
		}
	}
}
