package policy

import (
	"math"
	"testing"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

func TestRunIMC21ProvidesBatchBound(t *testing.T) {
	tr := trace.Generate(trace.GenConfig{
		Series:   []trace.SeriesSpec{{ID: "s1", NumValues: 16, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 2000, Skew: 1.2}}}},
		Duration: 2000,
		Seed:     3,
	})
	result, err := RunIMC21(tr, IMC21Config{
		WindowMS: 500, Row: 4, Col: 16, Retain: 4, HeavyHitters: 8, Delta: 0.05,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Close()

	one, ok := result.EstimatedErrorBound("s1", 0, 500)
	if !ok || one < 0 {
		t.Fatalf("single-window bound = %v, %v", one, ok)
	}
	merged, ok := result.EstimatedErrorBound("s1", 0, 2000)
	if !ok || merged < 0 {
		t.Fatalf("merged batch bound = %v, %v", merged, ok)
	}
	if _, ok := result.EstimatedErrorBound("missing", 0, 500); ok {
		t.Fatal("missing series unexpectedly has a bound")
	}
}

func TestRunIMC21RejectsDelta(t *testing.T) {
	tr := &trace.Trace{}
	for _, delta := range []float64{0, 1, -1, math.NaN()} {
		if _, err := RunIMC21(tr, IMC21Config{WindowMS: 1, Row: 1, Col: 1, Delta: delta}); err == nil {
			t.Errorf("delta %v: want invalid-delta error", delta)
		}
	}
}

func TestIMC21AndFixedSizedUseIdenticalCMSMapping(t *testing.T) {
	tr := trace.Generate(trace.GenConfig{
		Series:   []trace.SeriesSpec{{ID: "s1", NumValues: 32, IntervalMS: 3, Phases: []trace.SkewPhase{{Duration: 2000, Skew: 1.1}}}},
		Duration: 2000,
		Seed:     19,
	})
	imcResult, err := RunIMC21(tr, IMC21Config{WindowMS: 500, Row: 4, Col: 16, Retain: 4, HeavyHitters: 8, Delta: 0.05})
	if err != nil {
		t.Fatal(err)
	}
	defer imcResult.Close()
	fixedResult, err := RunFixedSized(tr, FixedSizedConfig{WindowMS: 500, Row: 4, Col: 16, Retain: 4, HeavyHitters: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer fixedResult.Close()

	values := []float64{1, 2, 7, 31}
	for _, bounds := range [][2]int64{{0, 500}, {0, 2000}, {500, 1500}} {
		imcEstimates, ok := imcResult.EstimateMany("s1", values, bounds[0], bounds[1])
		if !ok {
			t.Fatalf("IMC21 range %v not covered", bounds)
		}
		fixedEstimates, ok := fixedResult.EstimateMany("s1", values, bounds[0], bounds[1])
		if !ok {
			t.Fatalf("fixed range %v not covered", bounds)
		}
		for _, value := range values {
			if imcEstimates[value] != fixedEstimates[value] {
				t.Errorf("range %v value %v: IMC21=%v fixed=%v", bounds, value, imcEstimates[value], fixedEstimates[value])
			}
		}
	}
}
