package self_mending

import (
	"errors"
	"math"

	"github.com/twmb/murmur3"
)

// CountMinSketch is a count/sum/sum2 Count-Min Sketch whose cells are stored in
// a flat, page-backed array (see utils.go) so that the backing memory can be
// recycled across windows of different widths via a single global page pool.
//
// The logical layout of the flat cell space (n = row*col) is:
//
//	[0,    n)        count[r][c]   at  r*col + c
//	[n,   2n)        sum[r][c]     at  n  + r*col + c
//	[2n,  3n)        sum2[r][c]    at  2n + r*col + c
//	[3n,  3n+row)    l1[r]         at  3n + r
//	[3n+row, 3n+2row) l2[r]        at  3n + row + r
//
// Cell i is physically pages[i>>pageShift][i&pageMask].
type CountMinSketch struct {
	row   int
	col   int
	n     int // row*col, the stride between the count/sum/sum2 regions
	seed1 []uint32
	pages [][]float64 // page table; each page is pageSizeFloats long

	min_time int64
	max_time int64
}

// at reads the cell at logical index i. Used by the cold cm_l1 / cm_l2 paths;
// the hot insert/estimate paths index s.pages inline to avoid copying the value
// receiver per cell.
func (s CountMinSketch) at(i int) float64 {
	return s.pages[i>>pageShift][i&pageMask]
}

func NewCountMinSketch(row, col int, seed1 []uint32) (s CountMinSketch, err error) {
	if row <= 0 || col <= 0 {
		return CountMinSketch{}, errors.New("CountMinSketch New: values of row and col should be positive.")
	}

	if row > CM_ROW_NO {
		row = CM_ROW_NO
	}

	if col > CM_COL_NO {
		col = CM_COL_NO
	}

	if len(seed1) < row {
		return CountMinSketch{}, errors.New("CountMinSketch New: not enough row hash seeds")
	}

	n := row * col
	total := 3*n + 2*row // count + sum + sum2 regions, plus l1 and l2 vectors
	npages := (total + pageSizeFloats - 1) >> pageShift

	// Acquire and zero the pages. Pages come back from the pool dirty, so each
	// must be cleared to give the fresh sketch empty counters.
	pages := pageTablePool.Get()[:0]
	for i := 0; i < npages; i++ {
		p := pagePool.Get()
		clear(p)
		pages = append(pages, p)
	}

	s = CountMinSketch{
		row:   row,
		col:   col,
		n:     n,
		pages: pages,
		// Seeds are read-only and shared by every sketch; reference rather than
		// copy them so construction allocates nothing here.
		seed1: seed1[:row],
	}

	return s, nil
}

func (s CountMinSketch) FreeCountSketch() error {
	for i := range s.pages {
		pagePool.Put(s.pages[i])
		s.pages[i] = nil
	}
	pageTablePool.Put(s.pages[:0])
	return nil
}

// Row returns the number of rows (hash functions)
func (s CountMinSketch) Row() int { return s.row }

// Col returns the number of colums
func (s CountMinSketch) Col() int { return s.col }

// position writes the per-row column index for key into pos[:s.row]. Callers
// pass a stack-allocated buffer (a [CM_ROW_NO]int array sliced to s.row) so the
// hot path stays allocation-free; pos must have length >= s.row.
func (s CountMinSketch) position(key string, pos []int) {
	for i := 0; i < s.row; i++ {
		pos[i] = int(murmur3.SeedStringSum32(s.seed1[i], key) % uint32(s.col))
	}
}

func (s CountMinSketch) cmProcessingAtPositions(pos []int, value float64) {
	// Hoist the page table and region offsets into locals and index the pages
	// directly: going through the at/add helpers would copy the value receiver
	// on every cell and tank insert throughput.
	pages := s.pages
	col := s.col
	sumOff := s.n
	sum2Off := 2 * s.n
	l1Off := 3 * s.n
	l2Off := 3*s.n + s.row
	value2 := value * value
	rowBase := 0
	for r := 0; r < s.row; r++ {
		ci := rowBase + pos[r] // count cell index

		// count[r][c]++ — read the old value for the l2 delta.
		p := pages[ci>>pageShift]
		off := ci & pageMask
		cur := p[off]
		p[off] = cur + 1

		si := sumOff + ci
		pages[si>>pageShift][si&pageMask] += value
		s2i := sum2Off + ci
		pages[s2i>>pageShift][s2i&pageMask] += value2
		l2i := l2Off + r
		pages[l2i>>pageShift][l2i&pageMask] += (cur+1)*(cur+1) - cur*cur
		l1i := l1Off + r
		pages[l1i>>pageShift][l1i&pageMask] += 1

		rowBase += col
	}
}

func (s CountMinSketch) CMProcessing(key string, value float64) {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	s.cmProcessingAtPositions(pos, value)
}

func (s CountMinSketch) CMProcessingWithHashResults(key string, value float64) []int {
	pos := make([]int, s.row)
	s.position(key, pos)

	s.cmProcessingAtPositions(pos, value)

	return pos
}

func (s CountMinSketch) EstimateStringCount(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)
	return s.estimateCount(pos)
}

func (s CountMinSketch) EstimateStringCountWithHashResults(key string, pos []int) float64 {
	if len(pos) < s.row {
		var posBuf [CM_ROW_NO]int
		pos = posBuf[:s.row]
		s.position(key, pos)
	}
	return s.estimateCount(pos)
}

// estimateCount returns the min count cell across rows for the given per-row
// column positions, indexing the pages directly to avoid per-cell receiver copies.
func (s CountMinSketch) estimateCount(pos []int) float64 {
	pages := s.pages
	col := s.col
	var res float64 = math.MaxFloat64
	rowBase := 0
	for r := 0; r < s.row; r++ {
		ci := rowBase + pos[r]
		if v := pages[ci>>pageShift][ci&pageMask]; v < res {
			res = v
		}
		rowBase += col
	}
	return res
}

func (s CountMinSketch) EstimateStringSum(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	pages := s.pages
	col := s.col
	sumOff := s.n
	var res float64 = math.MaxFloat64
	bestIdx := sumOff // index of the sum cell with the smallest magnitude
	rowBase := 0
	for r := 0; r < s.row; r++ {
		idx := sumOff + rowBase + pos[r]
		if a := AbsFloat64(pages[idx>>pageShift][idx&pageMask]); a < res {
			res = a
			bestIdx = idx
		}
		rowBase += col
	}
	return pages[bestIdx>>pageShift][bestIdx&pageMask]
}

func (s CountMinSketch) EstimateStringSum2(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	pages := s.pages
	col := s.col
	sum2Off := 2 * s.n
	var res float64 = math.MaxFloat64
	rowBase := 0
	for r := 0; r < s.row; r++ {
		idx := sum2Off + rowBase + pos[r]
		if v := pages[idx>>pageShift][idx&pageMask]; v < res {
			res = v
		}
		rowBase += col
	}
	return res
}

func (s CountMinSketch) cm_l1() float64 {
	var res float64 = math.MaxFloat64
	base := 0
	for i := 0; i < s.row; i++ {
		var tmp_sum float64
		for j := 0; j < s.col; j++ {
			tmp_sum += s.at(base + j)
		}
		if res > tmp_sum {
			res = tmp_sum
		}
		base += s.col
	}
	return res
}

func (s CountMinSketch) cm_l2() float64 {
	var res float64 = math.MaxFloat64
	base := 0
	for i := 0; i < s.row; i++ {
		var tmp_sq_sum float64
		for j := 0; j < s.col; j++ {
			v := s.at(base + j)
			tmp_sq_sum += v * v
		}
		if res > tmp_sq_sum {
			res = tmp_sq_sum
		}
		base += s.col
	}
	return math.Sqrt(res)
}
