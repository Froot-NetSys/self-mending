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
// EstimateHHPrecision below implements the further "multiple detected items"
// refinement of Equation 5 using a window's complete detected set.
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
		// A vacuous Markov bound for one row contributes probability 1 to
		// the product; it does not erase useful independent bounds from the
		// other rows.
		product *= math.Min(1, math.Max(0, ratio))
	}
	return clampProbability(1 - product)
}

// EstimateHHPrecision implements SCREAM's single-switch heavy-hitter
// precision estimator from Section 5, Equation 5. detectedKeys must contain
// the complete candidate set reported for the just-closed window; candidates
// whose CMS estimate does not exceed threshold are ignored.
//
// For each detected heavy hitter j and row i, B_i,j is reconstructed from the
// candidates that hash to j's counter. Their estimates are subtracted from
// that counter. The Markov numerator removes the estimated mass of detected
// heavy hitters whose minimum counter is unaffected by another detected HH
// (the paper's set A). As in the authors' implementation, that mass is
// debiased for average collision traffic before it is removed from T.
func EstimateHHPrecision(sketch *CountMinSketch, detectedKeys []string, threshold float64) float64 {
	if sketch == nil {
		return 0
	}
	if len(detectedKeys) == 0 {
		return 1
	}

	type detectedHH struct {
		key       string
		estimate  float64
		rows      []float64
		positions []int
		minRow    int
	}
	hhs := make([]detectedHH, 0, len(detectedKeys))
	seen := make(map[string]struct{}, len(detectedKeys))
	for _, key := range detectedKeys {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		rowCounts := sketch.RowEstimates(key)
		estimate := rowCounts[0]
		minRow := 0
		for row := 1; row < len(rowCounts); row++ {
			if rowCounts[row] < estimate {
				estimate, minRow = rowCounts[row], row
			}
		}
		if estimate <= threshold {
			continue
		}
		hhs = append(hhs, detectedHH{
			key: key, estimate: estimate, rows: rowCounts,
			positions: sketch.keyPositions(key), minRow: minRow,
		})
	}
	if len(hhs) == 0 {
		return 1
	}
	type counterGroup struct {
		count       int
		estimateSum float64
	}
	groups := make([]map[int]counterGroup, len(hhs[0].rows))
	for row := range groups {
		groups[row] = make(map[int]counterGroup)
	}
	for _, hh := range hhs {
		for row, position := range hh.positions {
			group := groups[row][position]
			group.count++
			group.estimateSum += hh.estimate
			groups[row][position] = group
		}
	}

	// Estimate the traffic of A: detected HHs with no other detected HH on
	// their minimum counter. Debiasing mirrors SCREAM's reference
	// implementation: (w*sum(est)-|A|*T)/(w-|A|).
	var aEstimateSum float64
	aCount := 0
	for j := range hhs {
		row := hhs[j].minRow
		if groups[row][hhs[j].positions[row]].count == 1 {
			aEstimateSum += hhs[j].estimate
			aCount++
		}
	}
	aMass := 0.0
	if aCount > 0 && aCount < sketch.cols {
		aMass = (float64(sketch.cols)*aEstimateSum - float64(aCount)*sketch.total) /
			float64(sketch.cols-aCount)
		aMass = math.Max(0, math.Min(sketch.total, aMass))
	}
	smallItemMass := math.Max(0, sketch.total-aMass)

	perItem := make([]float64, 0, len(hhs))
	for j := range hhs {
		product := 1.0
		for row, counter := range hhs[j].rows {
			collidingHHMass := 0.0
			group := groups[row][hhs[j].positions[row]]
			if group.count > 1 {
				collidingHHMass = group.estimateSum - hhs[j].estimate
			}
			margin := counter - collidingHHMass - threshold
			if margin <= 0 {
				// This row is vacuous after removing detected-HH mass. Other
				// independent rows can still provide a useful bound.
				continue
			}
			ratio := smallItemMass / (float64(sketch.cols) * margin)
			product *= math.Min(1, math.Max(0, ratio))
		}
		perItem = append(perItem, clampProbability(1-product))
	}
	return TaskPrecision(perItem)
}

// TaskPrecision aggregates per-item precision estimates into the task-level
// metric SCREAM's sizing policy consumes: the average probability that a
// detected item is a true positive (paper §6's "precision" metric, and
// what Figure 3a plots as "estimated precision" per task). An empty
// detected set has no false positives and returns 1, matching the authors'
// reference implementation.
func TaskPrecision(perItem []float64) float64 {
	if len(perItem) == 0 {
		return 1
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
