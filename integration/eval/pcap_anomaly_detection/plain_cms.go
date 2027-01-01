package pcapanomaly

import (
	"fmt"
	"math"
	"sort"

	"github.com/cespare/xxhash/v2"
)

// plainCMS is the shared non-expandable CMS used by fixed, IMC21, and the
// IMC21 hybrid. Its base hash and row mixers intentionally match
// self-mending's CMS; only self-mending's required split routing differs.
type plainCMS struct {
	rows, cols int
	seed       uint64
	counters   []float64
}

var sharedRowMixers = [...]uint64{
	0x9E3779B97F4A7C15,
	0xC2B2AE3D27D4EB4F,
	0x165667B19E3779F9,
	0xD6E8FEB86659FD93,
	0xFF51AFD7ED558CCD,
}

func newPlainCMS(rows, cols int, seed uint64) (*plainCMS, error) {
	if rows <= 0 || rows > len(sharedRowMixers) || cols <= 0 {
		return nil, fmt.Errorf("plain CMS requires 1..%d rows and a positive width", len(sharedRowMixers))
	}
	return &plainCMS{rows: rows, cols: cols, seed: seed, counters: make([]float64, rows*cols)}, nil
}

func (s *plainCMS) positions(key string, out []int) {
	h := xxhash.Sum64String(key) ^ s.seed
	for row := 0; row < s.rows; row++ {
		rowHash := (h ^ sharedRowMixers[row]) * sharedRowMixers[row]
		out[row] = int((rowHash >> 32) % uint64(s.cols))
	}
}

func (s *plainCMS) add(key string, delta float64) {
	var positions [len(sharedRowMixers)]int
	s.positions(key, positions[:s.rows])
	for row := 0; row < s.rows; row++ {
		s.counters[row*s.cols+positions[row]] += delta
	}
}

func (s *plainCMS) estimate(key string) float64 {
	var positions [len(sharedRowMixers)]int
	s.positions(key, positions[:s.rows])
	minimum := math.MaxFloat64
	for row := 0; row < s.rows; row++ {
		if value := s.counters[row*s.cols+positions[row]]; value < minimum {
			minimum = value
		}
	}
	return minimum
}

// imc21ErrorBound implements Chen et al. IMC 2021 Algorithm 1 over the first
// row of this batch CMS. Delta is the posterior failure probability.
func (s *plainCMS) imc21ErrorBound(delta float64) (float64, error) {
	if delta <= 0 || delta >= 1 || math.IsNaN(delta) {
		return 0, fmt.Errorf("IMC21 delta must be in (0,1)")
	}
	row := append([]float64(nil), s.counters[:s.cols]...)
	sort.Sort(sort.Reverse(sort.Float64Slice(row)))
	rank := int(math.Ceil(float64(s.cols) * math.Pow(delta, 1/float64(s.rows))))
	if rank < 1 {
		rank = 1
	} else if rank > s.cols {
		rank = s.cols
	}
	return row[rank-1], nil
}
