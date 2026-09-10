package self_mending

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

func newScaledTestSketch(t *testing.T, count int) ScaledUnseenErrorCountMinSketch {
	t.Helper()
	s, err := NewScaledUnseenErrorCountMinSketch(2, 16*count, count, 42, 7, 2*count)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.FreeCountSketch() })
	return s
}

func TestScaledUnseenErrorAggregation(t *testing.T) {
	s := newScaledTestSketch(t, 2)
	// The lightly populated target receives ten times as many probes.
	s.insertedElements = []uint64{100, 10}
	s.unseenSamples = []uint64{10, 100}
	s.unseenSum = []float64{100, 100}
	s.EWMAUnseenAvg = []float64{8, 2}
	if got := s.WeightedAvgUnseenError(); got != 200.0/110 {
		t.Fatalf("regular mean = %v", got)
	}
	if got, ok := s.ScaledAvgUnseenError(); !ok || math.Abs(got-1010.0/110) > 1e-12 {
		t.Fatalf("scaled mean = %v, %v", got, ok)
	}
	if got, ok := s.ScaledEWMAUnseenError(); !ok || math.Abs(got-820.0/110) > 1e-12 {
		t.Fatalf("scaled EWMA = %v, %v", got, ok)
	}
	if got := s.WeightedAvgEWMAUnseenError(); math.Abs(got-280.0/110) > 1e-12 {
		t.Fatalf("regular EWMA = %v", got)
	}
}

func TestScaledUnseenErrorAvailability(t *testing.T) {
	s := newScaledTestSketch(t, 3)
	for _, ewma := range []bool{false, true} {
		if _, ok := s.scaledUnseenError(ewma); ok {
			t.Fatal("empty estimate available")
		}
		s.insertedElements[0] = 5
		if _, ok := s.scaledUnseenError(ewma); ok {
			t.Fatal("unprobed target available")
		}
		s.unseenSamples[0] = 2
		if v, ok := s.scaledUnseenError(ewma); !ok || v != 0 {
			t.Fatal("observed zero should be available")
		}
		s.insertedElements[0] = 0
		s.unseenSamples[0] = 0
	}
	if _, err := NewScaledUnseenErrorCountMinSketch(2, 16, 1, 42, 7, 2); err == nil {
		t.Fatal("accepted self-probing")
	}
}

func TestScaledUnseenErrorAggregationForAllSubSketchImplementations(t *testing.T) {
	check := func(t *testing.T, insertions, samples []uint64, sums []float64, got func() (float64, bool)) {
		t.Helper()
		copy(insertions, []uint64{100, 10})
		copy(samples, []uint64{10, 100})
		copy(sums, []float64{100, 100})
		value, ok := got()
		if !ok || math.Abs(value-1010.0/110) > 1e-12 {
			t.Fatalf("scaled mean = %v, %v", value, ok)
		}
	}

	regular, err := NewSelfMeasuringCountMinSketchWithProbePolicy(2, 32, 2, 42, 7, 4, ProbeRandomOther, 22)
	if err != nil {
		t.Fatal(err)
	}
	defer regular.FreeCountSketch()
	check(t, regular.insertedElements, regular.unseenSamples, regular.unseenSum, regular.ScaledAvgUnseenError)

	constructors := []struct {
		name string
		new  func() (*groupedSelfMendingCountMinSketch, error)
	}{
		{"paired", func() (*groupedSelfMendingCountMinSketch, error) {
			s, e := NewPairedSelfMendingCountMinSketch(2, 32, 2, 42, 7, 4)
			if e != nil {
				return nil, e
			}
			return s.groupedSelfMendingCountMinSketch, nil
		}},
		{"cyclic-interleaved", func() (*groupedSelfMendingCountMinSketch, error) {
			s, e := NewCyclicInterleavedSelfMendingCountMinSketch(2, 32, 2, 42, 7, 4)
			if e != nil {
				return nil, e
			}
			return s.groupedSelfMendingCountMinSketch, nil
		}},
		{"round-robin-interleaved", func() (*groupedSelfMendingCountMinSketch, error) {
			s, e := NewRoundRobinInterleavedSelfMendingCountMinSketch(2, 32, 2, 42, 7, 4)
			if e != nil {
				return nil, e
			}
			return s.groupedSelfMendingCountMinSketch, nil
		}},
	}
	for _, constructor := range constructors {
		t.Run(constructor.name, func(t *testing.T) {
			s, err := constructor.new()
			if err != nil {
				t.Fatal(err)
			}
			defer s.FreeCountSketch()
			check(t, s.insertedElements, s.unseenSamples, s.unseenSum, s.ScaledAvgUnseenError)
		})
	}
}

func TestScaledUnseenErrorPreservesRegularObservations(t *testing.T) {
	s := newScaledTestSketch(t, 2)
	regular, err := NewSelfMeasuringCountMinSketchWithSubSketches(2, 32, 2, 42, 7, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer regular.FreeCountSketch()
	for i := 0; i < 300; i++ {
		key := fmt.Sprintf("key-%d", i%37)
		delta := float64(i%9 + 1)
		s.SelfMendingCMProcessing(key, delta)
		regular.SelfMendingCMProcessing(key, delta)
	}
	if !reflect.DeepEqual(s.unseenSum, regular.unseenSum) || !reflect.DeepEqual(s.unseenSamples, regular.unseenSamples) || !reflect.DeepEqual(s.EWMAUnseenAvg, regular.EWMAUnseenAvg) || s.TotalEWMAUnseenError() != regular.TotalEWMAUnseenError() {
		t.Fatal("scaled wrapper changed regular observations")
	}
	for i := 0; i < 37; i++ {
		key := fmt.Sprintf("key-%d", i)
		if s.EstimateString(key) != regular.EstimateString(key) {
			t.Fatal("estimate changed")
		}
	}
	clone, err := s.Clone()
	if err != nil {
		t.Fatal(err)
	}
	defer clone.FreeCountSketch()
	want, ok := s.ScaledAvgUnseenError()
	got, cloneOK := clone.ScaledAvgUnseenError()
	if !ok || !cloneOK || got != want {
		t.Fatal("clone lost scaled aggregate")
	}
	clone.SelfMendingCMProcessing("clone-only", 100)
	if reflect.DeepEqual(s.insertedElements, clone.insertedElements) {
		t.Fatal("clone aliases original counters")
	}
	merged, err := MergeScaledUnseenError([]ScaledUnseenErrorCountMinSketch{s, s})
	if err != nil {
		t.Fatal(err)
	}
	defer merged.FreeCountSketch()
	got, ok = merged.ScaledAvgUnseenError()
	if !ok || got != want {
		t.Fatalf("merged aggregate = %v, want %v", got, want)
	}
	for i := range s.cm {
		if merged.insertedElements[i] != 2*s.insertedElements[i] || merged.unseenSamples[i] != 2*s.unseenSamples[i] {
			t.Fatal("merge lost weights")
		}
	}
}
