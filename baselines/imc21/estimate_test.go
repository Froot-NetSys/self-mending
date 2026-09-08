package imc21

import (
	"math"
	"testing"
)

func TestErrorBoundUsesPaperRank(t *testing.T) {
	sketch, _ := NewCountMinSketch(2, 4, 1)
	sketch.counts[0] = []float64{3, 9, 1, 7}
	got, err := ErrorBound(sketch, 0.25) // p=sqrt(.25)=.5; ceil(4p)=2
	if err != nil {
		t.Fatal(err)
	}
	if got != 7 {
		t.Fatalf("ErrorBound = %v, want second-largest counter 7", got)
	}
}

func TestBatchErrorBoundMergesCountersBeforeFractile(t *testing.T) {
	a, _ := NewCountMinSketch(1, 4, 7)
	b, _ := NewCountMinSketch(1, 4, 7)
	a.counts[0] = []float64{10, 9, 0, 0}
	b.counts[0] = []float64{0, 0, 10, 9}
	got, err := BatchErrorBound([]*CountMinSketch{a, b}, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if got != 10 {
		t.Fatalf("BatchErrorBound = %v, want 10", got)
	}
}

func TestBatchEstimateMatchesCombinedStream(t *testing.T) {
	a, _ := NewCountMinSketch(4, 32, 9)
	b, _ := NewCountMinSketch(4, 32, 9)
	combined, _ := NewCountMinSketch(4, 32, 9)
	for _, item := range []struct {
		sketch *CountMinSketch
		key    string
		delta  float64
	}{{a, "x", 2}, {a, "y", 3}, {b, "x", 5}, {b, "z", 4}} {
		item.sketch.Add(item.key, item.delta)
		combined.Add(item.key, item.delta)
	}
	for _, key := range []string{"x", "y", "missing"} {
		got, err := BatchEstimate([]*CountMinSketch{a, b}, key)
		if err != nil {
			t.Fatal(err)
		}
		if got != combined.Estimate(key) {
			t.Errorf("BatchEstimate(%q) = %v, combined = %v", key, got, combined.Estimate(key))
		}
	}
}

func TestErrorBoundRejectsInvalidInput(t *testing.T) {
	a, _ := NewCountMinSketch(2, 4, 1)
	b, _ := NewCountMinSketch(2, 5, 1)
	for _, delta := range []float64{0, 1, -1, math.NaN()} {
		if _, err := ErrorBound(a, delta); err == nil {
			t.Errorf("delta %v: want error", delta)
		}
	}
	if _, err := BatchErrorBound([]*CountMinSketch{a, b}, 0.05); err == nil {
		t.Error("incompatible sketches: want error")
	}
	if _, err := BatchErrorBound(nil, 0.05); err == nil {
		t.Error("empty batch: want error")
	}
}
