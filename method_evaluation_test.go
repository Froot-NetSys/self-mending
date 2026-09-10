package self_mending

import (
	"encoding/csv"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestMethodEvaluation is an opt-in, reproducible accuracy/memory evaluation.
// It writes machine-readable CSV plus two dependency-free SVG figures. Keeping
// it in this package lets the evaluator compare the measured unseen error with
// the actual collision overcount at the routed sub-sketch.
func TestMethodEvaluation(t *testing.T) {
	if os.Getenv("RUN_METHOD_EVAL") != "1" {
		t.Skip("set RUN_METHOD_EVAL=1 to run the method evaluation")
	}

	n := envInt("EVAL_N", 1_000_000)
	support := envInt("EVAL_SUPPORT", 1_000_000)
	zipfS := envFloat("EVAL_ZIPF_S", 1.5)
	widths := evalIntList(t, "EVAL_COLUMNS", envString("EVAL_COLUMNS", "1024,2048,4096,8192"))
	subSketchCounts := evalIntList(t, "EVAL_SUBSKETCHES", envString("EVAL_SUBSKETCHES", "2,4,8"))
	outDir := envString("EVAL_OUTPUT_DIR", "docs/evaluation")
	if n < 1 || support < 2 || zipfS <= 1 {
		t.Fatalf("invalid workload: n=%d support=%d zipf_s=%g", n, support, zipfS)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	stream, truth := evalStream(n, support, zipfS, 645235432)
	var results []methodEvalResult
	for _, subSketches := range subSketchCounts {
		if subSketches < 2 || subSketches%2 != 0 {
			t.Fatalf("sub-sketch count=%d must be even and at least 2", subSketches)
		}
		for _, columns := range widths {
			if columns%subSketches != 0 || columns/subSketches < CM_MIN_COL_NO {
				t.Fatalf("columns=%d must be divisible by %d and provide at least %d columns per sub-sketch", columns, subSketches, CM_MIN_COL_NO)
			}
			for _, factory := range evaluationFactories(columns, subSketches) {
				result := runMethodEvaluation(t, factory, stream, truth)
				result.Columns = columns
				result.SubSketches = subSketches
				result.MemoryUsageBytes = measureFactoryMemory(t, factory)
				results = append(results, result)
				t.Logf("method=%s subsketches=%d columns=%d mean_rel=%.6g p99_rel=%.6g actual_unseen=%.6g estimated_unseen=%.6g memory_kib=%.1f",
					result.Method, subSketches, columns, result.MeanRelativeError, result.P99RelativeError,
					result.ActualUnseenError, result.EstimatedUnseenError, float64(result.MemoryUsageBytes)/1024)
			}
		}
	}

	if err := writeEvaluationCSV(filepath.Join(outDir, "results.csv"), results); err != nil {
		t.Fatal(err)
	}
	if err := writeAccuracyMemorySVG(filepath.Join(outDir, "accuracy-memory.svg"), results); err != nil {
		t.Fatal(err)
	}
	if err := writeUnseenSVG(filepath.Join(outDir, "unseen-error.svg"), results); err != nil {
		t.Fatal(err)
	}
	if err := writeEvaluationSummary(filepath.Join(outDir, "README.md"), n, support, zipfS, results); err != nil {
		t.Fatal(err)
	}
}

type evaluationSketch struct {
	name       string
	update     func(string)
	estimate   func(string) float64
	unseen     func() (float64, bool)
	close      func()
	actualEWMA float64
}

type evaluationFactory struct {
	name string
	new  func(*testing.T) evaluationSketch
}

type methodEvalResult struct {
	Method                  string
	SubSketches             int
	Columns                 int
	MemoryUsageBytes        int64
	MeanRelativeError       float64
	P99RelativeError        float64
	MaxRelativeError        float64
	ActualUnseenError       float64
	EstimatedUnseenError    float64
	UnseenAbsoluteError     float64
	UnseenEstimateRatio     float64
	UnseenEstimateAvailable bool
}

func evaluationFactories(columns, subSketches int) []evaluationFactory {
	globalMin := CM_MIN_COL_NO * subSketches
	base := func(t *testing.T, policy ProbePolicy) SelfMendingCountMinSketch {
		s, err := NewSelfMeasuringCountMinSketchWithProbePolicy(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin, policy, 22)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return []evaluationFactory{
		{name: "fixed-cms", new: func(t *testing.T) evaluationSketch {
			s, err := NewCountMinSketch(CM_ROW_NO, columns, testSeed, CM_MIN_COL_NO)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"fixed-cms", func(k string) { s.CMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return 0, false }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "cyclic-next", new: func(t *testing.T) evaluationSketch {
			s := base(t, ProbeCyclicNext)
			return evaluationSketch{"cyclic-next", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "random-other", new: func(t *testing.T) evaluationSketch {
			s := base(t, ProbeRandomOther)
			return evaluationSketch{"random-other", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "scaled-random-other", new: func(t *testing.T) evaluationSketch {
			s := base(t, ProbeRandomOther)
			return evaluationSketch{"scaled-random-other", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, s.ScaledAvgUnseenError, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "scaled-cyclic", new: func(t *testing.T) evaluationSketch {
			s, err := NewScaledUnseenErrorCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"scaled-cyclic", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, s.ScaledAvgUnseenError, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "paired", new: func(t *testing.T) evaluationSketch {
			s, err := NewPairedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"paired", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "scaled-paired", new: func(t *testing.T) evaluationSketch {
			s, err := NewPairedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"scaled-paired", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, s.ScaledAvgUnseenError, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "cyclic-interleaved", new: func(t *testing.T) evaluationSketch {
			s, err := NewCyclicInterleavedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"cyclic-interleaved", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "scaled-cyclic-interleaved", new: func(t *testing.T) evaluationSketch {
			s, err := NewCyclicInterleavedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"scaled-cyclic-interleaved", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, s.ScaledAvgUnseenError, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "round-robin-interleaved", new: func(t *testing.T) evaluationSketch {
			s, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"round-robin-interleaved", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "scaled-round-robin-interleaved", new: func(t *testing.T) evaluationSketch {
			s, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"scaled-round-robin-interleaved", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, s.ScaledAvgUnseenError, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "random-column (no subsketch, Ting's)", new: func(t *testing.T) evaluationSketch {
			s, err := NewRandomProbeSelfMendingCountMinSketch(CM_ROW_NO, columns, testSeed, 22, CM_MIN_COL_NO)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"random-column (no subsketch, Ting's)", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.AvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
	}
}

func runMethodEvaluation(t *testing.T, factory evaluationFactory, stream []string, truth map[string]uint64) methodEvalResult {
	t.Helper()
	s := factory.new(t)
	defer s.close()
	seen := make(map[string]uint64, len(truth))
	var actualSum float64
	for i, key := range stream {
		seen[key]++
		s.update(key)
		actual := s.estimate(key) - float64(seen[key])
		if actual < -1e-9 {
			t.Fatalf("%s underestimated %q by %g", s.name, key, actual)
		}
		actualSum += actual
		s.actualEWMA = updateEWMA(s.actualEWMA, actual, uint64(i+1))
	}
	report := evalMapError(t, s.estimate, truth, 1)
	estimated, available := s.unseen()
	actual := actualSum / float64(len(stream))
	ratio := 0.0
	if actual != 0 {
		ratio = estimated / actual
	}
	return methodEvalResult{
		Method: s.name, MeanRelativeError: report.meanRel, P99RelativeError: report.p99Rel,
		MaxRelativeError: report.maxRel, ActualUnseenError: actual, EstimatedUnseenError: estimated,
		UnseenAbsoluteError: math.Abs(estimated - actual), UnseenEstimateRatio: ratio,
		UnseenEstimateAvailable: available,
	}
}

func measureFactoryMemory(t *testing.T, factory evaluationFactory) int64 {
	return perSketchHeap(t, 32, func() func() {
		s := factory.new(t)
		return s.close
	})
}

func evalStream(n, support int, s float64, seed int64) ([]string, map[string]uint64) {
	keys := make([]string, support)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	rng := rand.New(rand.NewSource(seed))
	zipf := rand.NewZipf(rng, s, 1, uint64(support-1))
	stream := make([]string, n)
	truth := make(map[string]uint64)
	for i := range stream {
		stream[i] = keys[zipf.Uint64()]
		truth[stream[i]]++
	}
	return stream, truth
}

func evalIntList(t *testing.T, name, value string) []int {
	t.Helper()
	var widths []int
	for _, part := range strings.Split(value, ",") {
		width, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			t.Fatalf("invalid %s value %q", name, part)
		}
		widths = append(widths, width)
	}
	sort.Ints(widths)
	return widths
}

func writeEvaluationCSV(path string, results []methodEvalResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"method", "sub_sketches", "total_columns", "memory_usage_bytes", "mean_relative_error", "p99_relative_error", "max_relative_error", "actual_unseen_error", "estimated_unseen_error", "unseen_absolute_error", "unseen_estimate_ratio", "available"})
	for _, r := range results {
		_ = w.Write([]string{r.Method, strconv.Itoa(r.SubSketches), strconv.Itoa(r.Columns), strconv.FormatInt(r.MemoryUsageBytes, 10), fmt.Sprintf("%.9g", r.MeanRelativeError), fmt.Sprintf("%.9g", r.P99RelativeError), fmt.Sprintf("%.9g", r.MaxRelativeError), fmt.Sprintf("%.9g", r.ActualUnseenError), fmt.Sprintf("%.9g", r.EstimatedUnseenError), fmt.Sprintf("%.9g", r.UnseenAbsoluteError), fmt.Sprintf("%.9g", r.UnseenEstimateRatio), strconv.FormatBool(r.UnseenEstimateAvailable)})
	}
	w.Flush()
	return w.Error()
}

func writeAccuracyMemorySVG(path string, results []methodEvalResult) error {
	return writeFacetedMemorySVG(path, "Accuracy vs memory usage", "mean relative error", results,
		func(r methodEvalResult) (float64, bool) { return r.MeanRelativeError, true })
}

func writeUnseenSVG(path string, results []methodEvalResult) error {
	return writeFacetedMemorySVG(path, "Unseen-error calibration vs memory usage", "|estimate / actual - 1|", results,
		func(r methodEvalResult) (float64, bool) {
			return math.Abs(r.UnseenEstimateRatio - 1), r.UnseenEstimateAvailable && r.ActualUnseenError != 0
		})
}

func writeFacetedMemorySVG(path, title, yLabel string, results []methodEvalResult, metric func(methodEvalResult) (float64, bool)) error {
	const width, height = 1320, 570
	const left, right, top, bottom, gap = 85.0, 25.0, 55.0, 90.0, 35.0
	subCounts := make([]int, 0)
	seenSubCounts := map[int]bool{}
	var maxX, maxY float64
	for _, r := range results {
		if !seenSubCounts[r.SubSketches] {
			seenSubCounts[r.SubSketches] = true
			subCounts = append(subCounts, r.SubSketches)
		}
		if value, ok := metric(r); ok {
			maxX = math.Max(maxX, float64(r.MemoryUsageBytes)/1024)
			maxY = math.Max(maxY, value)
		}
	}
	sort.Ints(subCounts)
	if maxX == 0 {
		maxX = 1
	}
	if maxY == 0 {
		maxY = 1
	}
	panelW := (float64(width) - left - right - gap*float64(len(subCounts)-1)) / float64(len(subCounts))
	plotH := float64(height) - top - bottom
	colors := map[string]string{
		"fixed-cms": "#666666", "cyclic-next": "#0072B2", "random-other": "#D55E00",
		"scaled-random-other": "#A63D00", "scaled-cyclic": "#009E73", "paired": "#CC79A7",
		"scaled-paired": "#8E4A78", "cyclic-interleaved": "#E69F00", "scaled-cyclic-interleaved": "#9C6B00",
		"round-robin-interleaved": "#56B4E9", "scaled-round-robin-interleaved": "#306F91",
		"random-column (no subsketch, Ting's)": "#000000",
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect width="100%%" height="100%%" fill="white"/><style>text{font-family:sans-serif;fill:#222}.axis{stroke:#555}.grid{stroke:#ddd}.dot{stroke:#222;stroke-width:1}.line{fill:none;stroke-width:1.5;opacity:.65}</style>`, width, height, width, height)
	fmt.Fprintf(&b, `<text x="%d" y="28" text-anchor="middle" font-size="20">%s (lower is better)</text>`, width/2, title)
	for panel, subCount := range subCounts {
		x0 := left + float64(panel)*(panelW+gap)
		fmt.Fprintf(&b, `<text x="%.1f" y="48" text-anchor="middle" font-size="14">sub-sketches = %d</text>`, x0+panelW/2, subCount)
		for i := 0; i <= 4; i++ {
			x := x0 + panelW*float64(i)/4
			y := top + plotH - plotH*float64(i)/4
			fmt.Fprintf(&b, `<line class="grid" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/><line class="grid" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/><text x="%.1f" y="%.1f" text-anchor="middle" font-size="10">%.0f</text>`, x, top, x, top+plotH, x0, y, x0+panelW, y, x, top+plotH+17, maxX*float64(i)/4)
			if panel == 0 {
				fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="end" font-size="10">%.3g</text>`, x0-7, y+4, maxY*float64(i)/4)
			}
		}
		fmt.Fprintf(&b, `<line class="axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/><line class="axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, x0, top+plotH, x0+panelW, top+plotH, x0, top, x0, top+plotH)
		byMethod := map[string][]methodEvalResult{}
		for _, r := range results {
			if r.SubSketches == subCount {
				if _, ok := metric(r); ok {
					byMethod[r.Method] = append(byMethod[r.Method], r)
				}
			}
		}
		for method, points := range byMethod {
			sort.Slice(points, func(i, j int) bool { return points[i].MemoryUsageBytes < points[j].MemoryUsageBytes })
			var coordinates strings.Builder
			for _, r := range points {
				value, _ := metric(r)
				x := x0 + panelW*(float64(r.MemoryUsageBytes)/1024)/maxX
				y := top + plotH - plotH*value/maxY
				fmt.Fprintf(&coordinates, "%.1f,%.1f ", x, y)
			}
			fmt.Fprintf(&b, `<polyline class="line" points="%s" stroke="%s"/>`, coordinates.String(), colors[method])
			for _, r := range points {
				value, _ := metric(r)
				x := x0 + panelW*(float64(r.MemoryUsageBytes)/1024)/maxX
				y := top + plotH - plotH*value/maxY
				fmt.Fprintf(&b, `<circle class="dot" cx="%.1f" cy="%.1f" r="4" fill="%s"><title>%s; N=%d; columns=%d; memory=%.1f KiB; value=%.6g</title></circle>`, x, y, colors[method], method, subCount, r.Columns, float64(r.MemoryUsageBytes)/1024, value)
			}
		}
	}
	orderedMethods := []string{
		"fixed-cms", "cyclic-next", "scaled-cyclic", "random-other",
		"scaled-random-other", "paired", "scaled-paired", "cyclic-interleaved",
		"scaled-cyclic-interleaved", "round-robin-interleaved",
		"scaled-round-robin-interleaved", "random-column (no subsketch, Ting's)",
	}
	presentMethods := map[string]bool{}
	for _, r := range results {
		if _, ok := metric(r); ok {
			presentMethods[r.Method] = true
		}
	}
	methods := make([]string, 0, len(orderedMethods))
	for _, method := range orderedMethods {
		if presentMethods[method] {
			methods = append(methods, method)
		}
	}
	legendY := float64(height) - 60
	for i, method := range methods {
		x := left + float64(i%4)*285
		y := legendY + float64(i/4)*20
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="4" fill="%s"/><text x="%.1f" y="%.1f" font-size="11">%s</text>`, x, y, colors[method], x+9, y+4, method)
	}
	fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="13">memory usage per active sketch (KiB)</text><text transform="translate(18 %.1f) rotate(-90)" text-anchor="middle" font-size="13">%s</text></svg>`, width/2, height-62, top+plotH/2, yLabel)
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeScatterSVG(path, title, xLabel, yLabel string, results []methodEvalResult, xValue, yValue func(methodEvalResult) float64, diagonal bool) error {
	const width, height = 980, 620
	const left, right, top, bottom = 100.0, 30.0, 55.0, 85.0
	var maxX, maxY float64
	for _, r := range results {
		maxX = math.Max(maxX, xValue(r))
		maxY = math.Max(maxY, yValue(r))
	}
	if maxX == 0 {
		maxX = 1
	}
	if maxY == 0 {
		maxY = 1
	}
	plotW, plotH := float64(width)-left-right, float64(height)-top-bottom
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d"><rect width="100%%" height="100%%" fill="white"/><style>text{font-family:sans-serif;fill:#222}.axis{stroke:#555}.grid{stroke:#ddd}.dot{stroke:#222;stroke-width:1}</style>`, width, height, width, height)
	fmt.Fprintf(&b, `<text x="%d" y="30" text-anchor="middle" font-size="20">%s</text>`, width/2, title)
	for i := 0; i <= 5; i++ {
		x := left + plotW*float64(i)/5
		y := top + plotH - plotH*float64(i)/5
		fmt.Fprintf(&b, `<line class="grid" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/><line class="grid" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/><text x="%.1f" y="%.1f" text-anchor="middle" font-size="11">%.3g</text><text x="%.1f" y="%.1f" text-anchor="end" font-size="11">%.3g</text>`, x, top, x, top+plotH, left, y, left+plotW, y, x, top+plotH+18, maxX*float64(i)/5, left-8, y+4, maxY*float64(i)/5)
	}
	fmt.Fprintf(&b, `<line class="axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/><line class="axis" x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f"/>`, left, top+plotH, left+plotW, top+plotH, left, top, left, top+plotH)
	if diagonal {
		limit := math.Min(maxX, maxY)
		x2 := left + plotW*limit/maxX
		y2 := top + plotH - plotH*limit/maxY
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#888" stroke-dasharray="6 4"/>`, left, top+plotH, x2, y2)
	}
	colors := []string{"#0072B2", "#D55E00", "#009E73", "#CC79A7", "#E69F00", "#56B4E9", "#000000"}
	methodColor := map[string]string{}
	nextColor := 0
	for _, r := range results {
		if _, ok := methodColor[r.Method]; !ok {
			methodColor[r.Method] = colors[nextColor%len(colors)]
			nextColor++
		}
		x := left + plotW*xValue(r)/maxX
		y := top + plotH - plotH*yValue(r)/maxY
		fmt.Fprintf(&b, `<circle class="dot" cx="%.1f" cy="%.1f" r="5" fill="%s"><title>%s, columns=%d</title></circle>`, x, y, methodColor[r.Method], r.Method, r.Columns)
	}
	legendX := left + 10.0
	legendY := top + 18.0
	methods := make([]string, 0, len(methodColor))
	for m := range methodColor {
		methods = append(methods, m)
	}
	sort.Strings(methods)
	for i, m := range methods {
		y := legendY + float64(i*19)
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="4" fill="%s"/><text x="%.1f" y="%.1f" font-size="12">%s</text>`, legendX, y, methodColor[m], legendX+10, y+4, m)
	}
	fmt.Fprintf(&b, `<text x="%.1f" y="%d" text-anchor="middle" font-size="14">%s</text><text transform="translate(20 %.1f) rotate(-90)" text-anchor="middle" font-size="14">%s</text></svg>`, left+plotW/2, height-25, xLabel, top+plotH/2, yLabel)
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeEvaluationSummary(path string, n, support int, zipfS float64, results []methodEvalResult) error {
	var bestUnseen methodEvalResult
	bestFound := false
	for _, r := range results {
		if r.UnseenEstimateAvailable && (!bestFound || math.Abs(r.UnseenEstimateRatio-1) < math.Abs(bestUnseen.UnseenEstimateRatio-1)) {
			bestUnseen = r
			bestFound = true
		}
	}
	body := fmt.Sprintf("# Method evaluation\n\n"+
		"Reproduce from the repository root:\n\n```bash\nRUN_METHOD_EVAL=1 EVAL_N=%d EVAL_SUPPORT=%d EVAL_ZIPF_S=%g EVAL_COLUMNS=1024,2048,4096,8192 EVAL_SUBSKETCHES=2,4,8 EVAL_OUTPUT_DIR=docs/evaluation go test -run '^TestMethodEvaluation$' -v -count=1\n```\n\n"+
		"The workload is a deterministic Zipf stream (seed 645235432), sweeping 2, 4, and 8 sub-sketches at four total column budgets with identical hash/split seeds. Memory usage is the average post-GC memory retained by each active sketch, measured across 32 simultaneously live sketches. It is useful for relative comparison and can vary by Go version and host; it does not represent peak process RSS.\n\n"+
		"## Figure labels\n\n"+
		"- `fixed-cms`: one conventional fixed-size CMS using the same total-column budget, without unseen-error probing. It appears only in the accuracy-memory figure.\n"+
		"- `cyclic-next`: separate sub-sketch CMSes; an update to sub-sketch i probes (i+1) mod N.\n"+
		"- `random-other`: separate sub-sketch CMSes; each update reproducibly probes a randomly selected non-owning sub-sketch (`ProbeRandomOther`).\n"+
		"- `scaled-*`: the corresponding multi-sub-sketch method with insertion-count-weighted aggregation of each target sub-sketch's unseen-error mean. Point estimates are unchanged.\n"+
		"- `paired`: sub-sketches stored in two-lane interleaved pairs; each update probes its paired partner.\n"+
		"- `cyclic-interleaved`: all sub-sketch lanes share one interleaved backing; each update probes the next cyclic lane.\n"+
		"- `round-robin-interleaved`: all lanes share one interleaved backing; successive updates from a source rotate through every other lane.\n"+
		"- `random-column (no subsketch, Ting's)`: a single CMS that probes a random non-key column in each row. It has no sub-sketch aggregation to scale and is distinct from `random-other`.\n\n"+
		"![Accuracy versus memory](accuracy-memory.svg)\n\n![Unseen-error calibration](unseen-error.svg)\n\nRaw data: [results.csv](results.csv).\n\n"+
		"Each `scaled-*` method has the same point-estimate path as its unscaled counterpart; only unseen-error aggregation differs. In this run, the closest multiplicative unseen-error calibration was `%s` with %d sub-sketches at %d total columns (estimate/actual %.4f).\n",
		n, support, zipfS, bestUnseen.Method, bestUnseen.SubSketches, bestUnseen.Columns, bestUnseen.UnseenEstimateRatio)
	return os.WriteFile(path, []byte(body), 0o644)
}
