package self_mending

import (
	"bufio"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"testing"
)

type zipfParams struct {
	n       int     // stream length (number of inserts)
	support int     // distinct-key universe size (Zipf support)
	s       float64 // Zipf exponent / skew; must be > 1 for math/rand. Larger values create stronger heavy hitters.
	seed    int64
}

func defaultZipfParams() zipfParams {
	return zipfParams{
		n:       envInt("ZIPF_N", 5_000_000),
		support: envInt("ZIPF_SUPPORT", 5_000_000),
		s:       envFloat("ZIPF_S", 1.1),
		seed:    int64(envInt("ZIPF_SEED", 21)),
	}
}

type realTraceParams struct {
	keysFile string
	maxKeys  uint64
}

func defaultRealTraceParams() realTraceParams {
	return realTraceParams{
		keysFile: envString("TRACE_KEYS_FILE", `C:\Users\Shir\Downloads\src-dst-keys.txt`),
		maxKeys:  envUint64("TRACE_MAX_KEYS", 10_000_000),
	}
}

type sketchParams struct {
	rows            int
	columns         int
	minColumns      int
	subSketches     int
	hashSeed        uint64
	splitSeed       uint32
	randomProbeSeed int64
}

func defaultSketchParams() sketchParams {
	return sketchParams{
		rows:            envInt("SKETCH_ROWS", CM_ROW_NO),
		columns:         envInt("SKETCH_COLUMNS", CM_COL_NO),
		minColumns:      envInt("SKETCH_MIN_COLUMNS", CM_MIN_COL_NO),
		subSketches:     envInt("SELF_MENDING_SUB_SKETCHES", 4),
		hashSeed:        envUint64("SKETCH_HASH_SEED", testSeed),
		splitSeed:       uint32(envUint64("SKETCH_SPLIT_SEED", uint64(benchSplit))),
		randomProbeSeed: int64(envInt("RANDOM_PROBE_SEED", 22)),
	}
}

func envInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envFloat(name string, def float64) float64 {
	if v := os.Getenv(name); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func envUint64(name string, def uint64) uint64 {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.ParseUint(v, 0, 64); err == nil {
			return n
		}
	}
	return def
}

func envString(name, def string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return def
}

// errorReport holds the accuracy metrics for one probe set.
type errorReport struct {
	// Number of keys included in this report after applying the
	// ground-truth frequency threshold.
	probes int

	// L1 error: sum of the absolute estimation errors over all probed keys.
	// Smaller is better; zero means every estimate was exact.
	l1 float64

	// L2 error: square root of the sum of squared estimation errors.
	// Compared with L1, this metric penalizes large individual errors more.
	l2 float64

	// Mean relative error over all probed keys:
	// mean(|estimate - truth| / truth).
	// This normalizes each error by the key's true frequency.
	meanRel float64

	// 99th percentile of the per-key relative errors.
	// Approximately 99% of probed keys have relative error <= this value.
	p99Rel float64

	// Largest relative error observed for any probed key:
	// max(|estimate - truth| / truth).
	maxRel float64

	// Largest absolute estimation error observed for any probed key:
	// max(|estimate - truth|).
	maxAbs float64
}

type groundTruthIterator func(yield func(key string, count uint64))

// evalGroundTruthError is the single definition of every point-accuracy metric
// used by both the synthetic and real-trace tests.
func evalGroundTruthError(
	t *testing.T,
	estimate func(string) float64,
	minCount uint64,
	capacityHint int,
	iterate groundTruthIterator,
) errorReport {
	t.Helper()

	var report errorReport
	var sumSquaredErrors float64
	relativeErrors := make([]float64, 0, capacityHint)

	iterate(func(key string, trueCount uint64) {
		if trueCount == 0 || trueCount < minCount {
			return
		}
		truth := float64(trueCount)
		estimated := estimate(key)
		if estimated < truth {
			// Counts only ever increase, so a CMS must never underestimate.
			t.Errorf("underestimate for key %q: est=%.0f < truth=%.0f", key, estimated, truth)
		}

		absoluteError := math.Abs(estimated - truth)
		relativeError := absoluteError / truth

		report.probes++
		report.l1 += absoluteError
		sumSquaredErrors += absoluteError * absoluteError
		relativeErrors = append(relativeErrors, relativeError)

		if absoluteError > report.maxAbs {
			report.maxAbs = absoluteError
		}
		if relativeError > report.maxRel {
			report.maxRel = relativeError
		}
	})

	report.l2 = math.Sqrt(sumSquaredErrors)
	if len(relativeErrors) == 0 {
		return report
	}

	var sumRelativeErrors float64
	for _, relativeError := range relativeErrors {
		sumRelativeErrors += relativeError
	}
	report.meanRel = sumRelativeErrors / float64(len(relativeErrors))

	sort.Float64s(relativeErrors)
	report.p99Rel = percentile(relativeErrors, 0.99)

	return report
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Round(float64(len(sorted)-1) * q))
	return sorted[idx]
}

func TestSelfMendingZipfAccuracy(t *testing.T) {
	workload := defaultZipfParams()
	sketch := defaultSketchParams()
	if workload.s <= 1.0 {
		t.Fatalf("Zipf exponent s must be > 1 for math/rand (got %v)", workload.s)
	}
	if workload.support < 2 || workload.n < 1 {
		t.Fatalf("need support >= 2 and n >= 1 (got support=%d n=%d)", workload.support, workload.n)
	}
	if sketch.subSketches < 2 || sketch.subSketches%2 != 0 {
		t.Fatalf("subSketches must be even and >= 2 (got %d)", sketch.subSketches)
	}
	if sketch.columns%sketch.subSketches != 0 {
		t.Fatalf("columns=%d must be divisible by sub-sketches=%d", sketch.columns, sketch.subSketches)
	}

	sm, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		sketch.rows,
		sketch.columns,
		sketch.subSketches,
		sketch.hashSeed,
		sketch.splitSeed,
		sketch.minColumns*sketch.subSketches)
	if err != nil {
		t.Fatal(err)
	}
	defer sm.FreeCountSketch()

	paired, err := NewPairedSelfMendingCountMinSketch(
		sketch.rows,
		sketch.columns,
		sketch.subSketches,
		sketch.hashSeed,
		sketch.splitSeed,
		sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer paired.FreeCountSketch()

	plain, err := NewCountMinSketch(sketch.rows, sketch.columns, sketch.hashSeed, sketch.minColumns)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.FreeCountSketch()

	randomProbe, err := NewRandomProbeSelfMendingCountMinSketch(
		sketch.rows,
		sketch.columns,
		sketch.hashSeed,
		sketch.randomProbeSeed,
		sketch.minColumns,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer randomProbe.FreeCountSketch()

	// Single pass: draw the Zipf stream, build exact ground truth, and feed the
	// same key sequence to both sketches. rand.Zipf yields k in [0, support-1]
	// with P(k) proportional to (1+k)^(-s), i.e. rank r=k+1 with P(r) ~ r^(-s),
	// matching the reference generator.
	rng := rand.New(rand.NewSource(workload.seed))
	z := rand.NewZipf(rng, workload.s, 1.0, uint64(workload.support-1))
	keys := make([]string, workload.support)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	truth := make(map[string]uint64)
	actual := newActualErrorMeasurement()
	for i := 0; i < workload.n; i++ {
		// select next key
		k := z.Uint64()
		// to string
		key := keys[k]
		truth[key]++

		// inserting into sketches
		plain.CMProcessing(key, 1)
		sm.SelfMendingCMProcessing(key, 1)
		paired.SelfMendingCMProcessing(key, 1)
		randomProbe.SelfMendingCMProcessing(key, 1)

		actual.observe(t, &plain, key, truth[key])
	}

	t.Logf("Zipf workload: n=%d support=%d s=%.2f seed=%d -> %d distinct keys observed",
		workload.n, workload.support, workload.s, workload.seed, len(truth))
	t.Logf("sketch: row=%d col=%d (self-mending = %d sub-sketches of %d cols); load = distinct/col = %.2f",
		sketch.rows, sketch.columns, sketch.subSketches, sketch.columns/sketch.subSketches,
		float64(len(truth))/float64(sketch.columns))

	// Accuracy over all observed keys, then over heavy hitters only.
	/*for _, minCount := range []uint64{0, 100} {
		smRep := evalMapError(t, sm.EstimateString, truth, minCount)
		pairedRep := evalMapError(t, paired.EstimateString, truth, minCount)
		plRep := evalMapError(t, plain.EstimateString, truth, minCount)
		rpRep := evalMapError(t, randomProbe.EstimateString, truth, minCount)

		label := "all keys"
		if minCount > 0 {
			label = fmt.Sprintf("heavy hitters (truth >= %d)", minCount)
		}
		t.Logf("[%s]", label)
		accuracyReport(t, "regular", smRep)
		accuracyReport(t, "paired", pairedRep)
		accuracyReport(t, "plain CMS", plRep)
		accuracyReport(t, "random-probe", rpRep)
	}*/

	// Compare the sketch's global self-measurements with the single actual-error
	// sequence observed from the plain CMS.

	var regularSamples, pairedSamples uint64
	for j := 0; j < sketch.subSketches; j++ {
		regularSamples += sm.UnseenSamples(j)
		pairedSamples += paired.UnseenSamples(j)
	}
	expectedSamples := uint64(workload.n)
	if regularSamples != expectedSamples ||
		pairedSamples != expectedSamples ||
		randomProbe.UnseenSamples() != expectedSamples {
		t.Errorf(
			"unseen sample counts: regular=%d paired=%d random=%d, want %d",
			regularSamples, pairedSamples, randomProbe.UnseenSamples(), expectedSamples,
		)
	}
	reportSelfMeasurement(
		t, "regular",
		sm.WeightedAvgUnseenError(),
		sm.WeightedAvgRelativeUnseenError(),
		sm.TotalEWMAUnseenError(),
		sm.WeightedAvgEWMAUnseenError(),
		regularSamples,
		actual.total,
	)
	reportSelfMeasurement(
		t, "paired",
		paired.WeightedAvgUnseenError(),
		paired.WeightedAvgRelativeUnseenError(),
		paired.TotalEWMAUnseenError(),
		paired.WeightedAvgEWMAUnseenError(),
		pairedSamples,
		actual.total,
	)
	reportSelfMeasurement(
		t, "random-probe",
		randomProbe.AvgUnseenError(),
		randomProbe.AvgRelativeUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.UnseenSamples(),
		actual.total,
	)
}

// TestSelfMendingTraceAccuracy runs the accuracy comparison over a real key
// stream produced by utils/pcapkeys.go.
func TestSelfMendingTraceAccuracy(t *testing.T) {
	trace := defaultRealTraceParams()
	sketch := defaultSketchParams()
	if sketch.subSketches < 2 || sketch.subSketches%2 != 0 {
		t.Fatalf("subSketches must be even and >= 2 (got %d)", sketch.subSketches)
	}
	if sketch.columns%sketch.subSketches != 0 {
		t.Fatalf("columns=%d must be divisible by sub-sketches=%d", sketch.columns, sketch.subSketches)
	}

	file, err := os.Open(trace.keysFile)
	if err != nil {
		t.Fatalf("open key stream: %v", err)
	}
	defer file.Close()

	regular, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed, sketch.splitSeed,
		sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer regular.FreeCountSketch()

	paired, err := NewPairedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed, sketch.splitSeed,
		sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer paired.FreeCountSketch()

	plain, err := NewCountMinSketch(sketch.rows, sketch.columns, sketch.hashSeed, sketch.minColumns)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.FreeCountSketch()

	randomProbe, err := NewRandomProbeSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.hashSeed, sketch.randomProbeSeed, sketch.minColumns,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer randomProbe.FreeCountSketch()

	truth := make(map[string]uint64)
	var total uint64
	actual := newActualErrorMeasurement()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		if trace.maxKeys > 0 && total >= trace.maxKeys {
			break
		}
		key := scanner.Text()
		if key == "" {
			continue
		}

		truth[key]++

		plain.CMProcessing(key, 1)
		regular.SelfMendingCMProcessing(key, 1)
		paired.SelfMendingCMProcessing(key, 1)
		randomProbe.SelfMendingCMProcessing(key, 1)

		total++
		actual.observe(t, &plain, key, truth[key])

		if total%10_000_000 == 0 {
			t.Logf("processed %d keys (%d distinct)", total, len(truth))
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read key stream: %v", err)
	}
	if total == 0 {
		t.Fatal("key stream contained no non-empty keys")
	}

	t.Logf(
		"trace workload: file=%q keys=%d distinct=%d sub-sketches=%d load=%.2f",
		trace.keysFile, total, len(truth), sketch.subSketches,
		float64(len(truth))/float64(sketch.columns),
	)

	/*t.Log("all point-accuracy metrics below use the same exact key-count ground truth")
	for _, minCount := range []uint64{1, 100} {
		label := "all keys"
		if minCount > 1 {
			label = fmt.Sprintf("heavy hitters (truth >= %d)", minCount)
		}
		t.Logf("[%s]", label)
		accuracyReport(t, "regular", evalMapError(t, regular.EstimateString, truth, minCount))
		accuracyReport(t, "paired", evalMapError(t, paired.EstimateString, truth, minCount))
		accuracyReport(t, "plain CMS", evalMapError(t, plain.EstimateString, truth, minCount))
		accuracyReport(t, "random-probe", evalMapError(t, randomProbe.EstimateString, truth, minCount))
	}*/

	var regularSamples, pairedSamples uint64
	for i := 0; i < sketch.subSketches; i++ {
		regularSamples += regular.UnseenSamples(i)
		pairedSamples += paired.UnseenSamples(i)
	}
	if regularSamples != total || pairedSamples != total || randomProbe.UnseenSamples() != total {
		t.Errorf(
			"unseen sample counts: regular=%d paired=%d random=%d, want %d",
			regularSamples, pairedSamples, randomProbe.UnseenSamples(), total,
		)
	}

	reportSelfMeasurement(
		t,
		"regular",
		regular.WeightedAvgUnseenError(),
		regular.WeightedAvgRelativeUnseenError(),
		regular.TotalEWMAUnseenError(),
		regular.WeightedAvgEWMAUnseenError(),
		regularSamples,
		actual.total,
	)
	reportSelfMeasurement(
		t,
		"paired",
		paired.WeightedAvgUnseenError(),
		paired.WeightedAvgRelativeUnseenError(),
		paired.TotalEWMAUnseenError(),
		paired.WeightedAvgEWMAUnseenError(),
		pairedSamples,
		actual.total,
	)
	reportSelfMeasurement(
		t,
		"random-probe",
		randomProbe.AvgUnseenError(),
		randomProbe.AvgRelativeUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.UnseenSamples(),
		actual.total,
	)
}

type actualErrorAccumulator struct {
	sum         float64
	relativeSum float64
	ewma        float64
	samples     uint64
}

// actualErrorMeasurement is the single ground-truth comparison used by both
// synthetic and trace accuracy tests. Actual collision error always comes from
// the plain CMS overcount against the exact count; self-measuring sketches never
// define their own "actual" values.
type actualErrorMeasurement struct {
	total actualErrorAccumulator
}

func newActualErrorMeasurement() *actualErrorMeasurement {
	return &actualErrorMeasurement{}
}

func (m *actualErrorMeasurement) observe(
	t *testing.T,
	plain *CountMinSketch,
	key string,
	exactCount uint64,
) {
	t.Helper()
	actualOvercount := plain.EstimateString(key) - float64(exactCount)
	if actualOvercount < 0 {
		t.Errorf("underestimate during insertion for key %q: over=%.0f", key, actualOvercount)
	}
	normalizationCount := m.total.samples + 1
	m.total.add(actualOvercount, normalizationCount)
}

func (a *actualErrorAccumulator) add(
	value float64,
	normalizationCount uint64,
) {
	a.sum += value
	if normalizationCount > 0 {
		a.relativeSum += value / float64(normalizationCount)
	}
	if a.samples > 0 {
		a.ewma = EWMAUnseenAlpha*value + (1-EWMAUnseenAlpha)*a.ewma
	} else {
		a.ewma = value
	}
	a.samples++
}

func (a actualErrorAccumulator) average() float64 {
	if a.samples == 0 {
		return 0
	}
	return a.sum / float64(a.samples)
}

func (a actualErrorAccumulator) relativeAverage() float64 {
	if a.samples == 0 {
		return 0
	}
	return a.relativeSum / float64(a.samples)
}

func reportSelfMeasurement(
	t *testing.T,
	name string,
	measuredAverage float64,
	measuredRelative float64,
	measuredEWMA float64,
	measuredWeightedEWMA float64,
	measuredSamples uint64,
	actual actualErrorAccumulator,
) {
	t.Helper()
	t.Logf(
		"%s self-measurement:\n"+
			"    average: measured=%.6f actual=%.6f gap=%.6f\n"+
			"    relative-average: measured=%.9f actual=%.9f gap=%.9f\n"+
			"    chronological-ewma: measured=%.6f actual=%.6f gap=%.6f\n"+
			"    weighted-ewma: measured=%.6f actual=%.6f gap=%.6f\n"+
			"    samples: measured=%d actual=%d",
		name,
		measuredAverage, actual.average(), measuredAverage-actual.average(),
		measuredRelative, actual.relativeAverage(), measuredRelative-actual.relativeAverage(),
		measuredEWMA, actual.ewma, measuredEWMA-actual.ewma,
		measuredWeightedEWMA, actual.ewma, measuredWeightedEWMA-actual.ewma,
		measuredSamples, actual.samples,
	)
}

func evalMapError(
	t *testing.T,
	estimate func(string) float64,
	truth map[string]uint64,
	minCount uint64,
) errorReport {
	t.Helper()
	return evalGroundTruthError(t, estimate, minCount, len(truth), func(yield func(string, uint64)) {
		for key, count := range truth {
			yield(key, count)
		}
	})
}

func accuracyReport(t *testing.T, name string, report errorReport) {
	t.Helper()
	if report.probes == 0 {
		t.Logf("  %s: no keys matched", name)
		return
	}
	t.Logf(
		"  %s: probes=%d L1=%.0f L2=%.1f mean_rel=%.4f p99_rel=%.4f max_rel=%.4f max_abs=%.0f",
		name, report.probes, report.l1, report.l2, report.meanRel,
		report.p99Rel, report.maxRel, report.maxAbs,
	)
}
