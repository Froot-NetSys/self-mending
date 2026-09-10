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
	widths := evalWidths(t, envString("EVAL_COLUMNS", "512,1024,2048,4096"))
	outDir := envString("EVAL_OUTPUT_DIR", "docs/evaluation")
	if n < 1 || support < 2 || zipfS <= 1 {
		t.Fatalf("invalid workload: n=%d support=%d zipf_s=%g", n, support, zipfS)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	stream, truth := evalStream(n, support, zipfS, 645235432)
	var results []methodEvalResult
	for _, columns := range widths {
		if columns%4 != 0 || columns/4 < CM_MIN_COL_NO {
			t.Fatalf("columns=%d must be divisible by 4 and provide at least %d columns per sub-sketch", columns, CM_MIN_COL_NO)
		}
		for _, factory := range evaluationFactories(columns) {
			result := runMethodEvaluation(t, factory, stream, truth)
			result.Columns = columns
			result.MemoryUsageBytes = measureFactoryMemory(t, factory)
			results = append(results, result)
			t.Logf("method=%s columns=%d mean_rel=%.6g p99_rel=%.6g actual_unseen=%.6g estimated_unseen=%.6g memory_kib=%.1f",
				result.Method, columns, result.MeanRelativeError, result.P99RelativeError,
				result.ActualUnseenError, result.EstimatedUnseenError, float64(result.MemoryUsageBytes)/1024)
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

func evaluationFactories(columns int) []evaluationFactory {
	const subSketches = 4
	globalMin := CM_MIN_COL_NO * subSketches
	base := func(t *testing.T, policy ProbePolicy) SelfMendingCountMinSketch {
		s, err := NewSelfMeasuringCountMinSketchWithProbePolicy(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin, policy, 22)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return []evaluationFactory{
		{name: "cyclic-next", new: func(t *testing.T) evaluationSketch {
			s := base(t, ProbeCyclicNext)
			return evaluationSketch{"cyclic-next", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "random-other", new: func(t *testing.T) evaluationSketch {
			s := base(t, ProbeRandomOther)
			return evaluationSketch{"random-other", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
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
		{name: "cyclic-interleaved", new: func(t *testing.T) evaluationSketch {
			s, err := NewCyclicInterleavedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"cyclic-interleaved", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "round-robin-interleaved", new: func(t *testing.T) evaluationSketch {
			s, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(CM_ROW_NO, columns, subSketches, testSeed, benchSplit, globalMin)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"round-robin-interleaved", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.WeightedAvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
		}},
		{name: "random-column", new: func(t *testing.T) evaluationSketch {
			s, err := NewRandomProbeSelfMendingCountMinSketch(CM_ROW_NO, columns, testSeed, 22, CM_MIN_COL_NO)
			if err != nil {
				t.Fatal(err)
			}
			return evaluationSketch{"random-column", func(k string) { s.SelfMendingCMProcessing(k, 1) }, s.EstimateString, func() (float64, bool) { return s.AvgUnseenError(), true }, func() { _ = s.FreeCountSketch() }, 0}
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

func evalWidths(t *testing.T, value string) []int {
	t.Helper()
	var widths []int
	for _, part := range strings.Split(value, ",") {
		width, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			t.Fatalf("invalid EVAL_COLUMNS value %q", part)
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
	_ = w.Write([]string{"method", "columns", "memory_usage_bytes", "mean_relative_error", "p99_relative_error", "max_relative_error", "actual_unseen_error", "estimated_unseen_error", "unseen_absolute_error", "unseen_estimate_ratio", "available"})
	for _, r := range results {
		_ = w.Write([]string{r.Method, strconv.Itoa(r.Columns), strconv.FormatInt(r.MemoryUsageBytes, 10), fmt.Sprintf("%.9g", r.MeanRelativeError), fmt.Sprintf("%.9g", r.P99RelativeError), fmt.Sprintf("%.9g", r.MaxRelativeError), fmt.Sprintf("%.9g", r.ActualUnseenError), fmt.Sprintf("%.9g", r.EstimatedUnseenError), fmt.Sprintf("%.9g", r.UnseenAbsoluteError), fmt.Sprintf("%.9g", r.UnseenEstimateRatio), strconv.FormatBool(r.UnseenEstimateAvailable)})
	}
	w.Flush()
	return w.Error()
}

func writeAccuracyMemorySVG(path string, results []methodEvalResult) error {
	return writeScatterSVG(path, "Accuracy vs memory usage (lower is better)", "memory usage per sketch (KiB)", "mean relative error", results,
		func(r methodEvalResult) float64 { return float64(r.MemoryUsageBytes) / 1024 }, func(r methodEvalResult) float64 { return r.MeanRelativeError }, false)
}

func writeUnseenSVG(path string, results []methodEvalResult) error {
	return writeScatterSVG(path, "Unseen-error estimate vs actual", "actual mean collision error", "estimated mean unseen error", results,
		func(r methodEvalResult) float64 { return r.ActualUnseenError }, func(r methodEvalResult) float64 { return r.EstimatedUnseenError }, true)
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
	bestUnseen := results[0]
	for _, r := range results[1:] {
		if math.Abs(r.UnseenEstimateRatio-1) < math.Abs(bestUnseen.UnseenEstimateRatio-1) {
			bestUnseen = r
		}
	}
	body := fmt.Sprintf("# Method evaluation\n\n"+
		"Reproduce from the repository root:\n\n```bash\nRUN_METHOD_EVAL=1 EVAL_N=%d EVAL_SUPPORT=%d EVAL_ZIPF_S=%g EVAL_COLUMNS=512,1024,2048,4096 EVAL_OUTPUT_DIR=docs/evaluation go test -run '^TestMethodEvaluation$' -v -count=1\n```\n\n"+
		"The workload is a deterministic Zipf stream (seed 645235432), with four sub-sketches and identical hash/split seeds. Memory usage is the average post-GC memory retained by each active sketch, measured across 32 simultaneously live sketches. It is useful for relative comparison and can vary by Go version and host; it does not represent peak process RSS.\n\n"+
		"## Figure labels\n\n"+
		"- `cyclic-next`: separate sub-sketch CMSes; an update to sub-sketch i probes (i+1) mod N.\n"+
		"- `random-other`: separate sub-sketch CMSes; each update reproducibly probes a randomly selected non-owning sub-sketch (`ProbeRandomOther`).\n"+
		"- `scaled-cyclic`: the cyclic-next sketch with insertion-count-weighted aggregation of each target sub-sketch's unseen-error mean. Its point estimates are unchanged.\n"+
		"- `paired`: sub-sketches stored in two-lane interleaved pairs; each update probes its paired partner.\n"+
		"- `cyclic-interleaved`: all sub-sketch lanes share one interleaved backing; each update probes the next cyclic lane.\n"+
		"- `round-robin-interleaved`: all lanes share one interleaved backing; successive updates from a source rotate through every other lane.\n"+
		"- `random-column`: a single CMS that probes a random non-key column in each row. This is distinct from `random-other`, which selects another sub-sketch.\n\n"+
		"![Accuracy versus memory](accuracy-memory.svg)\n\n![Unseen-error calibration](unseen-error.svg)\n\nRaw data: [results.csv](results.csv).\n\n"+
		"The sub-sketch methods have the same point-estimate accuracy at a fixed total column count because probing changes only the error signal, not the routed update. `scaled-cyclic` likewise has the same point-estimate path as `cyclic-next`; it differs only in unseen-error aggregation. In this run, the closest multiplicative unseen-error calibration was `%s` at %d columns (estimate/actual %.4f).\n",
		n, support, zipfS, bestUnseen.Method, bestUnseen.Columns, bestUnseen.UnseenEstimateRatio)
	return os.WriteFile(path, []byte(body), 0o644)
}
