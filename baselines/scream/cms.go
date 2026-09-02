package scream

import (
	"errors"
	"math"

	"github.com/cespare/xxhash/v2"
)

// CountMinSketch is a standard Count-Min Sketch (paper §2): a d-row by
// w-column array of counters, updated and queried through d pairwise-
// independent hash functions. Unlike self-mending's own CountMinSketch (the
// repo root's cms.go), this one is fixed-size for its whole lifetime --
// SCREAM resizes a task by building a fresh sketch at the newly-allocated
// width, not by expanding one in place (see WindowedSeries and doc.go).
type CountMinSketch struct {
	rows, cols int
	seed       uint64
	rowSeeds   []uint64
	counts     [][]float64 // rows x cols, row-major

	// total is the running sum of every delta ever added (Σ of packet
	// sizes / insertion weights), i.e. T in the paper's accuracy-estimator
	// equations (§5). Tracked here because the estimator needs it and it
	// costs nothing extra to maintain on Add.
	total float64
}

// NewCountMinSketch builds a sketch with the given row/column counts and hash
// seed. rows and cols must be positive.
func NewCountMinSketch(rows, cols int, seed uint64) (*CountMinSketch, error) {
	if rows <= 0 || cols <= 0 {
		return nil, errors.New("scream: NewCountMinSketch: rows and cols must be positive")
	}
	counts := make([][]float64, rows)
	rowSeeds := make([]uint64, rows)
	for r := range counts {
		counts[r] = make([]float64, cols)
		rowSeeds[r] = splitMix64(seed + uint64(r+1)*0x9e3779b97f4a7c15)
	}
	return &CountMinSketch{rows: rows, cols: cols, seed: seed, rowSeeds: rowSeeds, counts: counts}, nil
}

// Rows and Cols report the sketch's fixed dimensions (d and w in the paper).
func (s *CountMinSketch) Rows() int { return s.rows }
func (s *CountMinSketch) Cols() int { return s.cols }

// Total returns T, the running sum of every delta added so far -- the total
// traffic mass the accuracy estimator's Markov bound (§5) is computed
// against.
func (s *CountMinSketch) Total() float64 { return s.total }

// positions fills pos[:s.rows] with each row's column index for key. Each row
// hashes the key with a distinct seed instead of deriving every position from
// one digest. This matches the independent-row assumption used by SCREAM's
// product bounds. pos must have length >= s.rows.
func (s *CountMinSketch) positions(key string, pos []int) {
	for i := 0; i < s.rows; i++ {
		h := xxhash.NewWithSeed(s.rowSeeds[i])
		_, _ = h.WriteString(key)
		pos[i] = int(h.Sum64() % uint64(s.cols))
	}
}

func (s *CountMinSketch) keyPositions(key string) []int {
	pos := make([]int, s.rows)
	s.positions(key, pos)
	return pos
}

func splitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// Add adds a finite, non-negative delta to key's counter in every row (pass 1
// for a frequency sketch), and folds delta into Total. It panics for invalid
// traffic mass because Count-Min's over-approximation and SCREAM's Markov
// bounds do not hold for negative or non-finite updates.
func (s *CountMinSketch) Add(key string, delta float64) {
	if delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		panic("scream: CountMinSketch.Add requires a finite, non-negative delta")
	}
	s.addAndEstimate(key, delta)
}

func (s *CountMinSketch) addAndEstimate(key string, delta float64) float64 {
	pos := make([]int, s.rows)
	s.positions(key, pos)
	for r, c := range pos {
		s.counts[r][c] += delta
	}
	s.total += delta
	return s.estimateAt(pos)
}

// Estimate returns key's classic Count-Min estimate: the minimum counter
// across rows. Always an over-approximation for non-negative deltas.
func (s *CountMinSketch) Estimate(key string) float64 {
	pos := make([]int, s.rows)
	s.positions(key, pos)
	return s.estimateAt(pos)
}

func (s *CountMinSketch) estimateAt(pos []int) float64 {
	min := math.MaxFloat64
	for r, c := range pos {
		if v := s.counts[r][c]; v < min {
			min = v
		}
	}
	return min
}

// RowEstimates returns key's individual per-row counter values (length =
// Rows()), not reduced to the combined minimum -- what the per-row accuracy
// bound (Equation 4) needs, since it treats each row's collision separately
// instead of only trusting the row that happened to win the min.
func (s *CountMinSketch) RowEstimates(key string) []float64 {
	pos := make([]int, s.rows)
	s.positions(key, pos)
	out := make([]float64, s.rows)
	for r, c := range pos {
		out[r] = s.counts[r][c]
	}
	return out
}
