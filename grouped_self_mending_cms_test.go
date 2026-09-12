package self_mending

import (
	"math"
	"strconv"
	"testing"
)

func keysForGroupedSplits(
	t *testing.T,
	sketch *groupedSelfMendingCountMinSketch,
) []string {
	t.Helper()

	keys := make([]string, sketch.NumSubSketches())
	found := 0
	for candidate := 0; found < len(keys); candidate++ {
		key := strconv.Itoa(candidate)
		index := sketch.splitIndex(key)
		if keys[index] == "" {
			keys[index] = key
			found++
		}
	}
	return keys
}

func TestGroupedSelfMendingConstructorsValidateConfiguration(t *testing.T) {
	tests := []struct {
		name string
		new  func() error
	}{
		{
			name: "paired requires an even sub-sketch count",
			new: func() error {
				_, err := NewPairedSelfMendingCountMinSketch(
					1, 6, 3, testSeed, 31337, 6,
				)
				return err
			},
		},
		{
			name: "cyclic requires at least two sub-sketches",
			new: func() error {
				_, err := NewCyclicInterleavedSelfMendingCountMinSketch(
					1, 4, 1, testSeed, 31337, 4,
				)
				return err
			},
		},
		{
			name: "columns must divide evenly",
			new: func() error {
				_, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(
					1, 5, 4, testSeed, 31337, 4,
				)
				return err
			},
		},
		{
			name: "global minimum must divide evenly",
			new: func() error {
				_, err := NewPairedSelfMendingCountMinSketch(
					1, 4, 4, testSeed, 31337, 6,
				)
				return err
			},
		},
		{
			name: "internal probe mode must be valid",
			new: func() error {
				_, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
					rows:               1,
					totalColumns:       4,
					numSubSketches:     4,
					lanesPerGroup:      2,
					probeMode:          probeMode(255),
					seed:               testSeed,
					splitSeed:          31337,
					globalMinCMSColumn: 4,
				})
				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.new(); err == nil {
				t.Fatal("expected constructor error")
			}
		})
	}
}

func TestSplitFromHashUsesMaskAndModuloFallback(t *testing.T) {
	tests := []struct {
		name           string
		subSketches    int
		wantPowerOfTwo bool
	}{
		{name: "power of two", subSketches: 4, wantPowerOfTwo: true},
		{name: "regular modulo", subSketches: 6, wantPowerOfTwo: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sketch, err := NewPairedSelfMendingCountMinSketch(
				1,
				test.subSketches*8,
				test.subSketches,
				testSeed,
				31337,
				test.subSketches,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer sketch.FreeCountSketch()

			if sketch.subSketchPowerOfTwo != test.wantPowerOfTwo {
				t.Fatalf(
					"subSketchPowerOfTwo = %t, want %t",
					sketch.subSketchPowerOfTwo,
					test.wantPowerOfTwo,
				)
			}

			for _, hash := range []uint64{0, 1, 7, 127, 1<<32 + 17, ^uint64(0)} {
				mixed := (hash ^ (uint64(sketch.splitSeed) * goldenRatio64)) *
					splitMixMultiplier
				want := int((mixed >> 32) % uint64(test.subSketches))
				if got := sketch.splitFromHash(hash); got != want {
					t.Fatalf("splitFromHash(%d) = %d, want %d", hash, got, want)
				}
			}
		})
	}
}

func TestPairedSelfMendingPublicAliases(t *testing.T) {
	sketch, err := NewPairedSelfMendingCountMinSketch(
		1, 2, 2, testSeed, 31337, 2,
	)
	if err != nil {
		t.Fatal(err)
	}

	sketch.Update("key", 2)
	if got := sketch.Estimate("key"); got != 2 {
		t.Fatalf("Estimate after Update = %v, want 2", got)
	}
	if err := sketch.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if err := sketch.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestPairedSelfMendingSubSketchEWMAStartsFromFirstSample(t *testing.T) {
	sketch, err := NewPairedSelfMendingCountMinSketch(
		1, 2, 2, testSeed, 31337, 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	keys := keysForGroupedSplits(t, sketch.groupedSelfMendingCountMinSketch)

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

	keys := keysForGroupedSplits(t, paired.groupedSelfMendingCountMinSketch)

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

	keys := keysForGroupedSplits(t, sketch.groupedSelfMendingCountMinSketch)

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

func TestGroupedSelfMendingScaledAvg(t *testing.T) {
	sketch, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(
		1, 2, 2, testSeed, 31337, 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	if got := sketch.ScaledAvg(); got != 0 {
		t.Fatalf("empty ScaledAvg() = %v, want 0", got)
	}
	if got := sketch.ScaledAvgRelative(); got != 0 {
		t.Fatalf("empty ScaledAvgRelative() = %v, want 0", got)
	}
	if got := sketch.ScaledAvgEWMA(); got != 0 {
		t.Fatalf("empty ScaledAvgEWMA() = %v, want 0", got)
	}

	sketch.insertedElements = []uint64{2, 3}
	sketch.unseenSum = []float64{0, 6}
	sketch.unseenSamples = []uint64{3, 2}
	sketch.relativeUnseenSum = []float64{0, 1}
	sketch.ewmaUnseenAvg = []float64{0, 4}
	if got, want := sketch.ScaledAvg(), 1.8; got != want {
		t.Errorf("ScaledAvg() = %v, want %v", got, want)
	}
	if got, want := sketch.ScaledAvgRelative(), 0.3; math.Abs(got-want) > 1e-12 {
		t.Errorf("ScaledAvgRelative() = %v, want %v", got, want)
	}
	if got, want := sketch.ScaledAvgEWMA(), 2.4; math.Abs(got-want) > 1e-12 {
		t.Errorf("ScaledAvgEWMA() = %v, want %v", got, want)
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

func TestHashedInterleavedUsesInsertionCountForProbe(t *testing.T) {
	const subSketches = 4
	sketch, err := NewHashedInterleavedSelfMendingCountMinSketch(
		1, subSketches, subSketches, testSeed, 31337, subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	for source := 0; source < subSketches; source++ {
		seen := make([]bool, subSketches)
		for insertion := uint64(0); insertion < 128; insertion++ {
			sketch.insertedElements[source] = insertion
			probe := sketch.probeIndex(source)
			if probe == source || probe < 0 || probe >= subSketches {
				t.Fatalf("source %d insertion %d probes invalid lane %d", source, insertion, probe)
			}
			if repeat := sketch.probeIndex(source); repeat != probe {
				t.Fatalf("source %d insertion %d probes %d then %d", source, insertion, probe, repeat)
			}
			seen[probe] = true
		}
		for probe := 0; probe < subSketches; probe++ {
			if probe != source && !seen[probe] {
				t.Errorf("source %d never probes lane %d", source, probe)
			}
		}
	}
}
