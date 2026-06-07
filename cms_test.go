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
	if _, err := NewCountMinSketch(0, 16, seeds); err == nil {
		t.Error("expected error for row <= 0")
	}
	if _, err := NewCountMinSketch(3, 0, seeds); err == nil {
		t.Error("expected error for col <= 0")
	}
}

func TestNewCountMinSketchCaps(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO+100, CM_COL_NO+100000, seeds)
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
	s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds)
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
	s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds)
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
		s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds)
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

func TestCountMinSketchExpandRepeatsRows(t *testing.T) {
	if CM_COL_NO < 10 {
		t.Skipf("CM_COL_NO=%d too small for this expand test", CM_COL_NO)
	}

	tests := []struct {
		name           string
		additionalSize int
		wantCol        int
	}{
		{name: "append partial row", additionalSize: 3, wantCol: 7},
		{name: "append more than one row", additionalSize: 6, wantCol: 10},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const row = 2
			const oldCol = 4

			cms, err := NewCountMinSketch(row, oldCol, []uint32{1, 2})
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

			if err := cms.Expand(tc.additionalSize); err != nil {
				t.Fatalf("Expand(%d): %v", tc.additionalSize, err)
			}

			if got := cms.Col(); got != tc.wantCol {
				t.Fatalf("Col after Expand = %d, want %d", got, tc.wantCol)
			}

			newCol := tc.wantCol
			newN := row * newCol

			for r := 0; r < row; r++ {
				for c := 0; c < newCol; c++ {
					oldC := c % oldCol

					if got, want := cms.at(r*newCol+c), countRows[r][oldC]; got != want {
						t.Fatalf("count[%d][%d] = %v, want %v", r, c, got, want)
					}
					if got, want := cms.at(newN+r*newCol+c), sumRows[r][oldC]; got != want {
						t.Fatalf("sum[%d][%d] = %v, want %v", r, c, got, want)
					}
					if got, want := cms.at(2*newN+r*newCol+c), sum2Rows[r][oldC]; got != want {
						t.Fatalf("sum2[%d][%d] = %v, want %v", r, c, got, want)
					}
				}
			}

			l1Off := 3 * newN
			l2Off := 3*newN + row

			for r := 0; r < row; r++ {
				var wantL1, wantL2 float64
				for c := 0; c < newCol; c++ {
					v := countRows[r][c%oldCol]
					wantL1 += v
					wantL2 += v * v
				}

				if got := cms.at(l1Off + r); got != wantL1 {
					t.Fatalf("l1[%d] = %v, want %v", r, got, wantL1)
				}
				if got := cms.at(l2Off + r); got != wantL2 {
					t.Fatalf("l2[%d] = %v, want %v", r, got, wantL2)
				}
			}
		})
	}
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
