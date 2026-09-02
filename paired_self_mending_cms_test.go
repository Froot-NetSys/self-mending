package self_mending

import (
	"strconv"
	"testing"
)

func TestPairedSelfMendingSubSketchEWMAStartsFromZero(t *testing.T) {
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

	wantEWMA := 0.0
	for i := 0; i < 2; i++ {
		wantEWMA =
			EWMAUnseenAlpha*3 +
				(1-EWMAUnseenAlpha)*wantEWMA
	}
	if got := sketch.EWMAUnseenError(1); got != wantEWMA {
		t.Errorf("EWMA unseen error for sub-sketch 1 = %v, want zero-initialized %v", got, wantEWMA)
	}
}
