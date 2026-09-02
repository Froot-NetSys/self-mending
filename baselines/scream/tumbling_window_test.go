package scream

import "testing"

func tumblingTestConfig() TumblingConfig {
	return TumblingConfig{
		WindowSize:   10,
		Rows:         3,
		Seed:         testSeed,
		InitialWidth: 2,
		MinWidth:     1,
		MaxWidth:     32,
		InitialStep:  2,
		HHThreshold:  5,
		AccuracyLow:  0.8,
		AccuracyHigh: 0.95,
		Retain:       3,
	}
}

func insertDistinct(t *testing.T, m *TumblingWindowManager, series string, start int64, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		if err := m.Insert(series, start, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTumblingManagerUsesCompleteCandidateSetAndGrowsPoorSeries(t *testing.T) {
	m, err := NewTumblingWindowManager(tumblingTestConfig())
	if err != nil {
		t.Fatal(err)
	}
	insertDistinct(t, m, "poor", 0, 20)
	before, _ := m.CurrentWindow("poor")
	if got := before.CandidateCount(); got == 0 || got >= 20 {
		t.Fatalf("candidate registry has %d keys, want only keys that crossed the threshold", got)
	}
	for key := range before.candidates {
		if estimate := before.Estimate(key); estimate <= 5 {
			t.Fatalf("candidate %q estimate = %v, want > threshold", key, estimate)
		}
	}

	// Crossing the boundary closes the collision-heavy width-2 window and
	// opens the next one with this series' adjusted width.
	if err := m.Insert("poor", 10, 999); err != nil {
		t.Fatal(err)
	}
	after, _ := m.CurrentWindow("poor")
	if got := after.Width(); got != 4 {
		t.Fatalf("poor series next width = %d, want 4", got)
	}
	if precision, ok := m.LastPrecision("poor"); !ok || precision >= 0.8 {
		t.Fatalf("poor series precision = %v, ok=%v; want below 0.8", precision, ok)
	}
	closed, ok := m.WindowAt("poor", 0)
	if !ok || !closed.closed || closed.Precision() >= 0.8 {
		t.Fatalf("closed window did not retain its SCREAM precision")
	}
}

func TestTumblingManagerPoliciesAreIndependentPerSeries(t *testing.T) {
	m, err := NewTumblingWindowManager(tumblingTestConfig())
	if err != nil {
		t.Fatal(err)
	}

	// A has two consecutive poor windows, so its private step accelerates:
	// width 2 -> 4 -> 8.
	insertDistinct(t, m, "a", 0, 20)
	if err := m.Insert("a", 10, 1000); err != nil {
		t.Fatal(err)
	}
	insertDistinct(t, m, "a", 11, 20)
	if err := m.Insert("a", 20, 2000); err != nil {
		t.Fatal(err)
	}
	a, _ := m.CurrentWindow("a")
	if got := a.Width(); got != 8 {
		t.Fatalf("series a width = %d, want accelerated width 8", got)
	}

	// B's first poor window must still use its untouched initial step: 2 -> 4.
	insertDistinct(t, m, "b", 0, 20)
	if err := m.Insert("b", 10, 1000); err != nil {
		t.Fatal(err)
	}
	b, _ := m.CurrentWindow("b")
	if got := b.Width(); got != 4 {
		t.Fatalf("series b inherited series a policy state: width = %d, want 4", got)
	}
}

func TestTumblingManagerShrinksRichSeries(t *testing.T) {
	m, err := NewTumblingWindowManager(tumblingTestConfig())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := m.Insert("rich", int64(i), 7); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Insert("rich", 10, 7); err != nil {
		t.Fatal(err)
	}
	w, _ := m.CurrentWindow("rich")
	if got := w.Width(); got != 1 {
		t.Fatalf("rich series next width = %d, want minimum width 1", got)
	}
	if precision, _ := m.LastPrecision("rich"); precision <= 0.95 {
		t.Fatalf("rich series precision = %v, want > 0.95", precision)
	}
}

func TestTumblingManagerRejectsNegativeTrafficMass(t *testing.T) {
	cfg := tumblingTestConfig()
	cfg.Weight = func(string, int64, float64) float64 { return -1 }
	m, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Insert("series", 0, 1); err == nil {
		t.Fatal("negative WeightFunc result was accepted")
	}
}
