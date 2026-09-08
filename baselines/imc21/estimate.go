package imc21

import (
	"errors"
	"math"
	"sort"
)

// ErrorBound applies Algorithm 1 from the IMC 2021 paper to one completed
// sketch. Delta is the failure probability, so the returned additive error
// bound has confidence 1-delta.
func ErrorBound(sketch *CountMinSketch, delta float64) (float64, error) {
	return BatchErrorBound([]*CountMinSketch{sketch}, delta)
}

// BatchErrorBound applies Algorithm 1 to the counter-wise sum of compatible
// sketches. This is equivalent to first merging fixed-size CMS windows and
// then running the posterior estimator, while avoiding a full merged matrix.
func BatchErrorBound(sketches []*CountMinSketch, delta float64) (float64, error) {
	if !compatible(sketches) {
		return 0, errors.New("imc21: sketches must be non-empty and have identical dimensions and seed")
	}
	if delta <= 0 || delta >= 1 || math.IsNaN(delta) {
		return 0, errors.New("imc21: delta must be in (0,1)")
	}

	first := sketches[0]
	row := make([]float64, first.cols)
	for _, sketch := range sketches {
		for col, value := range sketch.counts[0] {
			row[col] += value
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(row)))

	// Algorithm 1 uses one-based A[ceil(w * delta^(1/r))]. Clamp only to
	// protect floating-point round-off at the endpoints.
	rank := int(math.Ceil(float64(first.cols) * math.Pow(delta, 1/float64(first.rows))))
	if rank < 1 {
		rank = 1
	} else if rank > first.cols {
		rank = first.cols
	}
	return row[rank-1], nil
}

// BatchEstimate returns key's Count-Min estimate after counter-wise merging
// compatible sketches.
func BatchEstimate(sketches []*CountMinSketch, key string) (float64, error) {
	if !compatible(sketches) {
		return 0, errors.New("imc21: sketches must be non-empty and have identical dimensions and seed")
	}
	rowTotals := make([]float64, sketches[0].rows)
	for _, sketch := range sketches {
		for row, value := range sketch.RowEstimates(key) {
			rowTotals[row] += value
		}
	}
	minimum := math.MaxFloat64
	for _, value := range rowTotals {
		if value < minimum {
			minimum = value
		}
	}
	return minimum, nil
}
