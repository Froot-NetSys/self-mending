package scream

import "testing"

func TestMergeNoSketches(t *testing.T) {
	if _, err := Merge(nil, "x"); err == nil {
		t.Error("expected error merging zero sketches")
	}
}

func TestMergeRejectsMismatchedRowsOrSeed(t *testing.T) {
	a, _ := NewCountMinSketch(3, 16, testSeed)
	b, _ := NewCountMinSketch(4, 16, testSeed) // different row count
	if _, err := Merge([]*CountMinSketch{a, b}, "x"); err == nil {
		t.Error("expected error for mismatched row counts")
	}

	c, _ := NewCountMinSketch(3, 16, testSeed+1) // different seed
	if _, err := Merge([]*CountMinSketch{a, c}, "x"); err == nil {
		t.Error("expected error for mismatched hash seeds")
	}
}

func TestMergeSingleSketchMatchesEstimate(t *testing.T) {
	s, _ := NewCountMinSketch(3, 32, testSeed)
	s.Add("k", 7)
	want := s.Estimate("k")
	got, err := Merge([]*CountMinSketch{s}, "k")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got != want {
		t.Errorf("Merge of one sketch = %v, want Estimate() = %v", got, want)
	}
}

func TestMergeIsSumOfPerSwitchEstimates(t *testing.T) {
	a, _ := NewCountMinSketch(4, 32, testSeed)
	b, _ := NewCountMinSketch(4, 64, testSeed) // different width, same seed/rows
	a.Add("k", 5)
	b.Add("k", 9)

	want := a.Estimate("k") + b.Estimate("k")
	got, err := Merge([]*CountMinSketch{a, b}, "k")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got != want {
		t.Errorf("Merge = %v, want sum of per-switch estimates = %v", got, want)
	}
}

func TestMergeNeverUndershootsTrueTotal(t *testing.T) {
	a, _ := NewCountMinSketch(4, 8, testSeed)  // narrow, more collisions
	b, _ := NewCountMinSketch(4, 64, testSeed) // wide, few collisions
	var trueTotal float64
	for i := 0; i < 40; i++ {
		a.Add("k", 1)
		b.Add("k", 1)
		trueTotal += 2 // one unit of true traffic on each of two switches
	}
	// Noise from other keys, to actually create collisions on the narrow sketch.
	for i := 0; i < 200; i++ {
		key := string(rune('A' + i%26))
		a.Add(key, 1)
		b.Add(key, 1)
	}

	got, err := Merge([]*CountMinSketch{a, b}, "k")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got < trueTotal {
		t.Errorf("Merge = %v, want >= true total %v (must never undershoot)", got, trueTotal)
	}
}

// TestMergeCorrectEvenWhenKeyMissingFromOneSwitch guards the specific
// failure mode a row-level cross-switch merge risks (see merge.go's doc):
// a key present on only some switches must still never be underestimated,
// even though the other switch(es) contribute nothing but noise for it.
func TestMergeCorrectEvenWhenKeyMissingFromOneSwitch(t *testing.T) {
	a, _ := NewCountMinSketch(3, 16, testSeed)
	b, _ := NewCountMinSketch(3, 16, testSeed)
	a.Add("k", 50) // only switch a ever sees k
	for i := 0; i < 100; i++ {
		key := string(rune('A' + i%10))
		b.Add(key, 1) // switch b has plenty of unrelated traffic (noise only)
	}

	got, err := Merge([]*CountMinSketch{a, b}, "k")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got < 50 {
		t.Errorf("Merge = %v, want >= 50 (true count on the only switch that saw k)", got)
	}
}
