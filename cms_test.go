package self_mending

import (
	"math/rand"
	"testing"
)

// testSeeds returns a deterministic set of n row-hash seeds so tests are
// reproducible regardless of the global RNG state.
func testSeeds(n int) []uint32 {
	r := rand.New(rand.NewSource(42))
	seeds := make([]uint32, n)
	for i := range seeds {
		seeds[i] = r.Uint32()
	}
	return seeds
}

func TestNewCountMinSketchValidation(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	if _, err := NewCountMinSketch(0, 16, seeds, 16); err == nil {
		t.Error("expected error for row <= 0")
	}
	if _, err := NewCountMinSketch(3, 0, seeds, 0); err == nil {
		t.Error("expected error for col <= 0")
	}
}

func TestNewCountMinSketchCaps(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO+100, CM_COL_NO+100000, seeds, CM_COL_NO+100000)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	if s.Row() != CM_ROW_NO {
		t.Errorf("Row() = %d, want capped to %d", s.Row(), CM_ROW_NO)
	}
	if s.Col() != CM_COL_NO {
		t.Errorf("Col() = %d, want capped to %d", s.Col(), CM_COL_NO)
	}
}

// With a single key there are no collisions, so the count/sum/sum2 estimates
// are exact. A key that was never inserted reads back zero.
func TestCountMinSketchSingleKeyExact(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	const n = 5
	const val = 2.0
	for i := 0; i < n; i++ {
		s.CMProcessing("apple", val)
	}

	if got := s.EstimateStringCount("apple"); got != n {
		t.Errorf("count(apple) = %v, want %v", got, float64(n))
	}
	if got := s.EstimateStringSum("apple"); got != n*val {
		t.Errorf("sum(apple) = %v, want %v", got, n*val)
	}
	if got := s.EstimateStringSum2("apple"); got != n*val*val {
		t.Errorf("sum2(apple) = %v, want %v", got, n*val*val)
	}
	if got := s.EstimateStringCount("never-inserted"); got != 0 {
		t.Errorf("count(never-inserted) = %v, want 0", got)
	}
}

// The defining guarantee of a Count-Min Sketch: it never underestimates the
// true frequency of a key (collisions can only inflate the count).
func TestCountMinSketchNeverUnderestimates(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	keys := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta"}
	truth := make(map[string]float64)
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 5000; i++ {
		k := keys[r.Intn(len(keys))]
		s.CMProcessing(k, 1)
		truth[k]++
	}

	for k, want := range truth {
		if got := s.EstimateStringCount(k); got < want {
			t.Errorf("count(%s) = %v underestimates true count %v", k, got, want)
		}
	}
}

// FreeCountSketch returns the backing arrays to the pools; a sketch built right
// afterwards must start from a clean (zeroed) state and not see stale counts.
func TestCountMinSketchPoolReuse(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
	for iter := 0; iter < 3; iter++ {
		s, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_COL_NO)
		if err != nil {
			t.Fatalf("iter %d: New: %v", iter, err)
		}
		s.CMProcessing("x", 1)
		if got := s.EstimateStringCount("x"); got != 1 {
			t.Errorf("iter %d: count(x) = %v, want 1 (stale state from pool?)", iter, got)
		}
		if err := s.FreeCountSketch(); err != nil {
			t.Errorf("iter %d: FreeCountSketch: %v", iter, err)
		}
	}
}

func TestCountMinSketchCloneCopiesCellsAndDoesNotSharePages(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

	original, err := NewCountMinSketch(2, 4, seeds, 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch original: %v", err)
	}
	defer func() { _ = original.FreeCountSketch() }()

	original.CMProcessing("apple", 3)
	original.CMProcessing("apple", 4)
	original.CMProcessing("banana", 5)

	clone, err := original.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	defer func() { _ = clone.FreeCountSketch() }()

	if clone.Row() != original.Row() {
		t.Fatalf("clone row = %d, want %d", clone.Row(), original.Row())
	}
	if clone.Col() != original.Col() {
		t.Fatalf("clone col = %d, want %d", clone.Col(), original.Col())
	}

	for i := 0; i < 3*original.n+2*original.row; i++ {
		got := clone.pages[i>>pageShift][i&pageMask]
		want := original.pages[i>>pageShift][i&pageMask]
		if got != want {
			t.Fatalf("clone cell %d = %v, want %v", i, got, want)
		}
	}

	// Mutate the clone and verify the original does not change.
	clone.pages[0][0] += 100

	if clone.pages[0][0] == original.pages[0][0] {
		t.Fatalf("clone shares page storage with original")
	}
}
