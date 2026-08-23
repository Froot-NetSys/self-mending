package scream

import "math"

// EstimatePrecisionNaive is SCREAM's "strawman" heavy-hitter accuracy bound
// (paper §5, Equation 3): the probability that a detected item's real count
// exceeds the task's threshold θ, derived from Markov's inequality on the
// sketch's own collision error, and the fact that Count-Min takes the
// minimum of d independent hash functions (so the estimate is wrong only if
// ALL d rows collided badly):
//
//	P(c_real > θ) > 1 - (T / (w·(c_est - θ)))^d
//
// where total is the sketch's total inserted mass (CountMinSketch.Total),
// width is its column count (CountMinSketch.Cols), rows is its row count,
// and estimate is the item's combined (min) estimate (CountMinSketch.
// Estimate). The paper's own Figure 9 shows this estimate is "far from the
// actual precision" under skewed traffic; EstimatePrecisionPerRow is its
// stated fix. This is kept only because it names the baseline the paper
// itself compares that refinement against.
//
// Returns a probability clamped to [0,1]. estimate <= threshold means the
// item was never really detected above threshold; that returns 0.
func EstimatePrecisionNaive(total, width float64, rows int, estimate, threshold float64) float64 {
	if estimate <= threshold {
		return 0
	}
	ratio := total / (width * (estimate - threshold))
	return clampProbability(1 - math.Pow(ratio, float64(rows)))
}

// EstimatePrecisionPerRow is SCREAM's refined heavy-hitter accuracy bound
// (paper §5, Equation 4): like EstimatePrecisionNaive, but treats each row's
// collision separately, using that row's own counter value instead of the
// single combined (min) estimate -- the paper's stated first improvement
// over the strawman, and the one that makes the estimate track real
// precision under skewed traffic (its Figure 9 "SCREAM" curve). This
// package does not implement the further "multiple detected items"
// refinement of Equation 5, which additionally subtracts the traffic
// already attributed to OTHER detected heavy hitters colliding on the same
// counter -- that needs a task to track its whole detected set and their
// pairwise collisions; see doc.go for what that leaves on the table.
//
//	P(c_real > θ) > 1 - Π_{i=1}^{d} T / (w·(c_{i,j}^est - θ))
//
// rowEstimates is the item's per-row counter values (CountMinSketch.
// RowEstimates), one per hash row.
func EstimatePrecisionPerRow(total, width float64, rowEstimates []float64, threshold float64) float64 {
	product := 1.0
	for _, c := range rowEstimates {
		if c <= threshold {
			// This row's own counter cannot support "real > threshold" at
			// all -- the Markov ratio below would be undefined or trivial
			// (>= 1). The bound's logic requires EVERY row to independently
			// support the claim, so one failing row already falsifies it.
			return 0
		}
		ratio := total / (width * (c - threshold))
		if ratio > 1 {
			// Markov's inequality is only informative for ratio <= 1; above
			// that the bound is vacuous (no confidence from this row).
			return 0
		}
		product *= ratio
	}
	return clampProbability(1 - product)
}

// TaskPrecision aggregates per-item precision estimates into the task-level
// metric SCREAM's allocator consumes: the average probability that a
// detected item is a true positive (paper §6's "precision" metric, and
// what Figure 3a plots as "estimated precision" per task). An empty
// detected set has no signal and returns 0 -- a task that has detected
// nothing yet is conservatively treated as not meeting its bound, so the
// allocator starts it as "poor" rather than assuming it's fine.
func TaskPrecision(perItem []float64) float64 {
	if len(perItem) == 0 {
		return 0
	}
	var sum float64
	for _, p := range perItem {
		sum += p
	}
	return sum / float64(len(perItem))
}

func clampProbability(p float64) float64 {
	switch {
	case p < 0:
		return 0
	case p > 1:
		return 1
	default:
		return p
	}
}
