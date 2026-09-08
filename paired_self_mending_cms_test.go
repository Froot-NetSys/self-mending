package self_mending

import (
	"math"
	"strconv"
	"testing"
)

func TestPairedSelfMendingSubSketchEWMAStartsFromFirstSample(t *testing.T) {
	sketch, err := NewPairedSelfMendingCountMinSketch(
		1, 2, 2, testSeed, 31337, 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	keys := [2]string{}
	for candidate := 0; keys[0] == "" || keys[1] == ""; candidate++ {
		key := strconv.Itoa(candidate)
		index := sketch.splitIndex(key)
		if keys[index] == "" {
			keys[index] = key
		}
	}

	// The three inserts into sub-sketch 1 observe an empty partner. Each insert
	// into sub-sketch 0 then observes an unseen error of three in sub-sketch 1.
	for i := 0; i < 3; i++ {
		sketch.SelfMendingCMProcessing(keys[1], 1)
	}
	for i := 0; i < 2; i++ {
		sketch.SelfMendingCMProcessing(keys[0], 1)
	}

	wantEWMA := 3.0
	if got := sketch.EWMAUnseenError(1); math.Abs(got-wantEWMA) > 1e-12 {
		t.Errorf("EWMA unseen error for sub-sketch 1 = %v, want first-sample initialized %v", got, wantEWMA)
	}
}

func TestPairedRelativeErrorIsInvariantToDeltaScale(t *testing.T) {
	newSketch := func() *PairedSelfMendingCountMinSketch {
		s, err := NewPairedSelfMendingCountMinSketch(1, 2, 2, testSeed, 31337, 2)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	base, scaled := newSketch(), newSketch()
	defer base.FreeCountSketch()
	defer scaled.FreeCountSketch()

	keys := [2]string{}
	for candidate := 0; keys[0] == "" || keys[1] == ""; candidate++ {
		key := strconv.Itoa(candidate)
		index := base.splitIndex(key)
		if keys[index] == "" {
			keys[index] = key
		}
	}
	for i, delta := range []float64{2, 7, 3, 11} {
		key := keys[i%2]
		base.SelfMendingCMProcessing(key, delta)
		scaled.SelfMendingCMProcessing(key, 100*delta)
	}
	if got, want := scaled.WeightedAvgRelativeUnseenError(), base.WeightedAvgRelativeUnseenError(); math.Abs(got-want) > 1e-12 {
		t.Fatalf("WeightedAvgRelativeUnseenError = %v after scaling, want %v", got, want)
	}
}

func TestOriginalPairedAndCyclicInterleavedProbeDifferentNeighbors(t *testing.T) {
	paired, err := NewPairedSelfMendingCountMinSketch(
		1, 4, 4, testSeed, 31337, 4,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer paired.FreeCountSketch()

	cyclic, err := NewCyclicInterleavedSelfMendingCountMinSketch(
		1, 4, 4, testSeed, 31337, 4,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer cyclic.FreeCountSketch()

	keys := [4]string{}
	for candidate := 0; ; candidate++ {
		key := strconv.Itoa(candidate)
		index := paired.splitIndex(key)
		if keys[index] == "" {
			keys[index] = key
		}
		if keys[0] != "" && keys[1] != "" && keys[2] != "" && keys[3] != "" {
			break
		}
	}

	for i := 0; i < 3; i++ {
		paired.SelfMendingCMProcessing(keys[2], 1)
		cyclic.SelfMendingCMProcessing(keys[2], 1)
	}
	paired.SelfMendingCMProcessing(keys[1], 1)
	cyclic.SelfMendingCMProcessing(keys[1], 1)

	// Original pairwise routing sends 1 -> 0, while cyclic routing sends 1 -> 2.
	if got := paired.AvgUnseenError(0); got != 0 {
		t.Errorf("original paired unseen error at partner 0 = %v, want 0", got)
	}
	if got := cyclic.AvgUnseenError(2); got != 3 {
		t.Errorf("cyclic unseen error at next sketch 2 = %v, want 3", got)
	}
}

func TestCyclicInterleavedMatchesRegularSelfMending(t *testing.T) {
	const subSketches = 4
	regular, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		2, 64, subSketches, testSeed, 31337, 16,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer regular.FreeCountSketch()

	cyclic, err := NewCyclicInterleavedSelfMendingCountMinSketch(
		2, 64, subSketches, testSeed, 31337, 16,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer cyclic.FreeCountSketch()

	keys := [subSketches]string{}
	for index := range keys {
		keys[index] = findKeyWithSplit(regular, index)
	}
	stream := []string{
		keys[0], keys[1], keys[2], keys[3],
		keys[3], keys[1], keys[0], keys[2],
		keys[1], keys[2], keys[3], keys[0],
	}

	for insertion, key := range stream {
		regular.SelfMendingCMProcessing(key, 1)
		cyclic.SelfMendingCMProcessing(key, 1)

		for _, observedKey := range keys {
			if got, want := cyclic.EstimateString(observedKey), regular.EstimateString(observedKey); got != want {
				t.Fatalf(
					"after insertion %d estimate(%q) = %v, want regular %v",
					insertion, observedKey, got, want,
				)
			}
		}
		for index := 0; index < subSketches; index++ {
			if got, want := cyclic.unseenSum[index], regular.unseenSum[index]; got != want {
				t.Fatalf("after insertion %d unseenSum[%d] = %v, want %v", insertion, index, got, want)
			}
			if got, want := cyclic.unseenSamples[index], regular.unseenSamples[index]; got != want {
				t.Fatalf("after insertion %d unseenSamples[%d] = %d, want %d", insertion, index, got, want)
			}
			if got, want := cyclic.ewmaUnseenAvg[index], regular.EWMAUnseenAvg[index]; got != want {
				t.Fatalf("after insertion %d EWMA[%d] = %v, want %v", insertion, index, got, want)
			}
			if got, want := cyclic.insertedElements[index], regular.insertedElements[index]; got != want {
				t.Fatalf("after insertion %d insertedElements[%d] = %d, want %d", insertion, index, got, want)
			}
			if got, want := cyclic.relativeUnseenSum[index], regular.relativeUnseenSum[index]; got != want {
				t.Fatalf("after insertion %d relativeUnseenSum[%d] = %v, want %v", insertion, index, got, want)
			}
		}
		if got, want := cyclic.totalEWMAUnseenAvg, regular.totalEWMAUnseenAvg; got != want {
			t.Fatalf("after insertion %d total EWMA = %v, want %v", insertion, got, want)
		}
		if got, want := cyclic.totalInsertedElements, regular.totalInsertedElements; got != want {
			t.Fatalf("after insertion %d total inserts = %d, want %d", insertion, got, want)
		}
	}

	if cyclic.lanesPerGroup != subSketches || len(cyclic.groups) != 1 {
		t.Fatalf(
			"cyclic layout = %d lanes across %d groups, want %d lanes in one group",
			cyclic.lanesPerGroup, len(cyclic.groups), subSketches,
		)
	}
	if cyclic.probeMode != probeCyclicNext {
		t.Fatal("cyclic constructor selected paired-partner probing")
	}
}

func TestRoundRobinInterleavedCyclesPerSourceSketch(t *testing.T) {
	const subSketches = 4
	sketch, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(
		1, subSketches, subSketches, testSeed, 31337, subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	keys := [subSketches]string{}
	for candidate := 0; ; candidate++ {
		key := strconv.Itoa(candidate)
		index := sketch.splitIndex(key)
		if keys[index] == "" {
			keys[index] = key
		}
		if keys[0] != "" && keys[1] != "" {
			break
		}
	}

	// Source 0 independently probes 1, 2, 3, then wraps to 1.
	for insertion := 0; insertion < 4; insertion++ {
		sketch.SelfMendingCMProcessing(keys[0], 1)
	}
	wantSamples := [subSketches]uint64{0, 2, 1, 1}
	for index, want := range wantSamples {
		if got := sketch.UnseenSamples(index); got != want {
			t.Fatalf(
				"after source-0 cycle unseenSamples[%d] = %d, want %d",
				index, got, want,
			)
		}
	}

	// Source 1 has its own cursor, so its first insertion starts at 2 rather
	// than continuing source 0's rotation.
	sketch.SelfMendingCMProcessing(keys[1], 1)
	wantSamples = [subSketches]uint64{0, 2, 2, 1}
	for index, want := range wantSamples {
		if got := sketch.UnseenSamples(index); got != want {
			t.Fatalf(
				"after first source-1 insertion unseenSamples[%d] = %d, want %d",
				index, got, want,
			)
		}
	}

	if sketch.probeMode != probeRoundRobin {
		t.Fatal("round-robin constructor selected the wrong probe mode")
	}
}

func TestRoundRobinInterleavedWithTwoSketchesUsesOnlyPartner(t *testing.T) {
	sketch, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(
		1, 2, 2, testSeed, 31337, 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	for source := 0; source < 2; source++ {
		for insertion := uint64(0); insertion < 3; insertion++ {
			sketch.insertedElements[source] = insertion
			if got, want := sketch.probeIndex(source), source^1; got != want {
				t.Fatalf(
					"source %d insertion %d probes %d, want partner %d",
					source, insertion, got, want,
				)
			}
		}
	}
}
