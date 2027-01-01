package trace

import (
	"math"
	"math/rand"
	"testing"
)

func TestGenerateDeterministic(t *testing.T) {
	cfg := GenConfig{
		Series: []SeriesSpec{
			{ID: "s1", NumValues: 10, IntervalMS: 5, Phases: []SkewPhase{{Duration: 1000, Skew: 1.2}}},
		},
		Duration: 500,
		Seed:     42,
	}
	a := Generate(cfg)
	b := Generate(cfg)
	sa, sb := a.Series["s1"], b.Series["s1"]
	if len(sa) != len(sb) || len(sa) == 0 {
		t.Fatalf("len(a)=%d len(b)=%d, want equal and nonzero", len(sa), len(sb))
	}
	for i := range sa {
		if sa[i] != sb[i] {
			t.Fatalf("sample %d differs: %v vs %v (Generate must be deterministic for a fixed seed)", i, sa[i], sb[i])
		}
	}
}

func TestGenerateDifferentSeriesDiffer(t *testing.T) {
	cfg := GenConfig{
		Series: []SeriesSpec{
			{ID: "s1", NumValues: 20, IntervalMS: 5, Phases: []SkewPhase{{Duration: 1000, Skew: 1.5}}},
			{ID: "s2", NumValues: 20, IntervalMS: 5, Phases: []SkewPhase{{Duration: 1000, Skew: 1.5}}},
		},
		Duration: 1000,
		Seed:     1,
	}
	tr := Generate(cfg)
	s1, s2 := tr.Series["s1"], tr.Series["s2"]
	same := true
	for i := range s1 {
		if s1[i].Value != s2[i].Value {
			same = false
			break
		}
	}
	if same {
		t.Error("two series with different IDs produced identical value sequences; want independent randomness per series")
	}
}

func TestGenerateRespectsIntervalAndDuration(t *testing.T) {
	cfg := GenConfig{
		Series: []SeriesSpec{
			{ID: "s1", NumValues: 5, IntervalMS: 10, Phases: []SkewPhase{{Duration: 1000, Skew: 1}}},
		},
		Duration: 105,
		Seed:     1,
	}
	tr := Generate(cfg)
	s := tr.Series["s1"]
	wantN := 11 // t = 0, 10, ..., 100
	if len(s) != wantN {
		t.Fatalf("len(samples) = %d, want %d", len(s), wantN)
	}
	for i, samp := range s {
		if samp.T != int64(i)*10 {
			t.Errorf("sample %d: T = %d, want %d", i, samp.T, int64(i)*10)
		}
		if samp.Value < 0 || samp.Value >= 5 {
			t.Errorf("sample %d: Value = %v, want in [0,5)", i, samp.Value)
		}
	}
}

func TestGenerateExactPointsPerWindow(t *testing.T) {
	tr := Generate(GenConfig{
		Series: []SeriesSpec{{ID: "s1", NumValues: 7, PointsPerWindow: 1000, WindowMS: 20,
			Phases: []SkewPhase{{Duration: 40, Skew: 1}}}},
		Duration: 40, Seed: 3,
	})
	samples := tr.Series["s1"]
	if len(samples) != 2000 {
		t.Fatalf("len(samples) = %d, want 2000", len(samples))
	}
	for w := int64(0); w < 2; w++ {
		counts := tr.TrueCounts("s1", w*20, (w+1)*20)
		var total uint64
		for _, count := range counts {
			total += count
		}
		if total != 1000 {
			t.Errorf("window %d total = %d, want 1000", w, total)
		}
	}
}

func TestZipfDistUniformWhenSkewZero(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	dist := newZipfDist(4, 0)
	counts := make([]int, 4)
	const n = 40000
	for i := 0; i < n; i++ {
		counts[dist.sample(rng)]++
	}
	// s=0 -> uniform: each bucket should land near n/4, loosely bounded.
	for i, c := range counts {
		frac := float64(c) / n
		if math.Abs(frac-0.25) > 0.03 {
			t.Errorf("bucket %d: fraction = %v, want close to 0.25 (uniform, s=0)", i, frac)
		}
	}
}

func TestZipfDistSkewedConcentratesOnLowIndex(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	dist := newZipfDist(10, 2.0)
	counts := make([]int, 10)
	const n = 20000
	for i := 0; i < n; i++ {
		counts[dist.sample(rng)]++
	}
	if counts[0] <= counts[9] {
		t.Errorf("counts[0]=%d, counts[9]=%d; want value 0 (rank 1) heavily favored over value 9 under skew=2", counts[0], counts[9])
	}
	// Value 0 alone should dominate under this much skew.
	if float64(counts[0])/n < 0.5 {
		t.Errorf("counts[0]/n = %v, want > 0.5 under strong skew", float64(counts[0])/n)
	}
}

func TestPhaseAtCyclesAndSelectsCorrectPhase(t *testing.T) {
	phases := []SkewPhase{{Duration: 100, Skew: 1}, {Duration: 50, Skew: 2}}
	total := int64(150)
	cases := []struct {
		t    int64
		want int
	}{
		{0, 0}, {99, 0}, {100, 1}, {149, 1},
		{150, 0}, {250, 1}, // second cycle (250 % 150 = 100, in phase 1)
	}
	for _, c := range cases {
		if got := phaseAt(phases, total, c.t); got != c.want {
			t.Errorf("phaseAt(t=%d) = %d, want %d", c.t, got, c.want)
		}
	}
}
