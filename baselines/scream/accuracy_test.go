package scream

import "testing"

func TestClampProbability(t *testing.T) {
	cases := []struct {
		in, want float64
	}{
		{-1, 0},
		{0, 0},
		{0.5, 0.5},
		{1, 1},
		{2, 1},
	}
	for _, c := range cases {
		if got := clampProbability(c.in); got != c.want {
			t.Errorf("clampProbability(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestEstimatePrecisionNaiveBelowThreshold(t *testing.T) {
	if got := EstimatePrecisionNaive(100, 16, 4, 5, 10); got != 0 {
		t.Errorf("estimate <= threshold: got %v, want 0", got)
	}
}

func TestEstimatePrecisionNaiveHighConfidenceWhenLightlyLoaded(t *testing.T) {
	// Small T relative to w*(estimate-threshold): the Markov ratio is tiny,
	// so precision should be close to 1.
	got := EstimatePrecisionNaive(10 /*T*/, 1000 /*w*/, 4 /*d*/, 100 /*est*/, 10 /*threshold*/)
	if got < 0.99 {
		t.Errorf("lightly loaded sketch: got %v, want close to 1", got)
	}
}

func TestEstimatePrecisionNaiveLowConfidenceWhenHeavilyLoaded(t *testing.T) {
	// Large T relative to w*(estimate-threshold): the ratio approaches or
	// exceeds 1, so precision should clamp toward 0.
	got := EstimatePrecisionNaive(100000 /*T*/, 8 /*w*/, 2 /*d*/, 11 /*est*/, 10 /*threshold*/)
	if got != 0 {
		t.Errorf("heavily loaded sketch: got %v, want 0 (vacuous bound)", got)
	}
}

func TestEstimatePrecisionNaiveMonotonicInRows(t *testing.T) {
	// More independent hash rows should only increase (or hold) the
	// estimated precision for the same load, since ALL rows must collide
	// badly for the CMS estimate to be wrong.
	p2 := EstimatePrecisionNaive(500, 50, 2, 30, 10)
	p4 := EstimatePrecisionNaive(500, 50, 4, 30, 10)
	if p4 < p2 {
		t.Errorf("precision with more rows (%v) < precision with fewer rows (%v)", p4, p2)
	}
}

func TestEstimatePrecisionPerRowMatchesNaiveWhenRowsEqual(t *testing.T) {
	// When every row's own counter equals the combined estimate (no
	// heterogeneity across rows), the per-row bound (Eq. 4) reduces to
	// exactly the naive bound (Eq. 3): both are the same product of equal
	// per-row ratios.
	total, width, threshold := 100.0, 16.0, 5.0
	estimate := 30.0
	rows := []float64{estimate, estimate, estimate, estimate}
	naive := EstimatePrecisionNaive(total, width, len(rows), estimate, threshold)
	perRow := EstimatePrecisionPerRow(total, width, rows, threshold)
	if diff := naive - perRow; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("EstimatePrecisionNaive = %v, EstimatePrecisionPerRow = %v, want equal when all rows match", naive, perRow)
	}
}

func TestEstimatePrecisionPerRowTighterThanNaiveWhenSkewed(t *testing.T) {
	// One row far above threshold (little collision) and others closer to
	// it: the combined (min) estimate is dragged down toward the closest
	// row, so the naive bound (which only sees that single min value) must
	// be no better than the per-row bound, which can see the better rows
	// too. This is the paper's own claim (§5, Figure 9) that separating
	// per-row error tightens (increases) the estimate under skew.
	total, width, threshold := 1000.0, 20.0, 10.0
	rows := []float64{11, 12, 13, 200} // min = 11, the "combined estimate"
	naive := EstimatePrecisionNaive(total, width, len(rows), 11, threshold)
	perRow := EstimatePrecisionPerRow(total, width, rows, threshold)
	if perRow < naive {
		t.Errorf("EstimatePrecisionPerRow = %v, want >= EstimatePrecisionNaive = %v under row skew", perRow, naive)
	}
}

func TestEstimatePrecisionPerRowAnyFailingRowZeroesTheBound(t *testing.T) {
	rows := []float64{50, 50, 50, 5} // last row doesn't even clear threshold
	got := EstimatePrecisionPerRow(100, 10, rows, 10)
	if got != 0 {
		t.Errorf("got %v, want 0 when any row fails to exceed threshold", got)
	}
}

func TestEstimatePrecisionPerRowVacuousRowKeepsOtherEvidence(t *testing.T) {
	// The first row's Markov ratio is 2 and therefore contributes the vacuous
	// factor 1. The other two independent rows remain highly informative.
	got := EstimatePrecisionPerRow(20, 10, []float64{1, 100, 100}, 0)
	want := 1 - 1.0*0.02*0.02
	if diff := got - want; diff > 1e-12 || diff < -1e-12 {
		t.Fatalf("mixed vacuous/informative rows = %v, want %v", got, want)
	}
}

func TestTaskPrecision(t *testing.T) {
	if got := TaskPrecision(nil); got != 1 {
		t.Errorf("TaskPrecision(nil) = %v, want 1", got)
	}
	if got := TaskPrecision([]float64{1, 0.5, 0}); got != 0.5 {
		t.Errorf("TaskPrecision = %v, want 0.5", got)
	}
}

func TestEstimateHHPrecisionNoDetectionsIsPerfectPrecision(t *testing.T) {
	s, _ := NewCountMinSketch(3, 128, testSeed)
	if got := EstimateHHPrecision(s, nil, 50); got != 1 {
		t.Fatalf("no-detection precision = %v, want 1", got)
	}
}

func TestEstimateHHPrecisionEquation5RemovesDetectedHHMass(t *testing.T) {
	s, err := NewCountMinSketch(3, 256, testSeed)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		s.Add("elephant-a", 1)
		s.Add("elephant-b", 1)
	}
	for i := 0; i < 10; i++ {
		s.Add("mouse", 1)
	}

	eq4 := TaskPrecision([]float64{
		EstimatePrecisionPerRow(s.Total(), float64(s.Cols()), s.RowEstimates("elephant-a"), 50),
		EstimatePrecisionPerRow(s.Total(), float64(s.Cols()), s.RowEstimates("elephant-b"), 50),
	})
	eq5 := EstimateHHPrecision(s, []string{"elephant-a", "elephant-b"}, 50)
	if eq5 <= eq4 {
		t.Fatalf("Equation 5 precision = %v, want > Equation 4 precision = %v after removing detected-HH mass", eq5, eq4)
	}
}

func TestEstimateHHPrecisionFiltersAndDeduplicatesCandidates(t *testing.T) {
	s, _ := NewCountMinSketch(3, 128, testSeed)
	for i := 0; i < 100; i++ {
		s.Add("elephant", 1)
	}
	s.Add("mouse", 1)
	want := EstimateHHPrecision(s, []string{"elephant"}, 50)
	got := EstimateHHPrecision(s, []string{"mouse", "elephant", "elephant"}, 50)
	if got != want {
		t.Fatalf("filtered/deduplicated precision = %v, want %v", got, want)
	}
}
