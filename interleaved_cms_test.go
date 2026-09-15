package self_mending

import "testing"

func TestColumnOffsetUsesMaskAndModuloFallback(t *testing.T) {
	tests := []struct {
		name           string
		globalMinCol   int
		wantPowerOfTwo bool
	}{
		{name: "power of two", globalMinCol: 8, wantPowerOfTwo: true},
		{name: "regular modulo", globalMinCol: 10, wantPowerOfTwo: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sketch, err := newInterleavedCountMinSketch(
				1, 40, 2, testSeed, test.globalMinCol,
			)
			if err != nil {
				t.Fatal(err)
			}
			defer sketch.release()

			if sketch.globalMinPowerOfTwo != test.wantPowerOfTwo {
				t.Fatalf(
					"globalMinPowerOfTwo = %t, want %t",
					sketch.globalMinPowerOfTwo,
					test.wantPowerOfTwo,
				)
			}

			for _, hash := range []uint64{0, 1, 7, 8, 9, 127, 128, 1<<32 + 17} {
				want := int(hash % uint64(test.globalMinCol))
				if got := sketch.columnOffset(hash); got != want {
					t.Fatalf("columnOffset(%d) = %d, want %d", hash, got, want)
				}
			}
		})
	}
}

func TestFusedHashPathsMatchPositionPaths(t *testing.T) {
	fused, err := newInterleavedCountMinSketch(5, 50, 4, testSeed, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer fused.release()

	reference, err := newInterleavedCountMinSketch(5, 50, 4, testSeed, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer reference.release()

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:reference.rows]
	for insertion := uint64(1); insertion <= 200; insertion++ {
		hash := insertion * 0x9E3779B97F4A7C15
		delta := float64(insertion%7 + 1)

		reference.positionFromBase(hash, positions)
		want := reference.updateAndEstimateAtPositions(positions, 2, 0, delta)
		got := fused.updateAndEstimateFromHash(hash, 2, 0, delta)
		if got != want {
			t.Fatalf(
				"insertion %d fused estimate = %v, want %v",
				insertion, got, want,
			)
		}

		if gotEstimate, wantEstimate :=
			fused.estimateFromHash(hash, 2),
			reference.estimateAtPositions(positions, 2); gotEstimate != wantEstimate {
			t.Fatalf(
				"insertion %d fused lookup = %v, want %v",
				insertion, gotEstimate, wantEstimate,
			)
		}
	}
}

func TestSamePageDiversifiedProbeCyclesWithoutChangingPages(t *testing.T) {
	const (
		columns      = 64
		lanes        = 4
		updateLane   = 3
		estimateLane = 1
	)
	sketch, err := newInterleavedCountMinSketch(
		1, columns, lanes, testSeed, columns,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.release()

	hash := sketch.baseHash("repeated-heavy-key")
	var positions [CM_ROW_NO]int
	sketch.positionFromBase(hash, positions[:1])
	updateLogicalIndex := positions[0]
	pageIndex := (updateLogicalIndex * lanes) >> pageShift
	firstLogicalIndex := (pageIndex << pageShift) / lanes
	lastLogicalIndex := ((pageIndex + 1) << pageShift) / lanes
	if lastLogicalIndex > columns {
		lastLogicalIndex = columns
	}

	page := sketch.pages[pageIndex]
	for logicalIndex := firstLogicalIndex; logicalIndex < lastLogicalIndex; logicalIndex++ {
		value := float64(logicalIndex + 1)
		if logicalIndex == updateLogicalIndex {
			value = 10_000
		}
		physicalIndex := logicalIndex*lanes + estimateLane
		page[physicalIndex&pageMask] = value
	}

	alternativeCount := lastLogicalIndex - firstLogicalIndex - 1
	seen := make(map[float64]bool, alternativeCount)
	for ordinal := 0; ordinal < alternativeCount; ordinal++ {
		got := sketch.updateAndEstimateWithinPageFromHash(
			hash, updateLane, estimateLane, uint64(ordinal), 1,
		)
		if got == 10_000 {
			t.Fatal("diversified probe reused the source logical column")
		}
		seen[got] = true
	}
	if len(seen) != alternativeCount {
		t.Fatalf("distinct same-page probes = %d, want %d", len(seen), alternativeCount)
	}
	if got := sketch.estimateAtPositions(positions[:1], updateLane); got != float64(alternativeCount) {
		t.Fatalf("updated source value = %v, want %d", got, alternativeCount)
	}
}

func TestFusedHashPathRejectsPageStraddlingGroups(t *testing.T) {
	sketch, err := newInterleavedCountMinSketch(1, 43, 3, testSeed, 43)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.release()

	defer func() {
		if recover() == nil {
			t.Fatal("expected page-straddling lane groups to panic")
		}
	}()
	sketch.updateAndEstimateFromHash(1, 2, 0, 1)
}

func TestNewInterleavedCountMinSketchValidatesConfiguration(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	tests := []struct {
		name         string
		row          int
		col          int
		lanes        int
		globalMinCol int
	}{
		{name: "non-positive row", row: 0, col: 4, lanes: 2, globalMinCol: 4},
		{name: "non-positive column", row: 1, col: 0, lanes: 2, globalMinCol: 4},
		{name: "one lane", row: 1, col: 4, lanes: 1, globalMinCol: 4},
		{name: "non-positive global minimum", row: 1, col: 4, lanes: 2, globalMinCol: 0},
		{name: "oversized global minimum", row: 1, col: 4, lanes: 2, globalMinCol: CM_COL_NO + 1},
		{name: "dimension overflow", row: 1, col: CM_COL_NO, lanes: maxInt, globalMinCol: 4},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sketch, err := newInterleavedCountMinSketch(
				test.row,
				test.col,
				test.lanes,
				testSeed,
				test.globalMinCol,
			)
			if err == nil {
				sketch.release()
				t.Fatal("expected constructor error")
			}
		})
	}
}

func TestInterleavedUpdateAndEstimateAcrossPageBoundary(t *testing.T) {
	// With three lanes, logical cell 42 begins at physical offset 126 and spans
	// the boundary between the first and second 128-float pages.
	sketch, err := newInterleavedCountMinSketch(1, 43, 3, testSeed, 43)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.release()

	positions := []int{42}
	sketch.cmProcessingAtPositions(positions, 0, 7)
	if got := sketch.updateAndEstimateAtPositions(positions, 2, 0, 1); got != 7 {
		t.Fatalf("cross-page estimate = %v, want 7", got)
	}
	if got := sketch.estimateAtPositions(positions, 2); got != 1 {
		t.Fatalf("cross-page updated lane = %v, want 1", got)
	}
}

func TestInterleavedUpdateAndEstimateAllOther(t *testing.T) {
	sketch, err := newInterleavedCountMinSketch(2, 43, 3, testSeed, 43)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.release()

	hash := sketch.baseHash("all-probe")
	var positions [CM_ROW_NO]int
	sketch.positionFromBase(hash, positions[:2])
	sketch.cmProcessingAtPositions(positions[:2], 1, 3)
	sketch.cmProcessingAtPositions(positions[:2], 2, 7)

	estimates := make([]float64, 3)
	sketch.updateAndEstimateAllOtherFromHash(hash, 0, 2, estimates)

	if got := sketch.estimateFromHash(hash, 0); got != 2 {
		t.Errorf("updated lane estimate = %v, want 2", got)
	}
	if estimates[1] != 3 || estimates[2] != 7 {
		t.Errorf("other-lane estimates = %v, want [0 3 7]", estimates)
	}
}

func TestUpdateAndEstimateAtPositionsValidatesLanes(t *testing.T) {
	sketch, err := newInterleavedCountMinSketch(1, 4, 2, testSeed, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.release()

	assertPanics := func(name string, fn func()) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			fn()
		})
	}

	positions := []int{0}
	assertPanics("invalid update lane", func() {
		sketch.updateAndEstimateAtPositions(positions, 2, 0, 1)
	})
	assertPanics("invalid estimate lane", func() {
		sketch.updateAndEstimateAtPositions(positions, 0, 2, 1)
	})
	assertPanics("same lane", func() {
		sketch.updateAndEstimateAtPositions(positions, 1, 1, 1)
	})
}
