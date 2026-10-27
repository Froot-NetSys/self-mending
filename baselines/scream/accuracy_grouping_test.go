package scream

import (
	"fmt"
	"math"
	"strconv"
	"testing"
)

func TestEstimateHHPrecisionGroupingMatchesPairwise(t *testing.T) {
	for _, width := range []int{8, 32, 128} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sketch, err := NewCountMinSketch(5, width, testSeed)
			if err != nil {
				t.Fatal(err)
			}
			first := "elephant-a"
			positions := sketch.keyPositions(first)
			second := ""
			for i := 0; i < 100_000; i++ {
				candidate := "elephant-b-" + strconv.Itoa(i)
				if sketch.keyPositions(candidate)[0] == positions[0] {
					second = candidate
					break
				}
			}
			if second == "" {
				t.Fatal("could not construct a detected-HH collision")
			}
			sketch.Add(first, 1000)
			sketch.Add(second, 600)
			sketch.Add("elephant-c", 250)
			candidates := []string{first, second, "elephant-c"}
			for i := 0; i < 200; i++ {
				key := "mouse-" + strconv.Itoa(i)
				sketch.Add(key, float64(1+i%4))
				candidates = append(candidates, key)
			}
			candidates = append(candidates, first, "absent")
			for _, threshold := range []float64{0, 50, 750} {
				t.Run(fmt.Sprintf("threshold=%g", threshold), func(t *testing.T) {
					got := EstimateHHPrecision(sketch, candidates, threshold)
					want := estimateHHPrecisionPairwise(sketch, candidates, threshold)
					if math.IsNaN(got) || math.Abs(got-want) > 1e-12 {
						t.Fatalf("grouped precision = %.17g; pairwise = %.17g", got, want)
					}
				})
			}
		})
	}
}

// Keep the original pairwise scan as an independent oracle for the grouping
// optimization, including filtering, duplicates, and colliding heavy hitters.
func estimateHHPrecisionPairwise(sketch *CountMinSketch, detectedKeys []string, threshold float64) float64 {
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

	// Estimate the traffic of A: detected HHs with no other detected HH on
	// their minimum counter. Debiasing mirrors SCREAM's reference
	// implementation: (w*sum(est)-|A|*T)/(w-|A|).
	var aEstimateSum float64
	aCount := 0
	for j := range hhs {
		unaffected := true
		row := hhs[j].minRow
		for k := range hhs {
			if k != j && hhs[k].positions[row] == hhs[j].positions[row] {
				unaffected = false
				break
			}
		}
		if unaffected {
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
			for k := range hhs {
				if k != j && hhs[k].positions[row] == hhs[j].positions[row] {
					collidingHHMass += hhs[k].estimate
				}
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
