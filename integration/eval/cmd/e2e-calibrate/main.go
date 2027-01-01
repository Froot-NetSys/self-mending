// e2e-calibrate replays a trace offline into in-process sketch caches, without
// Prometheus, and scores every window against the exact oracle:
//   - -metric replay: the given fixed widths (-reference) and self-mending
//     runs (-sm-specs) once;
//   - -metric targets: a fixed-width grid refined around each error
//     target's worst-case width;
//   - -metric theta: the threshold theta_1m for -theta-count sources per
//     window.
//
// See eval/README.md.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/froot-netsys/self-mending/integration/eval/e2e"
	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

func main() {
	pcaps := flag.String("pcap", "", "comma-separated pcaps (or cache request traces, .csv), replayed back to back as e2e does")
	duration := flag.Duration("duration", 0, "optional bound on the concatenated trace")
	flush := flag.Duration("flush", 100*time.Millisecond, "flow flush interval")
	window := flag.Duration("window", time.Minute, "sketch window = query range")
	k := flag.Int("k", 10, "top-k")
	minCol := flag.Int("min-col", 64, "self_mending init_col when -init-col is 0")
	maxCol := flag.Int("max-col", 4096, "targets: largest fixed width searched")
	dir := flag.String("dir", os.TempDir(), "where the generated sketch-cache YAMLs go")
	metric := flag.String("metric", "replay", "replay: replay -sm-specs and -reference once (calibration.csv, and the ranges CSV with -ranges); targets: size self_mending, cms_eqmem and cms_peak per -targets (bytes) and -rel-targets; theta: print theta_1m for -theta-count")
	bytesTargets := flag.String("targets", "1e6,2e6,5e6", "targets: comma-separated additive targets T (bytes, mean signed error); empty for none")
	bytesControllers := flag.String("bytes-controllers", "default,aligned_ewma", "targets: self_mending controllers replayed per bytes target, at target_error = T x each fraction")
	relTargets := flag.String("rel-targets", "0.01,0.05,0.005", "targets: comma-separated relative targets (mean relative error of the returned true top-k keys); empty for none")
	relControllers := flag.String("rel-controllers", "aligned_ewma", "targets: self_mending controllers per relative target r, at target_error r x (harmonic mean of the exact top-k values) x fraction")
	initCol := flag.Int("init-col", 1024, "targets: self_mending init_col (as e2e -init-col)")
	gridMin := flag.Int("grid-min", 256, "targets: first replay's smallest fixed width")
	gridStep := flag.Int("grid-step", 32, "targets: first replay's fixed widths: -grid-min, -grid-min + this, ... up to -max-col")
	fractions := flag.String("self-mending-fractions", "1,0.5,0.25", "targets: self_mending target_error multipliers per target")
	reference := flag.String("reference", "512,1024,2048", "replay: fixed widths replayed; targets: fixed widths reported at every target")
	refineN := flag.Int("refine", 16, "targets: widths each later replay adds per target inside its cms_peak gap")
	maxReplays := flag.Int("max-replays", 4, "targets: bound on the trace replays")
	exclude := flag.Int("exclude-after-splice", 1, "targets: windows after each capture splice the criterion skips")
	smMaxCol := flag.Int("sm-max-col", 0, "self-mending topk.max_col: total-width cap (0: engine default, twice the fixed CMS cap); set it to the fixed cap for equal largest widths")
	dropAnswers := flag.Bool("drop-answers", false, "keep only each window's answer size, not its keys (results.json then lists no answers): bounds memory on long traces")
	startSpan := flag.Duration("start-span", 0, "the trace's first part (first_capture column): the windows ending within this span of the trace start; 0 uses the first capture")
	outDir := flag.String("out-dir", "", "targets: writes calibration.csv, series-<metric>-<T>.csv and results.json here")
	smSpecs := flag.String("sm-specs", "", "replay, and targets (replacing the per-target controllers and fractions): comma-separated self-mending runs, controller@target_error (e.g. aligned_ewma@1e6)")
	theta := flag.Float64("theta", 0, "per-window threshold theta_1m: score the threshold heavy-hitter query (P6, every source above theta x W/window) from threshold-admitted candidate sets instead of top-k; 0 for top-k")
	thetaCount := flag.Float64("theta-count", 100, "theta: print the theta_1m at which the mean number of sources above it over the trace's windows is this, then exit")
	subSketches := flag.Int("sub-sketches", 4, "self-mending topk.sub_sketches")
	keyMode := flag.String("labels", string(pcapanomaly.LabelsSourceOnly), "src-only or cache-key: the queries group by the source address (pcaps) or the cache key (cache request trace, .csv)")
	heavyHitters := flag.Int("heavy-hitters", -1, "per-window heap capacity: the caches answer from heavy-hitter heaps as the e2e heap arms do; -1 uses (30m / -window) x -k, the e2e default for ranges up to 30m; 0 keeps a full key registry (no heaps)")
	rangesText := flag.String("ranges", "1m,5m,10m,30m", "query ranges W (whole windows): every replayed cache also answers topk over each W at every window end with full coverage, one row per arm, end and W in the ranges CSV; empty for none")
	rangesOut := flag.String("ranges-out", "", "ranges CSV; empty writes ranges.csv in -out-dir; ranges are skipped when there is neither")
	flag.Parse()
	if *pcaps == "" {
		log.Fatal("-pcap is required")
	}
	key := pcapanomaly.LabelMode(*keyMode)
	if !key.SingleKey() {
		log.Fatal("-labels must be src-only or cache-key")
	}
	if *metric == "theta" {
		th, counts, err := e2e.ThetaForTrace(strings.Split(*pcaps, ","), *flush, *duration, *window, *thetaCount)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("theta_1m %.0f: mean %.1f sources above it per window (target %g)\n", th, mean(counts), *thetaCount)
		fmt.Println("window_index,sources_above_theta")
		for i, n := range counts {
			fmt.Printf("%d,%d\n", i, n)
		}
		return
	}
	hh := *heavyHitters
	if hh < 0 {
		hh = int(30*time.Minute / *window) * *k
	}
	switch {
	case *theta > 0:
		log.Printf("threshold query: theta %g per window, threshold-admitted candidate sets", *theta)
	case hh > 0:
		log.Printf("heap answers: heavy_hitters %d per window", hh)
	}
	ranges, err := e2e.ParseRanges(*rangesText, *window)
	if err != nil {
		log.Fatal(err)
	}
	switch {
	case *rangesOut != "":
	case *outDir != "":
		*rangesOut = filepath.Join(*outDir, "ranges.csv")
	default:
		ranges = nil // nowhere to write them
	}
	if len(ranges) > 0 {
		log.Printf("query ranges %v, written to %s", ranges, *rangesOut)
	}
	if *metric == "replay" {
		var sms []e2e.SMSpec
		for _, s := range splitList(*smSpecs) {
			spec, err := e2e.ParseSMSpec(s)
			if err != nil {
				log.Fatal(err)
			}
			sms = append(sms, spec)
		}
		var cols []int
		for _, s := range splitList(*reference) {
			v, err := strconv.Atoi(s)
			if err != nil || v < 2 {
				log.Fatalf("bad -reference width %q", s)
			}
			cols = append(cols, v)
		}
		if *outDir == "" {
			log.Fatalf("-metric %s needs -out-dir", *metric)
		}
		runReplay(e2e.CalibrationConfig{Paths: strings.Split(*pcaps, ","), Duration: *duration, Flush: *flush, Window: *window, K: *k,
			MinCol: *minCol, MaxCol: *maxCol, InitCol: *initCol, ExcludeAfterSplice: *exclude, StartSpan: *startSpan, DropAnswers: *dropAnswers, SMMaxCol: *smMaxCol, Ranges: ranges, HeavyHitters: hh, Theta: *theta, SubSketches: *subSketches, Key: key, Dir: *dir, Logf: log.Printf}, cols, sms, *outDir, *rangesOut)
		return
	}
	if *metric == "targets" {
		fs, err := parseFloats(*fractions)
		if err != nil {
			log.Fatal(err)
		}
		var refs []int
		for _, s := range strings.Split(*reference, ",") {
			if s = strings.TrimSpace(s); s != "" {
				v, err := strconv.Atoi(s)
				if err != nil || v < 2 {
					log.Fatalf("bad -reference width %q", s)
				}
				refs = append(refs, v)
			}
		}
		var tgs []e2e.Target
		for _, m := range []struct{ metric, list string }{{e2e.MetricBytes, *bytesTargets}, {e2e.MetricRelative, *relTargets}} {
			if strings.TrimSpace(m.list) == "" {
				continue
			}
			vs, err := parseFloats(m.list)
			if err != nil {
				log.Fatal(err)
			}
			for _, v := range vs {
				tgs = append(tgs, e2e.Target{Metric: m.metric, Value: v})
			}
		}
		bc, rc := splitList(*bytesControllers), splitList(*relControllers)
		var fixedRuns []e2e.SMSpec
		for _, s := range splitList(*smSpecs) {
			spec, err := e2e.ParseSMSpec(s)
			if err != nil {
				log.Fatal(err)
			}
			fixedRuns = append(fixedRuns, spec)
		}
		runs := func(t e2e.Target, topH float64) []e2e.SMSpec {
			if len(fixedRuns) > 0 {
				return fixedRuns // -sm-specs: the same runs at every target
			}
			var out []e2e.SMSpec
			ctrls := bc
			if t.Metric == e2e.MetricRelative {
				ctrls = rc
			}
			for _, ctl := range ctrls {
				base := t.Value
				if t.Metric == e2e.MetricRelative {
					// The additive overestimate that is r of a typical top-k
					// value, to 3 significant digits.
					base, _ = strconv.ParseFloat(strconv.FormatFloat(t.Value*topH, 'g', 3, 64), 64)
				}
				for _, v := range e2e.Fractions(base, fs) {
					out = append(out, e2e.SMSpec{Controller: ctl, TargetError: v})
				}
			}
			return out
		}
		tc := e2e.TargetConfig{
			CalibrationConfig: e2e.CalibrationConfig{Paths: strings.Split(*pcaps, ","), Duration: *duration, Flush: *flush, Window: *window, K: *k,
				MinCol: *minCol, MaxCol: *maxCol, InitCol: *initCol, ExcludeAfterSplice: *exclude, StartSpan: *startSpan, DropAnswers: *dropAnswers, SMMaxCol: *smMaxCol, Ranges: ranges, HeavyHitters: hh, Theta: *theta, SubSketches: *subSketches, Key: key, Dir: *dir, Logf: log.Printf},
			Targets: tgs, Runs: runs, GridMin: *gridMin, GridStep: *gridStep, RefineWidths: *refineN, MaxReplays: *maxReplays, Reference: refs,
		}
		runTargets(tc, *outDir, *rangesOut)
		return
	}
	log.Fatalf("-metric must be replay, targets or theta, not %q", *metric)
}

func writeCSV(path string, cal e2e.Calibration) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"sketch", "col", "controller", "target_error", "window_end", "first_capture", "excluded", "declined", "mean_rel_error", "max_rel_error",
		"true_key_mean_rel_error", "true_key_max_rel_error", "false_positives", "false_positive_mean_rel_error", "precision", "recall",
		"mean_abs_error_bytes", "mean_signed_error_bytes", "sub_col", "total_cols", "window_sketch_bytes", "reported_unseen_error", "epsilon", "error_envelope", "returned_keys", "true_heavy_hitters", "max_abs_error_bytes"})
	row := func(sketch, col, controller, target string, x e2e.WindowError) {
		s := x.Score
		_ = w.Write([]string{sketch, col, controller, target, x.End.UTC().Format(time.RFC3339), strconv.FormatBool(x.Start), strconv.FormatBool(x.Excluded), strconv.FormatBool(x.Declined),
			g(s.MeanRelativeError), g(s.MaxRelativeError), g(x.TrueRelMean), g(x.TrueRelMax), strconv.Itoa(x.FP), g(x.FPRelMean), g(s.Precision), g(s.Recall),
			g(s.MeanAbsError), g(s.MeanSignedError), strconv.Itoa(x.SubCol), strconv.Itoa(x.Cols), strconv.FormatInt(x.WindowSketchBytes, 10), g(x.Unseen), g(x.Epsilon), g(x.Envelope), strconv.Itoa(x.Returned), strconv.Itoa(x.TrueHH), g(s.MaxAbsError)})
	}
	for col, ws := range cal.CMS {
		for _, x := range ws {
			row("cms", strconv.Itoa(col), "", "", x)
		}
	}
	for spec, ws := range cal.SelfMending {
		for _, x := range ws {
			row("self_mending", "", spec.Controller, g(spec.TargetError), x)
		}
	}
	w.Flush()
	return w.Error()
}

func g(v float64) string {
	if math.IsInf(v, -1) {
		return "-" // the max over no windows
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}

func splitList(list string) []string {
	var out []string
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseFloats(list string) ([]float64, error) {
	var out []float64
	for _, s := range strings.Split(list, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("bad positive number %q", s)
		}
		out = append(out, v)
	}
	return out, nil
}

func mean(xs []int) float64 {
	if len(xs) == 0 {
		return 0
	}
	t := 0
	for _, x := range xs {
		t += x
	}
	return float64(t) / float64(len(xs))
}
