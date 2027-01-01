package e2e

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestDedupe(t *testing.T) {
	done := map[int][]WindowError{512: nil, 768: nil}
	if got := dedupe([]int{512, 640, 640, 896}, done); len(got) != 2 || got[0] != 640 || got[1] != 896 {
		t.Fatalf("dedupe = %v", got)
	}
}

// TestReplayOnASmallTrace replays two tiny pcaps once and checks the
// windows and the first-capture flags.
func TestReplayOnASmallTrace(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.pcap"), filepath.Join(dir, "b.pcap")
	var ts []time.Time
	for i := 0; i < 600; i++ {
		ts = append(ts, t0.Add(time.Duration(i)*500*time.Millisecond))
	}
	writePcap(t, a, 1, ts...)
	writePcap(t, b, 2, ts...)
	cal, err := ReplayOnce(CalibrationConfig{Paths: []string{a, b}, Flush: 100 * time.Millisecond, Window: time.Minute, K: 3, MinCol: 64, MaxCol: 256, Dir: dir}, []int{64}, []SMSpec{{TargetError: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	// One source per capture: every window is answered exactly.
	for _, w := range cal.CMS[64] {
		if w.Declined || w.Score.MeanRelativeError != 0 {
			t.Fatalf("window %+v", w)
		}
	}
	if !cal.StartEnd.Equal(cal.Trace.FileStarts[1]) || len(cal.CMS[64]) != 9 || len(cal.SelfMending[SMSpec{TargetError: 1000}]) != 9 {
		t.Fatalf("start end %s, %d cms windows, %d self-mending windows", cal.StartEnd, len(cal.CMS[64]), len(cal.SelfMending[SMSpec{TargetError: 1000}]))
	}
	starts := 0
	for _, w := range cal.CMS[64] {
		if w.Start {
			starts++
		}
	}
	if starts != 4 {
		t.Fatalf("%d windows in the first capture, want 4", starts)
	}
}

func TestExcludedWindowsAreTheFirstAfterEachSplice(t *testing.T) {
	var ends []time.Time
	for i := 1; i <= 10; i++ {
		ends = append(ends, t0.Add(time.Duration(i)*time.Minute))
	}
	// Capture 1 starts mid-window 3 (ends at 3m); capture 2 exactly at the
	// 7m boundary, so its first window ends at 8m.
	starts := []time.Time{t0, t0.Add(2*time.Minute + 30*time.Second), t0.Add(7 * time.Minute)}
	got := excludedWindows(ends, starts, 1)
	want := []bool{false, false, true, false, false, false, false, true, false, false}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("n=1: excluded = %v", got)
		}
	}
	got = excludedWindows(ends, starts, 2)
	if !got[2] || !got[3] || !got[7] || !got[8] || got[4] || got[9] {
		t.Fatalf("n=2: excluded = %v", got)
	}
	if got := excludedWindows(ends, starts[:1], 1); got[0] || got[2] {
		t.Fatalf("one capture: excluded = %v", got)
	}
	if got := excludedWindows(ends, starts, 0); got[2] {
		t.Fatalf("n=0: excluded = %v", got)
	}
}

func signed(es ...float64) []WindowError {
	ws := make([]WindowError, len(es))
	for i, e := range es {
		ws[i] = WindowError{Score: Score{MeanSignedError: e}}
	}
	return ws
}

func TestAdditiveCriterionSkipsOnlyExcludedWindows(t *testing.T) {
	ws := signed(10, 30, 50, 20)
	ws[2].Excluded = true
	v := violationsOf(ws, MetricBytes, 25)
	if v.Counted != 1 || v.Excluded != 1 || v.MaxCounted != 30 || v.MaxExcluded != 50 {
		t.Fatalf("violations = %+v", v)
	}
	if meets(ws, Target{Metric: MetricBytes, Value: 25}) || !meets(ws, Target{Metric: MetricBytes, Value: 30}) {
		t.Fatal("T=25 must fail on the counted 30, T=30 must pass despite the excluded 50")
	}
	ws[1].Declined = true
	if meets(ws, Target{Metric: MetricBytes, Value: 1e18}) || meets(nil, Target{Metric: MetricBytes, Value: 1}) {
		t.Fatal("a declined window or an empty series never meets T")
	}
}

func TestPeakSearchIsTheSmallestWidthAboveEveryFailure(t *testing.T) {
	cms := map[int][]WindowError{
		128: signed(90),
		256: signed(40), // passes, but 384 fails: an inversion
		384: signed(60),
		512: signed(45),
		640: signed(30),
	}
	p := peakSearch(cms, Target{Metric: MetricBytes, Value: 50})
	if !p.Met || p.Col != 512 || p.Below != 384 || len(p.Inversions) != 1 || p.Inversions[0] != 256 {
		t.Fatalf("peak = %+v", p)
	}
	if p := peakSearch(cms, Target{Metric: MetricBytes, Value: 100}); !p.Met || p.Col != 128 || p.Below != 0 || len(p.Inversions) != 0 {
		t.Fatalf("all pass: %+v", p)
	}
	if p := peakSearch(cms, Target{Metric: MetricBytes, Value: 10}); p.Met || p.Col != 640 {
		t.Fatalf("none pass: %+v", p)
	}
	if got := refine(384, 512, 3); len(got) != 3 || got[0] != 416 || got[1] != 448 || got[2] != 480 {
		t.Fatalf("refine = %v", got)
	}
	if got := refine(10, 13, 8); len(got) != 2 || got[0] != 11 || got[1] != 12 {
		t.Fatalf("refine of a small gap = %v", got)
	}
	if got := refine(10, 11, 8); len(got) != 0 {
		t.Fatalf("refine of a closed gap = %v", got)
	}
}

func TestEqMemColRoundsTheMeanTotalColumns(t *testing.T) {
	ws := []WindowError{{Cols: 1024}, {Cols: 2048}, {Cols: 2048}, {Declined: true}}
	if col, capped := eqMemCol(ws, 2, 4096); col != 1707 || capped {
		t.Fatalf("eqmem = %d capped %v", col, capped) // mean 1706.67
	}
	if col, capped := eqMemCol([]WindowError{{Cols: 8192}}, 2, 4096); col != 4096 || !capped {
		t.Fatalf("eqmem above the fixed maximum = %d capped %v", col, capped)
	}
}

// TestCalibrateTargetsOnASmallTrace runs the target sizing end to end for a
// bytes and a relative target, and checks the memory accounting: a
// window's total columns times the rows (5) times 8 bytes, summed over the
// retained windows, is SketchBytes.
func TestCalibrateTargetsOnASmallTrace(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.pcap"), filepath.Join(dir, "b.pcap")
	var ts []time.Time
	for i := 0; i < 600; i++ {
		ts = append(ts, t0.Add(time.Duration(i)*500*time.Millisecond))
	}
	writePcap(t, a, 1, ts...)
	writePcap(t, b, 2, ts...)
	c := TargetConfig{
		CalibrationConfig: CalibrationConfig{Paths: []string{a, b}, Flush: 100 * time.Millisecond, Window: time.Minute, K: 3,
			MaxCol: 256, InitCol: 256, ExcludeAfterSplice: 1, Dir: dir},
		Targets: []Target{{Metric: MetricBytes, Value: 1000}, {Metric: MetricRelative, Value: 0.01}},
		Runs: func(tg Target, topH float64) []SMSpec {
			if tg.Metric == MetricRelative {
				return []SMSpec{{Controller: "aligned_ewma", TargetError: tg.Value * topH}}
			}
			return []SMSpec{{TargetError: 1000}, {TargetError: 500}}
		},
		GridStep: 128, RefineWidths: 2, Reference: []int{200},
	}
	cal, err := CalibrateTargets(c)
	if err != nil {
		t.Fatal(err)
	}
	if cal.TopH <= 0 || len(cal.ExactTopK) != 9 || len(cal.ExactTopK[0]) != 1 {
		t.Fatalf("topH %g, exact windows %d", cal.TopH, len(cal.ExactTopK))
	}
	r := cal.Results[0]
	if len(r.Runs) != 2 || r.Runs[0].Spec.TargetError != 1000 || r.Runs[1].Spec.TargetError != 500 || r.Best < 0 {
		t.Fatalf("self-mending runs %d, best %d", len(r.Runs), r.Best)
	}
	sm := r.Runs[0]
	// One source per capture: every width answers exactly, so cms_peak is
	// a refined width below the grid, and self-mending halves from 256
	// toward its minimum width.
	if !r.Peak.Met || r.Peak.Col >= 128 || sm.Violations.Counted != 0 || sm.MaxCols != 256 || sm.MeanCols >= 256 {
		t.Fatalf("peak %+v, self-mending violations %+v, columns mean %g max %d", r.Peak, sm.Violations, sm.MeanCols, sm.MaxCols)
	}
	if len(r.Reference) != 1 || r.Reference[0].Col != 200 || len(r.Reference[0].Windows) != 9 {
		t.Fatalf("reference %+v", r.Reference)
	}
	excluded := 0
	for _, w := range sm.Windows {
		if w.Excluded {
			excluded++
		}
		if len(w.Answer) == 0 || w.Answer[0].Est != w.Answer[0].True || w.FP != 0 || w.TrueRelMean != 0 {
			t.Fatalf("window answer %+v, fp %d, rel %g", w.Answer, w.FP, w.TrueRelMean)
		}
	}
	if excluded != 1 {
		t.Fatalf("%d excluded windows, want 1 (one splice)", excluded)
	}
	w := cal.CMS[256][len(cal.CMS[256])-1]
	if w.Cols != 256 || w.WindowSketchBytes != 8*5*256 {
		t.Fatalf("cms 256 window: cols %d, sketch bytes per window %d, want %d", w.Cols, w.WindowSketchBytes, 8*5*256)
	}
	if sm.EqMem.Col != int(math.Round(sm.MeanCols)) || len(sm.EqMem.Windows) == 0 || sm.WidthChanges != 1 || sm.Reversals != 0 {
		t.Fatalf("eqmem %d with %d windows; width changes %d reversals %d", sm.EqMem.Col, len(sm.EqMem.Windows), sm.WidthChanges, sm.Reversals)
	}
	rel := cal.Results[1]
	if len(rel.Runs) != 1 || rel.Runs[0].Spec.Controller != "aligned_ewma" || rel.Runs[0].Violations.Counted != 0 || !rel.Peak.Met {
		t.Fatalf("relative target: %+v", rel.Runs)
	}
}

func TestTrueRelErrorsSeparateFalsePositives(t *testing.T) {
	answer := []KeyValue{{Key: "a", Est: 110, True: 100}, {Key: "b", Est: 60, True: 50}, {Key: "x", Est: 40, True: 10}, {Key: "y", Est: 5, True: 0}}
	mean, max, fp, fpMean := trueRelErrors(answer, map[string]bool{"a": true, "b": true, "c": true})
	if math.Abs(mean-0.15) > 1e-12 || math.Abs(max-0.2) > 1e-12 || fp != 2 || !math.IsInf(fpMean, 1) {
		t.Fatalf("mean %g max %g fp %d fpMean %g", mean, max, fp, fpMean)
	}
	if mean, _, fp, _ := trueRelErrors(answer[2:3], map[string]bool{"a": true}); !math.IsInf(mean, 1) || fp != 1 {
		t.Fatalf("no true key: mean %g fp %d", mean, fp)
	}
	ws := []WindowError{{TrueRelMean: 0.02, Score: Score{MeanSignedError: 5}}, {TrueRelMean: 0.004}}
	if v := violationsOf(ws, MetricRelative, 0.01); v.Counted != 1 || v.MaxCounted != 0.02 {
		t.Fatalf("relative violations %+v", v)
	}
}

func TestWidthChangesCountsOscillation(t *testing.T) {
	ws := []WindowError{{Cols: 512}, {Cols: 1024}, {Cols: 1024}, {Cols: 512}, {}, {Cols: 1024}, {Cols: 2048}}
	if c, r := widthChanges(ws); c != 4 || r != 2 {
		t.Fatalf("changes %d reversals %d, want 4 and 2", c, r)
	}
	if got := Fractions(1e6, []float64{0.5, 1, 0.25}); len(got) != 3 || got[0] != 1e6 || got[1] != 5e5 || got[2] != 2.5e5 {
		t.Fatalf("targets %v", got)
	}
}

// TestReplayWithControllerFloor: an "aligned_ewma:min=N" run never gets a
// window narrower than N total columns after the first.
func TestReplayWithControllerFloor(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.pcap")
	var ts []time.Time
	for i := 0; i < 600; i++ {
		ts = append(ts, t0.Add(time.Duration(i)*500*time.Millisecond))
	}
	writePcap(t, a, 1, ts...)
	c := CalibrationConfig{Paths: []string{a}, Flush: 100 * time.Millisecond, Window: time.Minute, K: 3, MinCol: 64, MaxCol: 4096, InitCol: 1024, Dir: dir}
	free, floored := SMSpec{Controller: "aligned_ewma", TargetError: 1e12}, SMSpec{Controller: "aligned_ewma:min=768", TargetError: 1e12}
	cal, err := ReplayOnce(c, nil, []SMSpec{free, floored})
	if err != nil {
		t.Fatal(err)
	}
	f, g := cal.SelfMending[free], cal.SelfMending[floored]
	if f[len(f)-1].Cols >= 768 {
		t.Fatalf("without a floor the width should shrink below 768: %d", f[len(f)-1].Cols)
	}
	for i, w := range g[1:] {
		if w.Cols < 768 {
			t.Fatalf("window %d: %d columns, below the floor", i+1, w.Cols)
		}
	}
}
