package self_mending

import (
	"math"
	"strconv"
	"testing"
)

func TestRandomProbeUsesRegularTimingAndEWMA(t *testing.T) {
	sketch, err := NewRandomProbeSelfMendingCountMinSketch(
		1, 2, testSeed, 22, 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	keys := [2]string{}
	for candidate := 0; keys[0] == "" || keys[1] == ""; candidate++ {
		key := strconv.Itoa(candidate)
		positions := []int{0}
		sketch.cm.position(key, positions)
		if keys[positions[0]] == "" {
			keys[positions[0]] = key
		}
	}

	// With one row and two columns, the random probe must choose the other
	// column. The first arrival observes zero; after the second arrival is
	// inserted, its probe observes the first key's count of one.
	sketch.SelfMendingCMProcessing(keys[0], 1)
	sketch.SelfMendingCMProcessing(keys[1], 1)

	if got := sketch.AvgUnseenError(); got != 0.5 {
		t.Errorf("average unseen error = %v, want 0.5", got)
	}
	if got := sketch.AvgRelativeUnseenError(); got != 0.25 {
		t.Errorf("average relative unseen error = %v, want 0.25", got)
	}
	if got := sketch.EWMAUnseenError(); math.Abs(got-EWMAUnseenAlpha) > 1e-12 {
		t.Errorf("EWMA unseen error = %v, want %v", got, EWMAUnseenAlpha)
	}
}

func TestRandomProbeRelativeErrorIsInvariantToDeltaScale(t *testing.T) {
	newSketch := func() *RandomProbeSelfMendingCountMinSketch {
		s, err := NewRandomProbeSelfMendingCountMinSketch(1, 2, testSeed, 22, 2)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	base, scaled := newSketch(), newSketch()
	defer base.FreeCountSketch()
	defer scaled.FreeCountSketch()

	for i, delta := range []float64{2, 7, 3, 11} {
		key := strconv.Itoa(i)
		base.SelfMendingCMProcessing(key, delta)
		scaled.SelfMendingCMProcessing(key, 100*delta)
	}
	if got, want := scaled.AvgRelativeUnseenError(), base.AvgRelativeUnseenError(); math.Abs(got-want) > 1e-12 {
		t.Fatalf("AvgRelativeUnseenError = %v after scaling, want %v", got, want)
	}
}
