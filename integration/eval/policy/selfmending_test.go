package policy

import (
	"testing"

	sm "github.com/froot-netsys/self-mending"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

type constantWidthPolicy struct{ col int }

func (p constantWidthPolicy) NextCol(sm.WindowStats) int { return p.col }

func smallTrace(t *testing.T) *trace.Trace {
	t.Helper()
	tr := trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "s1", NumValues: 8, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.5}}},
		},
		Duration: 5000,
		Seed:     1,
	})
	return tr
}

// retainCfg is a SelfMendingConfig whose Retain covers the whole 5000ms/
// 500ms = 10-window smallTrace, so a query over the full range is always
// fully covered -- otherwise MergeRange happily merges whatever's still
// retained without signaling partial coverage (that's LookUp/covers' job,
// which TumblingWindowManager doesn't expose publicly; see selfmending.go's
// doc). A query range that outlives Retain would otherwise silently
// undershoot, which looks identical to a real bug -- as these tests found
// out empirically before this comment existed.
func retainCfg() SelfMendingConfig {
	return SelfMendingConfig{WindowMS: 500, Row: 4, InitCol: 8, MaxCol: 4096, Retain: 12, GlobalMinCMSCol: 8, HeavyHitters: 8}
}

func TestRunSelfMendingBasicRoundTrip(t *testing.T) {
	tr := smallTrace(t)
	res, err := RunSelfMending(tr, retainCfg(), Const(constantWidthPolicy{8}), map[string]int{"s1": 8})
	if err != nil {
		t.Fatalf("RunSelfMending: %v", err)
	}
	defer res.Close()

	top, ok := res.TopK("s1", 3, 0, 5000)
	if !ok {
		t.Fatal("TopK: want covered range")
	}
	if len(top) == 0 {
		t.Fatal("TopK: want at least one result from a skewed distribution")
	}
	for i := 1; i < len(top); i++ {
		if top[i].Count > top[i-1].Count {
			t.Errorf("TopK not sorted descending: %v", top)
		}
	}

	// Estimate for the top-ranked value must be >= its true count (CMS
	// never undershoots).
	truth := tr.TrueCounts("s1", 0, 5000)
	est, ok := res.Estimate("s1", top[0].Value, 0, 5000)
	if !ok {
		t.Fatal("Estimate: want covered range")
	}
	if est < float64(truth[top[0].Value]) {
		t.Errorf("Estimate(%v) = %v, want >= true count %v", top[0].Value, est, truth[top[0].Value])
	}

	total, peak := res.Memory()
	if total <= 0 || peak <= 0 {
		t.Errorf("Memory() = (%v, %v), want both > 0", total, peak)
	}
	if peak < total {
		t.Errorf("peak (%v) < total/mean (%v), want peak >= mean", peak, total)
	}
	candidates, peakCandidates := res.CandidateMemory()
	if candidates <= 0 || peakCandidates < candidates {
		t.Errorf("CandidateMemory() = (%v, %v), want positive peak >= mean", candidates, peakCandidates)
	}
	if hh, ok := res.HeavyHitters("s1", 10, 0, 5000); !ok || len(hh) == 0 {
		t.Errorf("HeavyHitters() = (%v, %v), want heap-discovered results", hh, ok)
	}
}

func TestRunSelfMendingUncoveredRange(t *testing.T) {
	tr := smallTrace(t)
	res, err := RunSelfMending(tr, retainCfg(), Const(constantWidthPolicy{8}), map[string]int{"s1": 8})
	if err != nil {
		t.Fatalf("RunSelfMending: %v", err)
	}
	defer res.Close()

	if _, ok := res.Estimate("s1", 0, 100000, 200000); ok {
		t.Error("Estimate on a far-future, never-inserted range: want uncovered (false)")
	}
	if _, ok := res.Estimate("unknown-series", 0, 0, 5000); ok {
		t.Error("Estimate on unknown series: want uncovered (false)")
	}
	if _, ok := res.Estimate("s1", 0, 500, 500); ok {
		t.Error("Estimate on an empty half-open range: want uncovered (false)")
	}
}

func TestRunSelfMendingQueryExcludesWindowAtExclusiveEnd(t *testing.T) {
	// The integration Result API uses [mint, maxt), while self-mending's
	// MergeRange API uses an inclusive upper bound. Put the same key in adjacent
	// windows so accidentally merging the window beginning at maxt is visible in
	// both its point estimate and its TopK score.
	tr := &trace.Trace{
		Series: map[string][]trace.Sample{
			"s1": {
				{T: 1, Value: 7},
				{T: 11, Value: 7}, {T: 12, Value: 7}, {T: 13, Value: 7},
				{T: 14, Value: 7}, {T: 15, Value: 7}, {T: 16, Value: 7},
				{T: 17, Value: 7},
			},
		},
		Duration: 20,
	}
	cfg := SelfMendingConfig{
		WindowMS: 10, Row: 4, InitCol: 64, MaxCol: 64,
		Retain: 2, GlobalMinCMSCol: 8, HeavyHitters: 1,
	}
	res, err := RunSelfMending(tr, cfg, Const(constantWidthPolicy{64}), map[string]int{"s1": 1})
	if err != nil {
		t.Fatalf("RunSelfMending: %v", err)
	}
	defer res.Close()

	est, ok := res.Estimate("s1", 7, 0, 10)
	if !ok || est != 1 {
		t.Fatalf("Estimate over [0,10) = (%v, %v), want (1, true)", est, ok)
	}
	top, ok := res.TopK("s1", 1, 0, 10)
	if !ok || len(top) != 1 || top[0].Value != 7 || top[0].Count != 1 {
		t.Fatalf("TopK over [0,10) = (%v, %v), want [{Value:7 Count:1}], true", top, ok)
	}

	est, ok = res.Estimate("s1", 7, 0, 20)
	if !ok || est != 8 {
		t.Fatalf("Estimate over [0,20) = (%v, %v), want (8, true)", est, ok)
	}
}

func TestTrueErrorPolicyUsesActualError(t *testing.T) {
	tr := smallTrace(t)
	var te *TrueErrorPolicy
	adapt := func(series string) sm.AdaptPolicy {
		te = NewTrueErrorPolicy(sm.NewProportionalErrController(1.0, 0.25, 4), series, tr, 500)
		return te
	}
	cfg := SelfMendingConfig{WindowMS: 500, Row: 4, InitCol: 8, MaxCol: 4096, Retain: 12, GlobalMinCMSCol: 8, HeavyHitters: 8}
	res, err := RunSelfMending(tr, cfg, adapt, map[string]int{"s1": 8})
	if err != nil {
		t.Fatalf("RunSelfMending: %v", err)
	}
	defer res.Close()

	// Bind must have been wired automatically by RunSelfMending.
	if te.manager == nil {
		t.Error("TrueErrorPolicy.manager is nil; want RunSelfMending to have Bind'ed it")
	}

	if _, ok := res.TopK("s1", 3, 0, 5000); !ok {
		t.Error("TopK: want covered range after a true-error-controlled run")
	}
}

func TestSelfMendingDefaultAdaptsWidth(t *testing.T) {
	// With a nil Adapt, TumblingWindowManager falls back to its own
	// built-in default controller (self-mending's real behavior, not this
	// package's FixedSized/TrueError wrappers) -- confirm a run still produces
	// usable, covered results end to end.
	tr := smallTrace(t)
	cfg := SelfMendingConfig{WindowMS: 500, Row: 4, InitCol: 8, MaxCol: 4096, Retain: 12, GlobalMinCMSCol: 8, HeavyHitters: 8}
	res, err := RunSelfMending(tr, cfg, Const(nil), map[string]int{"s1": 8})
	if err != nil {
		t.Fatalf("RunSelfMending: %v", err)
	}
	defer res.Close()
	if _, ok := res.TopK("s1", 3, 0, 5000); !ok {
		t.Error("TopK: want covered range with self-mending's own default AdaptPolicy")
	}
}

func TestConstAdaptFactoryReturnsSameValueForAnySeries(t *testing.T) {
	p := constantWidthPolicy{16}
	f := Const(p)
	if f("a") != f("b") {
		t.Error("Const's factory should return the same policy value regardless of series")
	}
}
