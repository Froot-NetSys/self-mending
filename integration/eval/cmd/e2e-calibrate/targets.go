package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/froot-netsys/self-mending/integration/eval/e2e"
)

// runTargets sizes the arms per target and prints, per target, every
// self-mending run with its cms_eqmem, cms_peak and the reference widths
// (see e2e.TargetConfig).
func runTargets(c e2e.TargetConfig, outDir, rangesOut string) {
	cal, err := e2e.CalibrateTargets(c)
	if err != nil {
		log.Fatal(err)
	}
	writeRanges(rangesOut, cal.Calibration, c.K)
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			log.Fatal(err)
		}
		if err := writeCSV(filepath.Join(outDir, "calibration.csv"), cal.Calibration); err != nil {
			log.Fatal(err)
		}
		if err := writeResultsJSON(filepath.Join(outDir, "results.json"), c, cal); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("criterion: per-window error <= T in every window except the first %d after each capture splice\n", c.ExcludeAfterSplice)
	fmt.Printf("  bytes: mean signed error (returned - true) of the top-%d values; relative: mean relative error of the returned keys in the exact top-%d (false positives reported separately)\n", c.K, c.K)
	fmt.Printf("%d windows, %d replays, %d fixed widths evaluated; self_mending init_col %d; harmonic mean of the exact top-%d values %.0f bytes\n",
		len(cal.ExactTopK), cal.Replays, len(cal.CMS), c.InitCol, c.K, cal.TopH)
	for _, r := range cal.Results {
		t := r.Target
		fmt.Printf("\nT = %s\n", t)
		if r.Peak.Met {
			p := r.PeakFixed
			fmt.Printf("  cms_peak: width %d (threshold in (%d, %d]); sketch bytes per window mean %.0f max %d; %s\n",
				r.Peak.Col, r.Peak.Below, r.Peak.Col, p.MeanBytes, p.MaxBytes, violations(p.Windows, p.Violations))
			best := r.Peak.Col
			for _, col := range r.Peak.Inversions {
				best = min(best, col)
			}
			fmt.Printf("  cms_best: width %d (smallest evaluated width meeting T); cms_safe: width %d (cms_peak)\n", best, r.Peak.Col)
			if len(r.Peak.Inversions) > 0 {
				fmt.Printf("    not monotone: %d widths below %d meet T: %v\n", len(r.Peak.Inversions), r.Peak.Below, r.Peak.Inversions)
			} else {
				fmt.Printf("    monotone over the evaluated widths: every width below %d fails\n", r.Peak.Col)
			}
		} else {
			fmt.Printf("  cms_peak: no evaluated width up to %d meets T\n", r.Peak.Col)
		}
		for _, f := range r.Reference {
			fp, fw, fr := fpStats(f.Windows)
			fmt.Printf("  cms %d: sketch bytes per window mean %.0f; %s; false positives %d in %d windows (mean rel %s)\n", f.Col, f.MeanBytes, violations(f.Windows, f.Violations), fp, fw, g(fr))
		}
		fmt.Println("  self_mending runs:")
		for i, run := range r.Runs {
			mark := ""
			if i == r.Best {
				mark = "  <- smallest memory meeting T"
			}
			ratio := ""
			if r.Peak.Met && r.PeakFixed.MeanBytes > 0 {
				ratio = fmt.Sprintf(" (%.3f x cms_peak)", run.MeanBytes/r.PeakFixed.MeanBytes)
			}
			fp, fw, _ := fpStats(run.Windows)
			fmt.Printf("    %s: cols mean %.1f max %d; sketch bytes per window mean %.0f%s max %d; %s; false positives %d in %d windows; width changes %d reversals %d%s\n",
				run.Spec, run.MeanCols, run.MaxCols, run.MeanBytes, ratio, run.MaxBytes, violations(run.Windows, run.Violations), fp, fw, run.WidthChanges, run.Reversals, mark)
			fmt.Printf("      cms_eqmem %d%s: sketch bytes per window mean %.0f; %s\n", run.EqMem.Col, capped(run.EqMemCapped), run.EqMem.MeanBytes, violations(run.EqMem.Windows, run.EqMem.Violations))
		}
		if r.Best < 0 {
			fmt.Println("    no self_mending run meets T")
		}
		for i, w := range cal.SelfMending[r.Runs[0].Spec] {
			if !w.Excluded {
				continue
			}
			fmt.Printf("  excluded window ending %s:", w.End.UTC().Format(time.RFC3339))
			for _, run := range r.Runs {
				fmt.Printf(" %s %s;", run.Spec, errAt(run.Windows, i, t.Metric))
			}
			fmt.Printf(" cms_peak %s\n", errAt(r.PeakFixed.Windows, i, t.Metric))
		}
		if outDir != "" {
			if err := writeSeries(filepath.Join(outDir, "series-"+t.Metric+"-"+g(t.Value)+".csv"), cal, r); err != nil {
				log.Fatal(err)
			}
		}
	}
}

func fpStats(ws []e2e.WindowError) (fp, windows int, meanRel float64) {
	for _, w := range ws {
		if w.FP > 0 {
			fp += w.FP
			windows++
			meanRel += w.FPRelMean
		}
	}
	if windows > 0 {
		meanRel /= float64(windows)
	}
	return fp, windows, meanRel
}

// violations describes a series' windows above T, or says the width was
// not replayed (-max-replays reached first).
func violations(ws []e2e.WindowError, v e2e.Violations) string {
	if len(ws) == 0 {
		return "not evaluated"
	}
	return fmt.Sprintf("windows > T: %d counted (max %s), %d excluded (max %s)", v.Counted, g(v.MaxCounted), v.Excluded, g(v.MaxExcluded))
}

func capped(c bool) string {
	if c {
		return " (clamped to the fixed-CMS width range)"
	}
	return ""
}

func errAt(ws []e2e.WindowError, i int, metric string) string {
	if i >= len(ws) {
		return "-"
	}
	return g(e2e.WindowErr(ws[i], metric))
}

// writeSeries writes one row per window for a target: every self-mending
// run, every run's cms_eqmem, cms_peak and the reference widths, each with
// its width, sketch bytes, error under the target's metric and false
// positives.
func writeSeries(path string, cal e2e.TargetCalibration, r e2e.TargetResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	type arm struct {
		name string
		ws   []e2e.WindowError
	}
	var arms []arm
	seen := map[int]bool{}
	addCMS := func(prefix string, col int) {
		if !seen[col] {
			seen[col] = true
			arms = append(arms, arm{prefix + strconv.Itoa(col), cal.CMS[col]})
		}
	}
	for _, run := range r.Runs {
		arms = append(arms, arm{"self_mending_" + run.Spec.String(), run.Windows})
	}
	addCMS("cms_peak_", r.Peak.Col)
	for _, run := range r.Runs {
		addCMS("cms_eqmem_", run.EqMem.Col)
	}
	for _, x := range r.Reference {
		addCMS("cms_", x.Col)
	}
	head := []string{"metric", "target", "window_end", "first_capture", "excluded"}
	for _, a := range arms {
		head = append(head, a.name+"_cols", a.name+"_window_sketch_bytes", a.name+"_error", a.name+"_false_positives")
	}
	w := csv.NewWriter(f)
	_ = w.Write(head)
	for i := range cal.ExactTopK {
		var ref e2e.WindowError
		for _, a := range arms {
			if i < len(a.ws) {
				ref = a.ws[i]
				break
			}
		}
		row := []string{r.Target.Metric, g(r.Target.Value), ref.End.UTC().Format(time.RFC3339), strconv.FormatBool(ref.Start), strconv.FormatBool(ref.Excluded)}
		for _, a := range arms {
			if i < len(a.ws) {
				x := a.ws[i]
				row = append(row, strconv.Itoa(x.Cols), strconv.FormatInt(x.WindowSketchBytes, 10), g(e2e.WindowErr(x, r.Target.Metric)), strconv.Itoa(x.FP))
			} else {
				row = append(row, "", "", "", "")
			}
		}
		_ = w.Write(row)
	}
	w.Flush()
	return w.Error()
}

// The per-key results: every window's exact top-k, and per arm each
// window's returned top-k with estimates and true values, plus the
// sketch's own error report (as in the info annotation).
type jsonWindow struct {
	End          string         `json:"end"`
	FirstCapture bool           `json:"first_capture"`
	Excluded     bool           `json:"excluded"`
	Exact        []e2e.KeyValue `json:"exact_topk"`
}

type jsonArmWindow struct {
	Cols                 int            `json:"cols"`
	WindowSketchBytes    int64          `json:"window_sketch_bytes"`
	UnseenError          float64        `json:"unseen_error"`
	Epsilon              float64        `json:"epsilon"`
	ErrorEnvelope        float64        `json:"error_envelope"`
	MeanSignedErrorBytes jsonFloat      `json:"mean_signed_error_bytes"`
	TrueKeyMeanRelError  jsonFloat      `json:"true_key_mean_rel_error"`
	TrueKeyMaxRelError   jsonFloat      `json:"true_key_max_rel_error"`
	FalsePositives       int            `json:"false_positives"`
	Declined             bool           `json:"declined,omitempty"`
	Answer               []e2e.KeyValue `json:"answer"`
}

type jsonArm struct {
	Name        string          `json:"name"`
	Sketch      string          `json:"sketch"` // cms or self_mending
	Col         int             `json:"col,omitempty"`
	Controller  string          `json:"controller,omitempty"`
	TargetError float64         `json:"target_error,omitempty"`
	Roles       []string        `json:"roles"` // e.g. "cms_peak bytes 1e+06", "reference"
	Windows     []jsonArmWindow `json:"windows"`
}

type jsonTargetRun struct {
	Arm          string  `json:"arm"`
	MeanBytes    float64 `json:"mean_window_sketch_bytes"`
	MaxBytes     int64   `json:"max_window_sketch_bytes"`
	MeanCols     float64 `json:"mean_cols"`
	MaxCols      int     `json:"max_cols"`
	Violations   int     `json:"violations"`
	Excluded     int     `json:"excluded_violations"`
	WidthChanges int     `json:"width_changes"`
	Reversals    int     `json:"reversals"`
	EqMemArm     string  `json:"cms_eqmem_arm"`
	EqMemViol    int     `json:"cms_eqmem_violations"`
}

type jsonTarget struct {
	Metric    string          `json:"metric"`
	Value     float64         `json:"value"`
	PeakArm   string          `json:"cms_peak_arm,omitempty"`
	PeakMet   bool            `json:"cms_peak_met"`
	PeakBytes float64         `json:"cms_peak_mean_window_sketch_bytes"`
	BestRun   string          `json:"best_self_mending_arm,omitempty"`
	Runs      []jsonTargetRun `json:"self_mending_runs"`
}

type jsonResults struct {
	Criterion string       `json:"criterion"`
	K         int          `json:"k"`
	Window    string       `json:"window"`
	TopH      float64      `json:"exact_topk_harmonic_mean_bytes"`
	Windows   []jsonWindow `json:"windows"`
	Targets   []jsonTarget `json:"targets"`
	Arms      []jsonArm    `json:"arms"`
}

// jsonFloat encodes +-Inf (a declined window, or no true key returned) as
// null.
type jsonFloat float64

func (f jsonFloat) MarshalJSON() ([]byte, error) {
	if math.IsInf(float64(f), 0) || math.IsNaN(float64(f)) {
		return []byte("null"), nil
	}
	return json.Marshal(float64(f))
}

func cmsArmName(col int) string { return "cms_" + strconv.Itoa(col) }

func writeResultsJSON(path string, c e2e.TargetConfig, cal e2e.TargetCalibration) error {
	out := jsonResults{
		Criterion: fmt.Sprintf("per-window error <= T in every window except the first %d after each capture splice", c.ExcludeAfterSplice),
		K:         c.K, Window: c.Window.String(), TopH: cal.TopH,
	}
	roles := map[string][]string{}
	cmsCols := map[int]bool{}
	for _, col := range c.Reference {
		cmsCols[col] = true
		roles[cmsArmName(col)] = append(roles[cmsArmName(col)], "reference")
	}
	for _, r := range cal.Results {
		tag := r.Target.String()
		jt := jsonTarget{Metric: r.Target.Metric, Value: r.Target.Value, PeakMet: r.Peak.Met, PeakBytes: r.PeakFixed.MeanBytes}
		if r.Peak.Met {
			jt.PeakArm = cmsArmName(r.Peak.Col)
			cmsCols[r.Peak.Col] = true
			roles[jt.PeakArm] = append(roles[jt.PeakArm], "cms_peak "+tag)
		}
		for i, run := range r.Runs {
			name := "self_mending_" + run.Spec.String()
			roles[name] = append(roles[name], "self_mending "+tag)
			eq := cmsArmName(run.EqMem.Col)
			cmsCols[run.EqMem.Col] = true
			roles[eq] = append(roles[eq], "cms_eqmem of "+name+" at "+tag)
			jt.Runs = append(jt.Runs, jsonTargetRun{Arm: name, MeanBytes: run.MeanBytes, MaxBytes: run.MaxBytes, MeanCols: run.MeanCols, MaxCols: run.MaxCols,
				Violations: run.Violations.Counted, Excluded: run.Violations.Excluded, WidthChanges: run.WidthChanges, Reversals: run.Reversals,
				EqMemArm: eq, EqMemViol: run.EqMem.Violations.Counted})
			if i == r.Best {
				jt.BestRun = name
			}
		}
		out.Targets = append(out.Targets, jt)
	}
	windows := func(ws []e2e.WindowError) []jsonArmWindow {
		out := make([]jsonArmWindow, len(ws))
		for i, w := range ws {
			out[i] = jsonArmWindow{Cols: w.Cols, WindowSketchBytes: w.WindowSketchBytes, UnseenError: w.Unseen, Epsilon: w.Epsilon, ErrorEnvelope: w.Envelope,
				MeanSignedErrorBytes: jsonFloat(w.Score.MeanSignedError), TrueKeyMeanRelError: jsonFloat(w.TrueRelMean), TrueKeyMaxRelError: jsonFloat(w.TrueRelMax),
				FalsePositives: w.FP, Declined: w.Declined, Answer: w.Answer}
		}
		return out
	}
	var specs []e2e.SMSpec
	for spec := range cal.SelfMending {
		specs = append(specs, spec)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].String() < specs[j].String() })
	var ref []e2e.WindowError
	for _, spec := range specs {
		ws := cal.SelfMending[spec]
		ref = ws
		name := "self_mending_" + spec.String()
		out.Arms = append(out.Arms, jsonArm{Name: name, Sketch: "self_mending", Controller: spec.Controller, TargetError: spec.TargetError, Roles: roles[name], Windows: windows(ws)})
	}
	cols := make([]int, 0, len(cmsCols))
	for col := range cmsCols {
		cols = append(cols, col)
	}
	sort.Ints(cols)
	for _, col := range cols {
		ws := cal.CMS[col]
		if len(ws) == 0 {
			continue
		}
		ref = ws
		out.Arms = append(out.Arms, jsonArm{Name: cmsArmName(col), Sketch: "cms", Col: col, Roles: roles[cmsArmName(col)], Windows: windows(ws)})
	}
	for i, ex := range cal.ExactTopK {
		jw := jsonWindow{Exact: ex}
		if i < len(ref) {
			jw.End, jw.FirstCapture, jw.Excluded = ref[i].End.UTC().Format(time.RFC3339), ref[i].Start, ref[i].Excluded
		}
		out.Windows = append(out.Windows, jw)
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
