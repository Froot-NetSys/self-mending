package imc21

import (
	"errors"
	"math"

	"github.com/cespare/xxhash/v2"
)

// CountMinSketch is a standard fixed-size Count-Min Sketch. It is kept inside
// this baseline so experiments do not depend on Self-MeNDing's split or
// expandable sketch implementation.
type CountMinSketch struct {
	rows, cols int
	seed       uint64
	rowSeeds   []uint64
	counts     [][]float64
}

// NewCountMinSketch creates a rows-by-cols sketch.
func NewCountMinSketch(rows, cols int, seed uint64) (*CountMinSketch, error) {
	if rows <= 0 || cols <= 0 {
		return nil, errors.New("imc21: rows and cols must be positive")
	}
	counts := make([][]float64, rows)
	rowSeeds := make([]uint64, rows)
	for row := range counts {
		counts[row] = make([]float64, cols)
		rowSeeds[row] = splitMix64(seed + uint64(row+1)*0x9e3779b97f4a7c15)
	}
	return &CountMinSketch{rows: rows, cols: cols, seed: seed, rowSeeds: rowSeeds, counts: counts}, nil
}

func (s *CountMinSketch) Rows() int { return s.rows }
func (s *CountMinSketch) Cols() int { return s.cols }

func (s *CountMinSketch) positions(key string, positions []int) {
	for row := 0; row < s.rows; row++ {
		h := xxhash.NewWithSeed(s.rowSeeds[row])
		_, _ = h.WriteString(key)
		positions[row] = int(h.Sum64() % uint64(s.cols))
	}
}

// Add adds a finite non-negative weight to key.
func (s *CountMinSketch) Add(key string, delta float64) {
	if delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		panic("imc21: CountMinSketch.Add requires a finite, non-negative delta")
	}
	positions := make([]int, s.rows)
	s.positions(key, positions)
	for row, col := range positions {
		s.counts[row][col] += delta
	}
}

// Estimate returns the minimum hashed counter across all rows.
func (s *CountMinSketch) Estimate(key string) float64 {
	positions := make([]int, s.rows)
	s.positions(key, positions)
	minimum := math.MaxFloat64
	for row, col := range positions {
		if value := s.counts[row][col]; value < minimum {
			minimum = value
		}
	}
	return minimum
}

// RowEstimates returns the individual hashed counters for key. It is useful
// when point estimates are merged across compatible batch windows.
func (s *CountMinSketch) RowEstimates(key string) []float64 {
	positions := make([]int, s.rows)
	s.positions(key, positions)
	out := make([]float64, s.rows)
	for row, col := range positions {
		out[row] = s.counts[row][col]
	}
	return out
}

func compatible(sketches []*CountMinSketch) bool {
	if len(sketches) == 0 || sketches[0] == nil {
		return false
	}
	first := sketches[0]
	for _, sketch := range sketches[1:] {
		if sketch == nil || sketch.rows != first.rows || sketch.cols != first.cols || sketch.seed != first.seed {
			return false
		}
	}
	return true
}

func splitMix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}
