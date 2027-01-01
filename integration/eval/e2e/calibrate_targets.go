package e2e

import (
	"fmt"
	"math"
	"sort"
)

// Error metrics a target bounds, per window.
const (
	// MetricBytes is the mean signed error (returned - true) over the
	// returned top-k keys, in bytes: the additive overestimate
	// self-mending's target_error bounds.
	MetricBytes = "bytes"
	// MetricRelative is the mean relative error over the returned keys that
	// are in the exact top-k; returned keys outside it are false positives,
	// reported separately (WindowError.FP).
	MetricRelative = "relative"
)

// WindowErr is w's error under metric; a declined window is +Inf.
func WindowErr(w WindowError, metric string) float64 {
	if w.Declined {
		return math.Inf(1)
	}
	if metric == MetricRelative {
		return w.TrueRelMean
	}
	return w.Score.MeanSignedError
}

// Target is one error target and the self-mending replays sized for it.
type Target struct {
	Metric string  // MetricBytes or MetricRelative
	Value  float64 // T: bytes, or a relative error
	// Runs are the self-mending replays compared at this target; the first
	// run of each controller is its primary run (cms_eqmem and the
	// cms_peak ratio refer to it).
	Runs []SMSpec
}

func (t Target) String() string {
	return fmt.Sprintf("%s %g", t.Metric, t.Value)
}

// TargetConfig sizes the arms against error targets. A window meets T when
// its error (Target.Metric) is at most T. The criterion "meets T" over a
// trace is that every window except the Excluded ones (the first
// ExcludeAfterSplice windows after each capture splice) meets it.
//
// Per target it compares each self-mending run with fixed widths:
//   - cms_eqmem: the width equal to the run's mean total columns, so both
//     hold as many counters on average;
//   - cms_peak: the smallest width w such that every evaluated width >= w
//     meets T;
//   - the Reference widths.
type TargetConfig struct {
	CalibrationConfig
	Targets []Target
	// Runs builds a target's self-mending runs once the oracle is known
	// (topH is the harmonic mean of the exact top-k values over every
	// window); nil keeps Target.Runs.
	Runs func(t Target, topH float64) []SMSpec
	// GridMin and GridStep are the first replay's width grid: GridMin,
	// GridMin+GridStep, ... up to MaxCol (GridMin 0 means GridStep).
	GridMin, GridStep int
	// RefineWidths is how many widths each later replay adds per target,
	// evenly spaced strictly between that target's largest failing width
	// below cms_peak and cms_peak. Replays stop when no target has a gap
	// and every cms_eqmem width is evaluated.
	RefineWidths int
	MaxReplays   int   // bound on the replays, the first included
	Reference    []int // fixed widths reported at every target (added to the grid)
}

// Violations counts a series' windows above T.
type Violations struct {
	Counted, Excluded       int     // windows above T, not excluded / excluded
	Windows                 int     // counted (not excluded) windows
	MaxCounted, MaxExcluded float64 // largest error among those windows (all of them, not only violating)
}

// violationsOf scores ws against t.
func violationsOf(ws []WindowError, metric string, t float64) Violations {
	v := Violations{MaxCounted: math.Inf(-1), MaxExcluded: math.Inf(-1)}
	for _, w := range ws {
		e := WindowErr(w, metric)
		if w.Excluded {
			v.MaxExcluded = math.Max(v.MaxExcluded, e)
			if e > t {
				v.Excluded++
			}
			continue
		}
		v.Windows++
		v.MaxCounted = math.Max(v.MaxCounted, e)
		if e > t {
			v.Counted++
		}
	}
	return v
}

// meets is the criterion: no counted window above T.
func meets(ws []WindowError, t Target) bool {
	return len(ws) > 0 && violationsOf(ws, t.Metric, t.Value).Counted == 0
}

// PeakSearch is cms_peak for one target over the evaluated widths.
type PeakSearch struct {
	Col int  // smallest evaluated width such that every evaluated width >= it meets T
	Met bool // false when the widest evaluated width fails
	// Below is the largest evaluated width below Col that fails (0 if none):
	// the true threshold lies in (Below, Col] among evaluated widths.
	Below int
	// Inversions are evaluated widths below Below that meet T: widths where
	// meeting T is not monotone in the width. Empty means every evaluated
	// width below Col fails.
	Inversions []int
}

// peakSearch finds cms_peak among the evaluated widths. Meeting T need not
// be monotone in the width (hash collisions differ per width), so it is the
// smallest width above every failing one, not the smallest passing one.
func peakSearch(cms map[int][]WindowError, t Target) PeakSearch {
	cols := sortedCols(cms)
	var p PeakSearch
	if len(cols) == 0 {
		return p
	}
	pass := make([]bool, len(cols))
	for i, col := range cols {
		pass[i] = meets(cms[col], t)
	}
	i := len(cols)
	for i > 0 && pass[i-1] {
		i--
	}
	if i == len(cols) {
		p.Col = cols[len(cols)-1]
		p.Below = p.Col
		return p
	}
	p.Col, p.Met = cols[i], true
	if i > 0 {
		p.Below = cols[i-1]
		for j := 0; j < i-1; j++ {
			if pass[j] {
				p.Inversions = append(p.Inversions, cols[j])
			}
		}
	}
	return p
}

// refine returns up to n widths evenly spaced strictly between lo and hi.
func refine(lo, hi, n int) []int {
	var out []int
	if n <= 0 || hi-lo < 2 {
		return out
	}
	gap := hi - lo
	for j := 1; j <= n; j++ {
		col := lo + int(math.Round(float64(j)*float64(gap)/float64(n+1)))
		if col > lo && col < hi && (len(out) == 0 || col != out[len(out)-1]) {
			out = append(out, col)
		}
	}
	return out
}

// eqMemCol is the fixed width with the series' mean total columns, rounded
// to the nearest integer (a fixed CMS takes any integer width) and clamped
// to [minCol, maxCol]; capped reports a clamp.
func eqMemCol(ws []WindowError, minCol, maxCol int) (col int, capped bool) {
	mean, _ := colStats(ws)
	col = int(math.Round(mean))
	switch {
	case col > maxCol:
		return maxCol, true
	case col < minCol:
		return minCol, true
	}
	return col, false
}

// colStats is the mean and max total columns over the answered windows.
func colStats(ws []WindowError) (mean float64, max int) {
	n := 0
	for _, w := range ws {
		if w.Cols == 0 {
			continue
		}
		mean += float64(w.Cols)
		if w.Cols > max {
			max = w.Cols
		}
		n++
	}
	if n > 0 {
		mean /= float64(n)
	}
	return mean, max
}

// byteStats is the mean and max WindowSketchBytes over all windows.
func byteStats(ws []WindowError) (mean float64, max int64) {
	for _, w := range ws {
		mean += float64(w.WindowSketchBytes)
		if w.WindowSketchBytes > max {
			max = w.WindowSketchBytes
		}
	}
	if len(ws) > 0 {
		mean /= float64(len(ws))
	}
	return mean, max
}

func sortedCols(cms map[int][]WindowError) []int {
	cols := make([]int, 0, len(cms))
	for col := range cms {
		cols = append(cols, col)
	}
	sort.Ints(cols)
	return cols
}

// widthChanges counts the width changes and direction reversals of ws.
func widthChanges(ws []WindowError) (changes, reversals int) {
	prev, dir := 0, 0
	for _, w := range ws {
		if w.Cols == 0 {
			continue
		}
		if prev != 0 && w.Cols != prev {
			changes++
			d := 1
			if w.Cols < prev {
				d = -1
			}
			if dir != 0 && d != dir {
				reversals++
			}
			dir = d
		}
		prev = w.Cols
	}
	return changes, reversals
}

// Fractions returns T times each fraction, 1 first, deduplicated, by
// decreasing value.
func Fractions(t float64, fractions []float64) []float64 {
	out := []float64{t}
	for _, f := range fractions {
		v := t * f
		dup := false
		for _, x := range out {
			dup = dup || x == v
		}
		if !dup && v > 0 {
			out = append(out, v)
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(out)))
	return out
}

// FixedResult is one fixed width against a target.
type FixedResult struct {
	Col        int
	Windows    []WindowError
	MeanBytes  float64
	MaxBytes   int64
	Violations Violations
}

// SelfMendingRun summarizes one self-mending replay against a target.
type SelfMendingRun struct {
	Spec       SMSpec
	Windows    []WindowError
	MeanCols   float64
	MaxCols    int
	MeanBytes  float64
	MaxBytes   int64
	Violations Violations
	// WidthChanges counts windows whose width differs from the previous
	// window's; Reversals counts changes whose direction is opposite to the
	// previous change (grow then shrink, or shrink then grow): the
	// controller oscillating.
	WidthChanges, Reversals int
	EqMem                   FixedResult
	EqMemCapped             bool // the mean was clamped to the fixed-CMS width range
}

// TargetResult is the outcome for one target.
type TargetResult struct {
	Target Target
	// Runs are the target's self-mending runs in Target.Runs order; Best
	// indexes the one with the smallest mean sketch bytes that meets T, or
	// is -1.
	Runs      []SelfMendingRun
	Best      int
	Peak      PeakSearch
	PeakFixed FixedResult
	Reference []FixedResult
}

// TargetCalibration is the outcome of CalibrateTargets.
type TargetCalibration struct {
	Calibration
	Results []TargetResult
	Replays int
	TopH    float64 // harmonic mean of the exact top-k values over every window
}

// fixedMinCol is the smallest width a fixed-CMS cache accepts.
const fixedMinCol = 2

// CalibrateTargets runs the target sizing (see TargetConfig). The first
// replay holds the width grid, the reference widths and every self-mending
// run; each later one adds every run's cms_eqmem width (once known) and
// RefineWidths widths inside each target's remaining (Below, Col] gap.
func CalibrateTargets(c TargetConfig) (TargetCalibration, error) {
	if len(c.Targets) == 0 || c.GridStep <= 0 || c.MaxCol < c.GridStep {
		return TargetCalibration{}, fmt.Errorf("target calibration needs targets and 0 < grid step <= max col")
	}
	if c.MaxReplays <= 0 {
		c.MaxReplays = 4
	}
	logf := c.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	cal, oracle, ends, err := prepareCalibration(c.CalibrationConfig)
	if err != nil {
		return TargetCalibration{Calibration: cal}, err
	}
	out := TargetCalibration{Calibration: cal}
	var inv float64
	n := 0
	for _, end := range ends {
		for _, x := range oracle.TopK(c.K, end.Add(-c.Window), end) {
			if x.Bytes > 0 {
				inv += 1 / float64(x.Bytes)
				n++
			}
		}
	}
	if n > 0 {
		out.TopH = float64(n) / inv
	}
	targets := append([]Target(nil), c.Targets...)
	var sms []SMSpec
	seen := map[SMSpec]bool{}
	for i := range targets {
		if c.Runs != nil {
			targets[i].Runs = c.Runs(targets[i], out.TopH)
		}
		for _, s := range targets[i].Runs {
			if _, done := out.SelfMending[s]; !seen[s] && !done {
				seen[s] = true
				sms = append(sms, s)
			}
		}
	}
	logf("calibration: harmonic mean of the exact top-%d values %g bytes", c.K, out.TopH)
	if c.GridMin <= 0 {
		c.GridMin = c.GridStep
	}
	var widths []int
	for col := c.GridMin; col <= c.MaxCol; col += c.GridStep {
		widths = append(widths, col)
	}
	widths = dedupe(append(widths, c.Reference...), out.CMS)
	for out.Replays < c.MaxReplays {
		if len(widths) > 0 || len(sms) > 0 {
			if err := out.replay(c.CalibrationConfig, oracle, ends, widths, sms); err != nil {
				return out, err
			}
		} else {
			break
		}
		out.Replays++
		sms, widths = nil, nil
		for _, ws := range out.SelfMending {
			col, _ := eqMemCol(ws, fixedMinCol, c.MaxCol)
			widths = append(widths, col)
		}
		for _, t := range targets {
			p := peakSearch(out.CMS, t)
			if p.Met {
				lo := p.Below
				if lo == 0 {
					lo = fixedMinCol - 1
				}
				widths = append(widths, refine(lo, p.Col, c.RefineWidths)...)
			}
			logf("calibration: %s after replay %d: cms_peak %+v", t, out.Replays, p)
		}
		widths = dedupe(widths, out.CMS)
	}
	for _, t := range targets {
		out.Results = append(out.Results, out.result(t, c.Reference, c.MaxCol))
	}
	return out, nil
}

func (cal *TargetCalibration) fixed(col int, t Target) FixedResult {
	f := FixedResult{Col: col, Windows: cal.CMS[col]}
	f.MeanBytes, f.MaxBytes = byteStats(f.Windows)
	f.Violations = violationsOf(f.Windows, t.Metric, t.Value)
	return f
}

func (cal *TargetCalibration) result(t Target, reference []int, maxCol int) TargetResult {
	r := TargetResult{Target: t, Best: -1}
	for _, spec := range t.Runs {
		run := SelfMendingRun{Spec: spec, Windows: cal.SelfMending[spec]}
		run.MeanCols, run.MaxCols = colStats(run.Windows)
		run.MeanBytes, run.MaxBytes = byteStats(run.Windows)
		run.Violations = violationsOf(run.Windows, t.Metric, t.Value)
		run.WidthChanges, run.Reversals = widthChanges(run.Windows)
		col, capped := eqMemCol(run.Windows, fixedMinCol, maxCol)
		run.EqMem, run.EqMemCapped = cal.fixed(col, t), capped
		if run.Violations.Counted == 0 && len(run.Windows) > 0 && (r.Best < 0 || run.MeanBytes < r.Runs[r.Best].MeanBytes) {
			r.Best = len(r.Runs)
		}
		r.Runs = append(r.Runs, run)
	}
	r.Peak = peakSearch(cal.CMS, t)
	r.PeakFixed = cal.fixed(r.Peak.Col, t)
	for _, col := range reference {
		r.Reference = append(r.Reference, cal.fixed(col, t))
	}
	return r
}
