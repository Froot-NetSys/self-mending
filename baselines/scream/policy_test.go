package scream

import "testing"

func testPolicy() *WindowPolicy {
	return NewWindowPolicy(WindowPolicyConfig{
		MinWidth: 10, MaxWidth: 1000,
		AccuracyLow: 0.8, AccuracyHigh: 0.95,
		InitialStep: 10,
	})
}

func TestWindowPolicyGrowsAndShrinks(t *testing.T) {
	p := testPolicy()
	if got := p.NextWidth(100, 0.5); got != 110 {
		t.Fatalf("poor next width = %d, want 110", got)
	}
	if got := p.NextWidth(110, 0.99); got != 105 {
		t.Fatalf("rich after direction change = %d, want 105", got)
	}
}

func TestWindowPolicyAcceleratesInSameDirection(t *testing.T) {
	p := testPolicy()
	w := p.NextWidth(100, 0.5)
	w = p.NextWidth(w, 0.5)
	if w != 130 {
		t.Fatalf("two poor windows produce width %d, want 130", w)
	}
	w = p.NextWidth(w, 0.5)
	if w != 170 {
		t.Fatalf("three poor windows produce width %d, want 170", w)
	}
}

func TestWindowPolicyMiddleHolds(t *testing.T) {
	p := testPolicy()
	if got := p.NextWidth(100, 0.9); got != 100 {
		t.Fatalf("middle accuracy width = %d, want 100", got)
	}
}

func TestWindowPolicyClamps(t *testing.T) {
	p := testPolicy()
	if got := p.NextWidth(999, 0); got != 1000 {
		t.Fatalf("growth clamp = %d, want 1000", got)
	}
	p = testPolicy()
	if got := p.NextWidth(10, 1); got != 10 {
		t.Fatalf("shrink clamp = %d, want 10", got)
	}
}

func TestWindowPoliciesAreIndependent(t *testing.T) {
	a, b := testPolicy(), testPolicy()
	aw := a.NextWidth(100, 0.1)
	aw = a.NextWidth(aw, 0.1) // accelerate only A
	if got := b.NextWidth(100, 0.1); got != 110 {
		t.Fatalf("series B inherited series A state: got %d, want 110", got)
	}
	if aw != 130 {
		t.Fatalf("series A width = %d, want 130", aw)
	}
}
