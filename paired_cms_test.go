package self_mending

import "testing"

func TestInterleavedUpdateAndEstimateAcrossPageBoundary(t *testing.T) {
	// With three lanes, logical cell 42 begins at physical offset 126 and spans
	// the boundary between the first and second 128-float pages.
	sketch, err := newInterleavedCountMinSketch(1, 43, 3, testSeed, 43)
	if err != nil {
		t.Fatal(err)
	}
	defer sketch.FreeCountSketch()

	positions := []int{42}
	sketch.cmProcessingAtPositions(positions, 0, 7)
	if got := sketch.updateAndEstimateAtPositions(positions, 2, 0, 1); got != 7 {
		t.Fatalf("cross-page estimate = %v, want 7", got)
	}
	if got := sketch.estimateAtPositions(positions, 2); got != 1 {
		t.Fatalf("cross-page updated lane = %v, want 1", got)
	}
}
