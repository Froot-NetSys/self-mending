package policy

import (
	"testing"

	"github.com/froot-netsys/self-mending/baselines/scream"
)

func TestRunFixedSizedUsesPlainCMSAndMergesRows(t *testing.T) {
	tr := smallTrace(t)
	res, err := RunFixedSized(tr, FixedSizedConfig{
		WindowMS: 500, Row: 4, Col: 64, Retain: 12, HeavyHitters: 8,
	})
	if err != nil {
		t.Fatalf("RunFixedSized: %v", err)
	}
	defer res.Close()

	truth := tr.TrueCounts("s1", 0, 5000)
	values := make([]float64, 0, len(truth))
	for value := range truth {
		values = append(values, value)
	}
	estimates, ok := res.EstimateMany("s1", values, 0, 5000)
	if !ok {
		t.Fatal("EstimateMany: want covered range")
	}
	for value, count := range truth {
		if estimates[value] < float64(count) {
			t.Errorf("Estimate(%v) = %v, want >= %d", value, estimates[value], count)
		}
	}

	mean, peak := res.Memory()
	// 10 windows, one series, four rows, width 64. Mean live window count
	// over the creation checkpoints is 5.5; peak live window count is 10.
	if mean != 4*64*5.5 || peak != 4*64*10 {
		t.Errorf("Memory() = (%v, %v), want (%v, %v)", mean, peak, 4*64*5.5, 4*64*10)
	}
	if got := res.MemoryInRange("s1", 0, 500); got != 4*64 {
		t.Errorf("one-window MemoryInRange() = %v, want %v", got, 4*64)
	}
	if got := res.MemoryInRange("s1", 0, 2000); got != 4*64*4 {
		t.Errorf("four-window MemoryInRange() = %v, want %v", got, 4*64*4)
	}
	if top, ok := res.TopK("s1", 3, 0, 5000); !ok || len(top) != 3 {
		t.Errorf("TopK() = (%v, %v), want three heap-discovered candidates", top, ok)
	}
}

func TestRunFixedSizedHonorsRetention(t *testing.T) {
	tr := smallTrace(t)
	res, err := RunFixedSized(tr, FixedSizedConfig{
		WindowMS: 500, Row: 4, Col: 8, Retain: 1, HeavyHitters: 8,
	})
	if err != nil {
		t.Fatalf("RunFixedSized: %v", err)
	}
	defer res.Close()
	if _, ok := res.Estimate("s1", 0, 0, 500); ok {
		t.Error("evicted range should be uncovered")
	}
	if _, ok := res.Estimate("s1", 0, 4500, 5000); !ok {
		t.Error("last retained window should be covered")
	}
}

func TestFixedSizedAndFixedWidthScreamUseIdenticalHashMapping(t *testing.T) {
	tr := smallTrace(t)
	fixed, err := RunFixedSized(tr, FixedSizedConfig{
		WindowMS: 500, Row: 4, Col: 64, Retain: 12, HeavyHitters: 8,
	})
	if err != nil {
		t.Fatalf("RunFixedSized: %v", err)
	}
	defer fixed.Close()
	screamResult, err := RunScream(tr, ScreamConfig{
		WindowMS: 500, Row: 4, InitialWidth: 64, K: 3, HHThreshold: 10,
		Policy: scream.WindowPolicyConfig{
			MinWidth: 64, MaxWidth: 64, AccuracyLow: 0.5,
			AccuracyHigh: 0.8, InitialStep: 1,
		},
	}, nil)
	if err != nil {
		t.Fatalf("RunScream: %v", err)
	}
	defer screamResult.Close()

	values := make([]float64, 0, 8)
	for value := 0; value < 8; value++ {
		values = append(values, float64(value))
	}
	for _, bounds := range [][2]int64{{0, 500}, {0, 2000}, {1500, 5000}} {
		fixedEstimates, ok := fixed.EstimateMany("s1", values, bounds[0], bounds[1])
		if !ok {
			t.Fatalf("fixed EstimateMany(%v): not covered", bounds)
		}
		screamEstimates, ok := screamResult.EstimateMany("s1", values, bounds[0], bounds[1])
		if !ok {
			t.Fatalf("SCREAM EstimateMany(%v): not covered", bounds)
		}
		for _, value := range values {
			if fixedEstimates[value] != screamEstimates[value] {
				t.Errorf("range %v value %v: fixed=%v SCREAM=%v", bounds, value, fixedEstimates[value], screamEstimates[value])
			}
		}
	}
}
