package self_mending

import (
	"errors"
	"hash"
	"hash/fnv"
	"math"

	"github.com/twmb/murmur3"
)

type CountMinSketch struct {
	row      int
	col      int
	seed1    []uint32
	count    [][]float64
	sum      [][]float64
	sum2     [][]float64
	l1       []float64
	l2       []float64
	hasher   hash.Hash64
	min_time int64
	max_time int64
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

	s = CountMinSketch{
		row:    row,
		col:    col,
		hasher: fnv.New64(),
	}

	s.count = farr2Pool.Get()
	s.sum = farr2Pool.Get()
	s.sum2 = farr2Pool.Get()
	s.l1 = farrPool.Get()
	s.l2 = farrPool.Get()

	for r := 0; r < row; r++ {
		s.count[r] = make([]float64, col)
		s.sum[r] = make([]float64, col)
		s.sum2[r] = make([]float64, col)
		for c := 0; c < col; c++ {
			s.count[r][c] = 0
			s.sum[r][c] = 0
			s.sum2[r][c] = 0
		}
		s.l1[r] = 0
		s.l2[r] = 0
	}

	s.seed1 = make([]uint32, row)
	for r := 0; r < row; r++ {
		s.seed1[r] = seed1[r]
	}
	/*
		rand.Seed(time.Now().UnixNano())
		for r := 0; r < row; r++ {
			s.seed1[r] = rand.Uint32()
		}
	*/

	return s, nil
}

func (s CountMinSketch) FreeCountSketch() error {
	farr2Pool.Put(s.count)
	farr2Pool.Put(s.sum)
	farr2Pool.Put(s.sum2)
	farrPool.Put(s.l1)
	farrPool.Put(s.l2)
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
	for r := 0; r < s.row; r++ {
		c := pos[r]
		curCount := s.count[r][c]

		s.count[r][c] += 1
		s.sum[r][c] += value
		s.sum2[r][c] += value * value
		s.l2[r] += s.count[r][c]*s.count[r][c] - curCount*curCount
		s.l1[r] += s.count[r][c] - curCount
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
	var res float64 = math.MaxFloat64
	for r, c := range pos {
		if res > s.count[r][c] {
			res = s.count[r][c]
		}
	}
	return res
}

func (s CountMinSketch) EstimateStringCountWithHashResults(key string, pos []int) float64 {
	if len(pos) < s.row {
		var posBuf [CM_ROW_NO]int
		pos = posBuf[:s.row]
		s.position(key, pos)
	}

	var res float64 = math.MaxFloat64
	for r := 0; r < s.row; r++ {
		c := pos[r]
		if res > s.count[r][c] {
			res = s.count[r][c]
		}
	}
	return res
}

func (s CountMinSketch) EstimateStringSum(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)
	idx := 0
	var res float64 = math.MaxFloat64
	for r, c := range pos {
		if res > AbsFloat64(s.sum[r][c]) {
			res = AbsFloat64(s.sum[r][c])
			idx = r
		}
	}
	return s.sum[idx][pos[idx]]
}

func (s CountMinSketch) EstimateStringSum2(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)
	var res float64 = math.MaxFloat64
	for r, c := range pos {
		if res > s.sum2[r][c] {
			res = s.sum2[r][c]
		}
	}
	return res
}

func (s CountMinSketch) cm_l1() float64 {
	var res float64 = math.MaxFloat64
	var tmp_sum float64
	for i := 0; i < s.row; i++ {
		tmp_sum = 0
		for j := 0; j < s.col; j++ {
			tmp_sum += s.count[i][j]
		}
		if res > tmp_sum {
			res = tmp_sum
		}
	}

	return res
}

func (s CountMinSketch) cm_l2() float64 {
	var res float64 = math.MaxFloat64
	var tmp_sq_sum float64
	for i := 0; i < s.row; i++ {
		tmp_sq_sum = 0
		for j := 0; j < s.col; j++ {
			tmp_sq_sum += s.count[i][j] * s.count[i][j]
		}
		if res > tmp_sq_sum {
			res = tmp_sq_sum
		}
	}

	return math.Sqrt(res)
}
