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
// width, not by expanding one in place (see Allocator and doc.go).
type CountMinSketch struct {
	rows, cols int
	seed       uint64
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
	for r := range counts {
		counts[r] = make([]float64, cols)
	}
	return &CountMinSketch{rows: rows, cols: cols, seed: seed, counts: counts}, nil
}

// Rows and Cols report the sketch's fixed dimensions (d and w in the paper).
func (s *CountMinSketch) Rows() int { return s.rows }
func (s *CountMinSketch) Cols() int { return s.cols }

// Total returns T, the running sum of every delta added so far -- the total
// traffic mass the accuracy estimator's Markov bound (§5) is computed
// against.
func (s *CountMinSketch) Total() float64 { return s.total }

// positions fills pos[:s.rows] with each row's column index for key: row i
// uses a distinct odd multiplier folded into xxhash's output, the same
// multiply-shift technique self-mending's own CMS uses to keep rows
// (near-)pairwise independent from a single string hash. pos must have
// length >= s.rows.
func (s *CountMinSketch) positions(key string, pos []int) {
	h := xxhash.Sum64String(key) ^ s.seed
	for i := 0; i < s.rows; i++ {
		rowHash := (h ^ rowSeeds[i%len(rowSeeds)]) * rowSeeds[i%len(rowSeeds)]
		pos[i] = int(rowHash>>32) % s.cols
	}
}

func (s *CountMinSketch) keyPositions(key string) []int {
	pos := make([]int, s.rows)
	s.positions(key, pos)
	return pos
}

// rowSeeds are per-row mixing constants (golden-ratio / splitmix / murmur
// finalizer-style odd constants), same rationale as self-mending's rowMul:
// distinct per-row multiplies keep rows independent instead of leaving the
// whole row pattern a linear function of one pair of hash values.
var rowSeeds = [8]uint64{
	0x9E3779B97F4A7C15,
	0xC2B2AE3D27D4EB4F,
	0x165667B19E3779F9,
	0xD6E8FEB86659FD93,
	0xFF51AFD7ED558CCD,
	0xC4CEB9FE1A85EC53,
	0x2545F4914F6CDD1D,
	0x94D049BB133111EB,
}

// Add adds delta to key's counter in every row (pass 1 for a frequency
// sketch), and folds delta into Total.
func (s *CountMinSketch) Add(key string, delta float64) {
	var posBuf [64]int
	pos := posBuf[:s.rows]
	s.positions(key, pos)
	for r, c := range pos {
		s.counts[r][c] += delta
	}
	s.total += delta
}

// Estimate returns key's classic Count-Min estimate: the minimum counter
// across rows. Always an over-approximation for non-negative deltas.
func (s *CountMinSketch) Estimate(key string) float64 {
	var posBuf [64]int
	pos := posBuf[:s.rows]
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
	var posBuf [64]int
	pos := posBuf[:s.rows]
	s.positions(key, pos)
	out := make([]float64, s.rows)
	for r, c := range pos {
		out[r] = s.counts[r][c]
	}
	return out
}
