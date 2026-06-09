package self_mending

import (
	"math/rand"
	"testing"
)

// testSeeds returns a deterministic set of n row-hash seeds so tests are
// reproducible regardless of the global RNG state.
func testSeeds(n int) []uint32 {
	r := rand.New(rand.NewSource(42))
	seeds := make([]uint32, n)
	for i := range seeds {
		seeds[i] = r.Uint32()
	}
	return seeds
}

func TestNewCountMinSketchValidation(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	if _, err := NewCountMinSketch(0, 16, seeds, 16); err == nil {
		t.Error("expected error for row <= 0")
	}
	if _, err := NewCountMinSketch(3, 0, seeds, 0); err == nil {
		t.Error("expected error for col <= 0")
	}
}

func TestNewCountMinSketchCaps(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO+100, CM_COL_NO+100000, seeds, CM_COL_NO+100000)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	if s.Row() != CM_ROW_NO {
		t.Errorf("Row() = %d, want capped to %d", s.Row(), CM_ROW_NO)
	}
	if s.Col() != CM_COL_NO {
		t.Errorf("Col() = %d, want capped to %d", s.Col(), CM_COL_NO)
	}
}

// With a single key there are no collisions, so the count/sum/sum2 estimates
// are exact. A key that was never inserted reads back zero.
func TestCountMinSketchSingleKeyExact(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	const n = 5
	const val = 2.0
	for i := 0; i < n; i++ {
		s.CMProcessing("apple", val)
	}

	if got := s.EstimateStringCount("apple"); got != n {
		t.Errorf("count(apple) = %v, want %v", got, float64(n))
	}
	if got := s.EstimateStringSum("apple"); got != n*val {
		t.Errorf("sum(apple) = %v, want %v", got, n*val)
	}
	if got := s.EstimateStringSum2("apple"); got != n*val*val {
		t.Errorf("sum2(apple) = %v, want %v", got, n*val*val)
	}
	if got := s.EstimateStringCount("never-inserted"); got != 0 {
		t.Errorf("count(never-inserted) = %v, want 0", got)
	}
}

// The defining guarantee of a Count-Min Sketch: it never underestimates the
// true frequency of a key (collisions can only inflate the count).
func TestCountMinSketchNeverUnderestimates(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	keys := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta"}
	truth := make(map[string]float64)
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 5000; i++ {
		k := keys[r.Intn(len(keys))]
		s.CMProcessing(k, 1)
		truth[k]++
	}

	for k, want := range truth {
		if got := s.EstimateStringCount(k); got < want {
			t.Errorf("count(%s) = %v underestimates true count %v", k, got, want)
		}
	}
}

// FreeCountSketch returns the backing arrays to the pools; a sketch built right
// afterwards must start from a clean (zeroed) state and not see stale counts.
func TestCountMinSketchPoolReuse(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	for iter := 0; iter < 3; iter++ {
		s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
		if err != nil {
			t.Fatalf("iter %d: New: %v", iter, err)
		}
		s.CMProcessing("x", 1)
		if got := s.EstimateStringCount("x"); got != 1 {
			t.Errorf("iter %d: count(x) = %v, want 1 (stale state from pool?)", iter, got)
		}
		if err := s.FreeCountSketch(); err != nil {
			t.Errorf("iter %d: FreeCountSketch: %v", iter, err)
		}
	}
}

func TestCountMinSketchExpandRepeatsRowsMoreThanOnce(t *testing.T) {
	if CM_COL_NO < 13 {
		t.Skipf("CM_COL_NO=%d too small for this expand test", CM_COL_NO)
	}

	const row = 2
	const oldCol = 4

	cms, err := NewCountMinSketch(row, oldCol, []uint32{1, 2}, oldCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cms.FreeCountSketch(); err != nil {
			t.Fatalf("FreeCountSketch: %v", err)
		}
	}()

	countRows := [][]float64{
		{3, 5, 7, 9},
		{2, 4, 6, 8},
	}
	sumRows := [][]float64{
		{30, 50, 70, 90},
		{20, 40, 60, 80},
	}
	sum2Rows := [][]float64{
		{300, 500, 700, 900},
		{200, 400, 600, 800},
	}

	oldN := row * oldCol
	for r := 0; r < row; r++ {
		for c := 0; c < oldCol; c++ {
			setSketchCell(&cms, r*oldCol+c, countRows[r][c])
			setSketchCell(&cms, oldN+r*oldCol+c, sumRows[r][c])
			setSketchCell(&cms, 2*oldN+r*oldCol+c, sum2Rows[r][c])
		}
	}

	if err := cms.Expand(3); err != nil {
		t.Fatalf("Expand(3): %v", err)
	}
	if got := cms.Col(); got != 7 {
		t.Fatalf("Col after Expand(3) = %d, want 7", got)
	}

	wantCountAfterFirst := [][]float64{
		{3, 5, 7, 9, 3, 5, 7},
		{2, 4, 6, 8, 2, 4, 6},
	}
	wantSumAfterFirst := [][]float64{
		{30, 50, 70, 90, 30, 50, 70},
		{20, 40, 60, 80, 20, 40, 60},
	}
	wantSum2AfterFirst := [][]float64{
		{300, 500, 700, 900, 300, 500, 700},
		{200, 400, 600, 800, 200, 400, 600},
	}

	assertSketchRows(t, cms, wantCountAfterFirst, wantSumAfterFirst, wantSum2AfterFirst)

	if err := cms.Expand(6); err != nil {
		t.Fatalf("Expand(6): %v", err)
	}
	if got := cms.Col(); got != 13 {
		t.Fatalf("Col after Expand(6) = %d, want 13", got)
	}

	wantCountAfterSecond := [][]float64{
		{3, 5, 7, 9, 3, 5, 7, 9, 3, 5, 7, 9, 3},
		{2, 4, 6, 8, 2, 4, 6, 8, 2, 4, 6, 8, 2},
	}
	wantSumAfterSecond := [][]float64{
		{30, 50, 70, 90, 30, 50, 70, 90, 30, 50, 70, 90, 30},
		{20, 40, 60, 80, 20, 40, 60, 80, 20, 40, 60, 80, 20},
	}
	wantSum2AfterSecond := [][]float64{
		{300, 500, 700, 900, 300, 500, 700, 900, 300, 500, 700, 900, 300},
		{200, 400, 600, 800, 200, 400, 600, 800, 200, 400, 600, 800, 200},
	}

	assertSketchRows(t, cms, wantCountAfterSecond, wantSumAfterSecond, wantSum2AfterSecond)
}

func assertSketchRows(t *testing.T, cms CountMinSketch, wantCount, wantSum, wantSum2 [][]float64) {
	t.Helper()

	row := cms.Row()
	col := cms.Col()
	n := row * col

	for r := 0; r < row; r++ {
		for c := 0; c < col; c++ {
			if got, want := cms.at(r*col+c), wantCount[r][c]; got != want {
				t.Fatalf("count[%d][%d] = %v, want %v", r, c, got, want)
			}
			if got, want := cms.at(n+r*col+c), wantSum[r][c]; got != want {
				t.Fatalf("sum[%d][%d] = %v, want %v", r, c, got, want)
			}
			if got, want := cms.at(2*n+r*col+c), wantSum2[r][c]; got != want {
				t.Fatalf("sum2[%d][%d] = %v, want %v", r, c, got, want)
			}
		}
	}
}

func TestCountMinSketchExpandAdditionalSizeLargerThanCurrentCol(t *testing.T) {
	if CM_COL_NO < 10 {
		t.Skipf("CM_COL_NO=%d too small for this expand test", CM_COL_NO)
	}

	const row = 2
	const oldCol = 4
	const additionalSize = 6

	cms, err := NewCountMinSketch(row, oldCol, []uint32{1, 2}, oldCol)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cms.FreeCountSketch(); err != nil {
			t.Fatalf("FreeCountSketch: %v", err)
		}
	}()

	countRows := [][]float64{
		{3, 5, 7, 9},
		{2, 4, 6, 8},
	}
	sumRows := [][]float64{
		{30, 50, 70, 90},
		{20, 40, 60, 80},
	}
	sum2Rows := [][]float64{
		{300, 500, 700, 900},
		{200, 400, 600, 800},
	}

	oldN := row * oldCol
	for r := 0; r < row; r++ {
		for c := 0; c < oldCol; c++ {
			setSketchCell(&cms, r*oldCol+c, countRows[r][c])
			setSketchCell(&cms, oldN+r*oldCol+c, sumRows[r][c])
			setSketchCell(&cms, 2*oldN+r*oldCol+c, sum2Rows[r][c])
		}
	}

	if err := cms.Expand(additionalSize); err != nil {
		t.Fatalf("Expand(%d): %v", additionalSize, err)
	}
	if got := cms.Col(); got != oldCol+additionalSize {
		t.Fatalf("Col after Expand(%d) = %d, want %d", additionalSize, got, oldCol+additionalSize)
	}

	wantCount := [][]float64{
		{3, 5, 7, 9, 3, 5, 7, 9, 3, 5},
		{2, 4, 6, 8, 2, 4, 6, 8, 2, 4},
	}
	wantSum := [][]float64{
		{30, 50, 70, 90, 30, 50, 70, 90, 30, 50},
		{20, 40, 60, 80, 20, 40, 60, 80, 20, 40},
	}
	wantSum2 := [][]float64{
		{300, 500, 700, 900, 300, 500, 700, 900, 300, 500},
		{200, 400, 600, 800, 200, 400, 600, 800, 200, 400},
	}

	assertSketchRows(t, cms, wantCount, wantSum, wantSum2)
}

func setSketchCell(s *CountMinSketch, idx int, v float64) {
	s.pages[idx>>pageShift][idx&pageMask] = v
}

func TestCountMinSketchNewIndexing(t *testing.T) {
	m := CM_MIN_COL_NO

	tests := []struct {
		name string
		col  int
		h    uint64
		want int
	}{
		{
			name: "base size uses hash mod min col",
			col:  m,
			h:    0x00000001,
			want: int(uint64(0x00000001) % uint64(m)),
		},
		{
			name: "double size uses top 1 bit of 32-bit hash",
			col:  2 * m,
			h:    0x80000001, // top 1 bit = 1
			want: m + int(uint64(0x80000001)%uint64(m)),
		},
		{
			name: "quad size uses top 2 bits of 32-bit hash",
			col:  4 * m,
			h:    0x80000001, // top 2 bits = 2
			want: 2*m + int(uint64(0x80000001)%uint64(m)),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			baseSize, baseBits := indexLevel(tc.col, m)
			cms := CountMinSketch{
				col:           tc.col,
				minCol:        m,
				indexBaseSize: baseSize,
				indexBaseBits: baseBits,
			}

			if got := cms.columnFromHash(tc.h); got != tc.want {
				t.Fatalf("columnFromHash(%#x) = %d, want %d", tc.h, got, tc.want)
			}
		})
	}
}

func TestCountMinSketchPartialExpandIndexing(t *testing.T) {
	m := CM_MIN_COL_NO

	x := m / 2
	col := 2*m + x

	baseSize, baseBits := indexLevel(col, m)
	cms := CountMinSketch{
		col:           col,
		minCol:        m,
		indexBaseSize: baseSize,
		indexBaseBits: baseBits,
	}

	// Top 2 bits = 2, so expanded candidate is 2*m + offset.
	// offset=1, and x=m/2 > 1, so this lands inside the extra region.
	hExpanded := uint64(0x80000001)
	wantExpanded := 2*m + int(hExpanded%uint64(m))

	if wantExpanded >= col {
		t.Fatalf("bad test setup: wantExpanded=%d outside col=%d", wantExpanded, col)
	}
	if got := cms.columnFromHash(hExpanded); got != wantExpanded {
		t.Fatalf("expanded partial column = %d, want %d", got, wantExpanded)
	}

	// Top 2 bits = 3, so expanded candidate is 3*m + offset.
	// That is outside 2*m+x, so it should fall back to top 1 bit:
	// 1*m + offset.
	hFallback := uint64(0xC0000001)
	wantFallback := m + int(hFallback%uint64(m))

	if got := cms.columnFromHash(hFallback); got != wantFallback {
		t.Fatalf("fallback partial column = %d, want %d", got, wantFallback)
	}
}
