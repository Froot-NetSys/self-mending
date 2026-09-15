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

func TestAdaptiveCyclicRedirectsOnlyOversampledCyclicTarget(t *testing.T) {
	const subSketches = 4
	sketch, err := NewAdaptiveCyclicInterleavedSelfMendingCountMinSketch(
		1, subSketches, subSketches, testSeed, 31337, subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	const source = 0
	cyclicTarget := (source + 1) % subSketches
	for index := range sketch.unseenSamples {
		sketch.unseenSamples[index] = 100
	}
	sketch.totalUnseenSamples = 400

	if got := sketch.probeIndex(source); got != cyclicTarget {
		t.Fatalf("balanced probe = %d, want cyclic target %d", got, cyclicTarget)
	}

	sketch.unseenSamples[cyclicTarget] = 1_000
	sketch.totalUnseenSamples = 1_300
	sketch.insertedElements[source] = adaptiveCyclicCorrectionMask
	redirected := sketch.probeIndex(source)
	if redirected == source {
		t.Fatal("adaptive cyclic probed the source lane")
	}
	if redirected == cyclicTarget {
		t.Fatal("adaptive cyclic did not redirect an oversampled cyclic target")
	}
	if sketch.probeMode != probeAdaptiveCyclic {
		t.Fatal("adaptive-cyclic constructor selected the wrong probe mode")
	}
}

func TestMassDeficitInterleavedRepaysMostUnderProbedLane(t *testing.T) {
	const subSketches = 4
	sketch, err := NewMassDeficitInterleavedSelfMendingCountMinSketch(
		1, subSketches, subSketches, testSeed, 31337, subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	keys := keysForGroupedSplits(t, sketch.groupedSelfMendingCountMinSketch)
	assertDebtInvariant := func() {
		t.Helper()
		var totalDebt int64
		for index := 0; index < subSketches; index++ {
			want := int64(sketch.InsertedElements(index)) -
				int64(sketch.UnseenSamples(index))
			if got := sketch.massDeficit.debt[index]; got != want {
				t.Fatalf("probeDebt[%d] = %d, want arrivals-probes = %d", index, got, want)
			}
			totalDebt += sketch.massDeficit.debt[index]
		}
		if totalDebt != 0 {
			t.Fatalf("total probe debt = %d, want 0", totalDebt)
		}
	}

	// Lane 0 cannot repay its own debt while it is the source, so repeated
	// source-0 insertions make it the most under-probed lane.
	for insertion := 0; insertion < 6; insertion++ {
		sketch.SelfMendingCMProcessing(keys[0], 1)
		assertDebtInvariant()
	}

	before := sketch.UnseenSamples(0)
	sketch.SelfMendingCMProcessing(keys[1], 1)
	assertDebtInvariant()
	if got := sketch.UnseenSamples(0); got != before+1 {
		t.Fatalf("lane 0 samples after an eligible probe = %d, want %d", got, before+1)
	}
	if sketch.probeMode != probeMassDeficit {
		t.Fatal("mass-deficit constructor selected the wrong probe mode")
	}
}

func TestMassDeficitInterleavedNeverProbesSourceLane(t *testing.T) {
	const subSketches = 4
	sketch, err := NewMassDeficitInterleavedSelfMendingCountMinSketch(
		1, subSketches, subSketches, testSeed, 31337, subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	keys := keysForGroupedSplits(t, sketch.groupedSelfMendingCountMinSketch)
	for insertion := 0; insertion < 64; insertion++ {
		source := insertion % subSketches
		before := append([]uint64(nil), sketch.unseenSamples...)
		sketch.SelfMendingCMProcessing(keys[source], 1)

		selected := -1
		for index := 0; index < subSketches; index++ {
			if sketch.unseenSamples[index] != before[index] {
				if selected != -1 {
					t.Fatalf("insertion %d updated more than one probe lane", insertion)
				}
				selected = index
			}
		}
		if selected == -1 {
			t.Fatalf("insertion %d did not update a probe lane", insertion)
		}
		if selected == source {
			t.Fatalf("insertion %d probed its source lane %d", insertion, source)
		}
	}
}

func TestInterleavedStrategiesInsertWithOddSubSketchCounts(t *testing.T) {
	for _, subSketches := range []int{3, 5} {
		t.Run(strconv.Itoa(subSketches), func(t *testing.T) {
			totalColumns := subSketches * 43
			constructors := []struct {
				name string
				mode probeMode
			}{
				{"cyclic", probeCyclicNext},
				{"adaptive-cyclic", probeAdaptiveCyclic},
				{"round-robin", probeRoundRobin},
				{"hashed", probeHashedInsertionCount},
				{"mass-deficit", probeMassDeficit},
				{"all-probe", probeAllOthers},
			}

			for _, constructor := range constructors {
				t.Run(constructor.name, func(t *testing.T) {
					sketch, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
						rows: 1, totalColumns: totalColumns,
						numSubSketches: subSketches, lanesPerGroup: subSketches,
						probeMode: constructor.mode, seed: testSeed, splitSeed: 31337,
						globalMinCMSColumn: totalColumns,
					})
					if err != nil {
						t.Fatal(err)
					}
					defer sketch.FreeCountSketch()

					boundaryColumn := pageSizeFloats / subSketches
					var key string
					for candidate := 0; key == ""; candidate++ {
						candidateKey := strconv.Itoa(candidate)
						hash := sketch.groups[0].baseHash(candidateKey)
						var positions [CM_ROW_NO]int
						sketch.groups[0].positionFromBase(hash, positions[:1])
						if positions[0] == boundaryColumn {
							key = candidateKey
						}
					}

					sketch.SelfMendingCMProcessing(key, 1)
					if got := sketch.EstimateString(key); got != 1 {
						t.Errorf("estimate = %v, want 1", got)
					}
				})
			}
		})
	}
}

func TestAllProbeInterleavedProbesEveryOtherSubSketch(t *testing.T) {
	const subSketches = 5
	sketch, err := NewAllProbeInterleavedSelfMendingCountMinSketch(
		2, subSketches*43, subSketches, testSeed, 31337, subSketches*43,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	key := "all-probe"
	source := sketch.splitIndex(key)
	sketch.SelfMendingCMProcessing(key, 1)

	if got := sketch.EstimateString(key); got != 1 {
		t.Fatalf("estimate = %v, want 1", got)
	}
	if got := sketch.TotalInsertedElements(); got != 1 {
		t.Fatalf("inserted elements = %d, want 1", got)
	}
	for i := 0; i < subSketches; i++ {
		wantSamples := uint64(1)
		if i == source {
			wantSamples = 0
		}
		if got := sketch.UnseenSamples(i); got != wantSamples {
			t.Errorf("sub-sketch %d samples = %d, want %d", i, got, wantSamples)
		}
	}
	if got := sketch.totalUnseenSamples; got != subSketches-1 {
		t.Errorf("total unseen samples = %d, want %d", got, subSketches-1)
	}
}

func TestCyclicInterleavedMatchesRegularWithOddSubSketchCounts(t *testing.T) {
	for _, subSketches := range []int{3, 5} {
		t.Run(strconv.Itoa(subSketches), func(t *testing.T) {
			totalColumns := subSketches * 43
			regular, err := NewSelfMeasuringCountMinSketchWithSubSketches(
				2, totalColumns, subSketches, testSeed, 31337, totalColumns,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer regular.FreeCountSketch()

			cyclic, err := NewCyclicInterleavedSelfMendingCountMinSketch(
				2, totalColumns, subSketches, testSeed, 31337, totalColumns,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer cyclic.FreeCountSketch()

			for insertion := 0; insertion < 1_000; insertion++ {
				key := strconv.Itoa((insertion * 37) % 251)
				regular.SelfMendingCMProcessing(key, 1)
				cyclic.SelfMendingCMProcessing(key, 1)
			}

			for keyIndex := 0; keyIndex < 251; keyIndex++ {
				key := strconv.Itoa(keyIndex)
				if got, want := cyclic.EstimateString(key), regular.EstimateString(key); got != want {
					t.Fatalf("estimate(%q) = %v, want regular %v", key, got, want)
				}
			}
			for i := 0; i < subSketches; i++ {
				if cyclic.unseenSum[i] != regular.unseenSum[i] ||
					cyclic.unseenSamples[i] != regular.unseenSamples[i] ||
					cyclic.ewmaUnseenAvg[i] != regular.EWMAUnseenAvg[i] {
					t.Fatalf("unseen-error state differs at sub-sketch %d", i)
				}
			}
		})
	}
}
