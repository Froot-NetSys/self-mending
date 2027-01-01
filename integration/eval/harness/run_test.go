package harness

import (
	"math"
	"testing"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

func TestRunFigure1EndToEnd(t *testing.T) {
	tr := trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "s1", NumValues: 16, IntervalMS: 5, Phases: []trace.SkewPhase{
				{Duration: 3000, Skew: 2.0},
				{Duration: 3000, Skew: 0.5}, // skew changes partway through, matching the adaptive-sizing story
			}},
			{ID: "s2", NumValues: 16, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.2}}},
		},
		Duration: 6000,
		Seed:     11,
	})

	cfg := Config{
		Trace:             tr,
		Domains:           map[string]int{"s1": 16, "s2": 16},
		WindowMS:          500,
		Row:               4,
		K:                 3,
		HeavyHitters:      8,
		HHPrecisionTarget: 0.9,
		ScreamHHThreshold: 10,
		QueryWindowCounts: []int{1, 4, 12},
	}
	budgets := []BudgetLevel{
		{Name: "narrow", Col: 8, RelativeErrorTarget: 0.2},
		{Name: "wide", Col: 32, RelativeErrorTarget: 0.05},
	}

	rows, err := RunFigure1(cfg, budgets)
	if err != nil {
		t.Fatalf("RunFigure1: %v", err)
	}
	if len(rows) == 0 {
		t.Fatal("RunFigure1: want at least one scored row")
	}

	seen := map[string]bool{}
	seenHH := map[string]bool{}
	seenScreamEstimate := false
	seenIMC21Estimate := false
	endpoints := map[int]bool{}
	budgetCols := map[string]int{"narrow": 8, "wide": 32}
	for _, r := range rows {
		seen[r.Policy] = true
		if r.Task == "threshold-hh" {
			seenHH[r.Policy] = true
		}
		if r.Policy == "scream" && r.QueryWindows == 1 && r.HasEstimatedHHPrecision {
			seenScreamEstimate = true
		}
		if r.Policy == "imc21" && r.HasEstimatedErrorBound && r.HasErrorBoundEvaluation && r.EstimatedErrorBound >= 0 && r.ActualErrorBound >= 0 && r.ErrorBoundCoverage >= 0 && r.ErrorBoundCoverage <= 1 {
			seenIMC21Estimate = true
		}
		if r.Policy != "imc21" && r.HasEstimatedErrorBound {
			t.Errorf("policy %q unexpectedly reported an IMC21 error bound", r.Policy)
		}
		endpoints[r.QueryEndWindow] = true
		if r.Policy == "scream" && r.Task == "top-k" && !math.IsNaN(r.FreqError) {
			t.Errorf("SCREAM top-k row FreqError = %v, want NaN because generic point-query error is unsupported", r.FreqError)
		}
		if r.Task == "top-k" && (r.TotalCount <= 0 || r.TopKRelativeError < 0) {
			t.Errorf("row %+v: invalid total count/relative top-k error", r)
		}
		if r.Policy != "scream" && r.FreqError < 0 || r.TopKError < 0 {
			t.Errorf("row %+v: want non-negative errors", r)
		}
		if r.TopKPrecision < 0 || r.TopKPrecision > 1 || r.TopKRecall < 0 || r.TopKRecall > 1 {
			t.Errorf("row %+v: precision/recall out of [0,1]", r)
		}
		if r.TotalMemory <= 0 || r.PeakMemory <= 0 {
			t.Errorf("row %+v: want positive memory", r)
		}
		if r.PeakMemory < r.TotalMemory {
			t.Errorf("row %+v: whole-run peak memory < queried-range memory", r)
		}
		if r.RelativeErrorTarget <= 0 || r.HHPrecisionTarget != 0.9 {
			t.Errorf("row %+v: missing shared targets", r)
		}
		if r.QueryWindows == 1 && r.TotalMemory > float64(cfg.Row*budgetCols[r.Budget]) {
			t.Errorf("row %+v: query memory exceeds shared width cap", r)
		}
	}
	if len(endpoints) < 2 {
		t.Fatalf("want rolling query endpoints, got %v", endpoints)
	}
	for _, r := range rows {
		if r.Task != "top-k" && r.Task != "threshold-hh" {
			t.Fatalf("unexpected task %q", r.Task)
		}
	}
	for _, name := range PolicyNames {
		if !seen[name] {
			t.Errorf("no rows scored for policy %q", name)
		}
		if !seenHH[name] {
			t.Errorf("no threshold-HH rows scored for policy %q", name)
		}
	}
	if !seenScreamEstimate {
		t.Error("no single-window SCREAM Equation 5 estimate was recorded")
	}
	if !seenIMC21Estimate {
		t.Error("no IMC21 posterior batch error bound was recorded")
	}

	// A wider budget should generally give lower (or equal) frequency
	// error than a narrower one for the same policy/series/range -- a weak,
	// robust sanity check on the whole pipeline rather than a tight bound,
	// since individual (series, range) points can still be noisy.
	avgErr := func(policyName, budget string) (sum float64, n int) {
		for _, r := range rows {
			if r.Policy == policyName && r.Budget == budget && r.Task == "top-k" {
				sum += r.FreqError
				n++
			}
		}
		return sum, n
	}
	for _, name := range PolicyNames {
		if name == "scream" {
			continue
		}
		narrowSum, narrowN := avgErr(name, "narrow")
		wideSum, wideN := avgErr(name, "wide")
		if narrowN == 0 || wideN == 0 {
			t.Errorf("%s: missing rows at one budget (narrowN=%d wideN=%d)", name, narrowN, wideN)
			continue
		}
		if wideSum/float64(wideN) > narrowSum/float64(narrowN) {
			t.Errorf("%s: mean FreqError at 'wide' budget (%v) > at 'narrow' (%v), want wide <= narrow", name, wideSum/float64(wideN), narrowSum/float64(narrowN))
		}
	}
}
