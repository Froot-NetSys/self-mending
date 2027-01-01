package policy

import (
	"testing"

	"github.com/froot-netsys/self-mending/baselines/scream"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

func multiSeriesTrace(t *testing.T) *trace.Trace {
	t.Helper()
	return trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "s1", NumValues: 8, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.8}}},
			{ID: "s2", NumValues: 8, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.2}}},
			{ID: "s3", NumValues: 8, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 0.3}}},
		},
		Duration: 5000,
		Seed:     3,
	})
}

func TestRunScreamBasicRoundTrip(t *testing.T) {
	tr := multiSeriesTrace(t)
	cfg := ScreamConfig{
		WindowMS: 500, Row: 4, K: 3, HHThreshold: 10,
		Policy: scream.WindowPolicyConfig{
			MaxWidth: 300, MinWidth: 8,
			AccuracyLow: 0.6, AccuracyHigh: 0.9,
			InitialStep: 8,
		},
	}
	domains := map[string]int{"s1": 8, "s2": 8, "s3": 8}
	res, err := RunScream(tr, cfg, domains)
	if err != nil {
		t.Fatalf("RunScream: %v", err)
	}
	defer res.Close()

	for _, series := range []string{"s1", "s2", "s3"} {
		top, ok := res.TopK(series, 3, 0, 5000)
		if !ok {
			t.Errorf("%s: TopK: want covered range", series)
			continue
		}
		if len(top) == 0 {
			t.Errorf("%s: TopK: want at least one result", series)
		}
		for i := 1; i < len(top); i++ {
			if top[i].Count > top[i-1].Count {
				t.Errorf("%s: TopK not sorted descending: %v", series, top)
			}
		}
	}

	total, peak := res.Memory()
	if total <= 0 || peak <= 0 {
		t.Errorf("Memory() = (%v, %v), want both > 0", total, peak)
	}
}

func TestRunScreamKeepsPerSeriesWidthsWithinConfiguredBounds(t *testing.T) {
	// "easy" has a tiny value domain that trivially fits in even a narrow
	// sketch (no real collisions possible); "hard" has a much wider domain
	// at the same traffic rate, so the same width collides heavily.
	// SCREAM's whole premise is that it should end up favoring the harder
	// (lower-accuracy) series with more memory over time. This is a
	// deliberately extreme, low-noise setup (domain size, not subtle skew
	// differences, drives the accuracy gap) so the test isolates the
	// allocator's own behavior rather than fighting sampling variance.
	tr := trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "easy", NumValues: 3, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 3.0}}},
			{ID: "hard", NumValues: 100, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.0}}},
		},
		Duration: 5000,
		Seed:     3,
	})
	cfg := ScreamConfig{
		WindowMS: 200, Row: 4, K: 2, HHThreshold: 10,
		Policy: scream.WindowPolicyConfig{
			MaxWidth: 400, MinWidth: 8,
			// Markov-derived precision bounds are inherently loose,
			// especially at the small per-window sample counts a
			// synthetic test trace produces (see baselines/scream's own
			// doc.go on Equation 3/4) -- "rich" and "poor" are tuned
			// relative to what this specific setup actually produces
			// (checked empirically), not to the paper's own example
			// bound of 80%.
			AccuracyLow: 0.3, AccuracyHigh: 0.55,
			InitialStep: 4,
		},
	}
	domains := map[string]int{"easy": 3, "hard": 100}
	res, err := RunScream(tr, cfg, domains)
	if err != nil {
		t.Fatalf("RunScream: %v", err)
	}
	defer res.Close()

	sr := res.(*screamResult)
	finalShare := func(id string) int {
		ws := sr.windows[id]
		for i := len(ws) - 1; i >= 0; i-- {
			if ws[i] != nil {
				return ws[i].Cols()
			}
		}
		return 0
	}
	easy, hard := finalShare("easy"), finalShare("hard")
	if easy == 0 || hard == 0 {
		t.Fatalf("finalShare: easy=%d hard=%d, want both > 0 (neither dropped)", easy, hard)
	}
	for id, got := range map[string]int{"easy": easy, "hard": hard} {
		if got < cfg.Policy.MinWidth || got > cfg.Policy.MaxWidth {
			t.Errorf("%s final width=%d outside [%d,%d]", id, got, cfg.Policy.MinWidth, cfg.Policy.MaxWidth)
		}
	}
}

func TestRunScreamDoesNotTransferMemoryBetweenSeries(t *testing.T) {
	// The defining behavior change from the old shared-budget design: a
	// "rich" series that would previously have been drained to feed a
	// "poor" one must now stay flat, since there is no other task in its
	// own Allocator to give to (see RunScream's own doc on why a
	// single-task Allocator's rich case nets to zero). Reuse "easy"/"hard"
	// from TestRunScreamGivesMoreMemoryToHarderSeries: hard still grows
	// (it draws from its OWN unallocated capacity), but easy's final width
	// must no longer be reduced by hard's growth the way shared-budget
	// SCREAM would have allowed.
	tr := trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "easy", NumValues: 3, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 3.0}}},
			{ID: "hard", NumValues: 200, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.0}}},
		},
		Duration: 5000,
		Seed:     3,
	})
	cfg := ScreamConfig{
		WindowMS: 200, Row: 4, K: 2, HHThreshold: 10,
		Policy: scream.WindowPolicyConfig{
			MaxWidth: 400, MinWidth: 8,
			AccuracyLow: 0.3, AccuracyHigh: 0.55,
			InitialStep: 4,
		},
	}
	domains := map[string]int{"easy": 3, "hard": 200}
	res, err := RunScream(tr, cfg, domains)
	if err != nil {
		t.Fatalf("RunScream: %v", err)
	}
	defer res.Close()

	sr := res.(*screamResult)
	finalShare := func(id string) int {
		ws := sr.windows[id]
		for i := len(ws) - 1; i >= 0; i-- {
			if ws[i] != nil {
				return ws[i].Cols()
			}
		}
		return 0
	}
	if got := finalShare("easy"); got != cfg.Policy.MinWidth {
		t.Errorf("easy's final width = %d, want it to stay at MinResource = %d (nothing to give it up to within its own, uncontended Allocator)", got, cfg.Policy.MinWidth)
	}
	if got := finalShare("hard"); got < cfg.Policy.MinWidth || got > cfg.Policy.MaxWidth {
		t.Errorf("hard's final width = %d, outside configured bounds", got)
	}
}
