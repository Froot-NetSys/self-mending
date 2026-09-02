package scream

import "testing"

const testSeed uint64 = 0x10E568975F7EC963

func TestNewCountMinSketchValidation(t *testing.T) {
	if _, err := NewCountMinSketch(0, 16, testSeed); err == nil {
		t.Error("expected error for rows <= 0")
	}
	if _, err := NewCountMinSketch(3, 0, testSeed); err == nil {
		t.Error("expected error for cols <= 0")
	}
}

func TestCountMinSketchAddEstimate(t *testing.T) {
	s, err := NewCountMinSketch(4, 64, testSeed)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if s.Rows() != 4 || s.Cols() != 64 {
		t.Fatalf("Rows/Cols = %d/%d, want 4/64", s.Rows(), s.Cols())
	}

	s.Add("a", 3)
	s.Add("a", 2)
	s.Add("b", 10)

	if got := s.Estimate("a"); got < 5 {
		t.Errorf("Estimate(a) = %v, want >= 5 (never undershoots)", got)
	}
	if got := s.Estimate("b"); got < 10 {
		t.Errorf("Estimate(b) = %v, want >= 10", got)
	}
	if got := s.Estimate("never-inserted"); got != 0 {
		t.Errorf("Estimate(never-inserted) = %v, want 0 in an empty sketch region", got)
	}
	if got := s.Total(); got != 15 {
		t.Errorf("Total() = %v, want 15", got)
	}
}

func TestCountMinSketchRowEstimatesMatchCombined(t *testing.T) {
	s, err := NewCountMinSketch(5, 32, testSeed)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for i := 0; i < 20; i++ {
		s.Add("x", 1)
	}
	rows := s.RowEstimates("x")
	if len(rows) != 5 {
		t.Fatalf("len(RowEstimates) = %d, want 5", len(rows))
	}
	min := rows[0]
	for _, v := range rows {
		if v < 20 {
			t.Errorf("row estimate %v < true count 20 (CMS must never undershoot)", v)
		}
		if v < min {
			min = v
		}
	}
	if got := s.Estimate("x"); got != min {
		t.Errorf("Estimate() = %v, want the min of RowEstimates = %v", got, min)
	}
}

// TestCountMinSketchNeverUndershoots is a coarse collision sanity check:
// with many more distinct keys than columns, every observed key's estimate
// must still be >= its true count.
func TestCountMinSketchNeverUndershoots(t *testing.T) {
	s, err := NewCountMinSketch(3, 8, testSeed)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	truth := map[string]float64{}
	for i := 0; i < 500; i++ {
		key := string(rune('a' + i%37))
		s.Add(key, 1)
		truth[key]++
	}
	for key, want := range truth {
		if got := s.Estimate(key); got < want {
			t.Errorf("Estimate(%q) = %v, want >= true count %v", key, got, want)
		}
	}
}

func TestCountMinSketchSupportsMoreThan64Rows(t *testing.T) {
	s, err := NewCountMinSketch(65, 16, testSeed)
	if err != nil {
		t.Fatal(err)
	}
	s.Add("key", 3)
	if got := s.Estimate("key"); got < 3 {
		t.Fatalf("Estimate(key) = %v, want >= 3", got)
	}
	if got := len(s.RowEstimates("key")); got != 65 {
		t.Fatalf("row estimates = %d, want 65", got)
	}
}
