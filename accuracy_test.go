package self_mending

import (
	"bufio"
	"fmt"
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
		n:       envInt("ZIPF_N", 7_000_000),
		support: envInt("ZIPF_SUPPORT", 7_000_000),
		s:       envFloat("ZIPF_S", 1.5),
		seed:    int64(envInt("ZIPF_SEED", 645235432)),
	}
}

type realTraceParams struct {
	keysFile string
	maxKeys  uint64
}

func defaultRealTraceParams() realTraceParams {
	return realTraceParams{
		keysFile: envString("TRACE_KEYS_FILE", ""),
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
		rows: envInt("SKETCH_ROWS", CM_ROW_NO),
		//columns: envInt("SKETCH_COLUMNS", CM_COL_NO),
		columns:         envInt("SKETCH_COLUMNS", 1024),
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

	cyclicInterleaved, err := NewCyclicInterleavedSelfMendingCountMinSketch(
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
	defer cyclicInterleaved.FreeCountSketch()

	roundRobinInterleaved, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(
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
	defer roundRobinInterleaved.FreeCountSketch()

	hashedInterleaved, err := NewHashedInterleavedSelfMendingCountMinSketch(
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
	defer hashedInterleaved.FreeCountSketch()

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
	// same key sequence to every sketch. rand.Zipf yields k in [0, support-1]
	// with P(k) proportional to (1+k)^(-s), i.e. rank r=k+1 with P(r) ~ r^(-s),
	// matching the reference generator.
	rng := rand.New(rand.NewSource(workload.seed))
	z := rand.NewZipf(rng, workload.s, 1.0, uint64(workload.support-1))
	keys := make([]string, workload.support)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	truth := make(map[string]uint64)
	regularActual := newActualErrorMeasurement(sketch.subSketches)
	pairedActual := newActualErrorMeasurement(sketch.subSketches)
	cyclicInterleavedActual := newActualErrorMeasurement(sketch.subSketches)
	roundRobinInterleavedActual := newActualErrorMeasurement(sketch.subSketches)
	hashedInterleavedActual := newActualErrorMeasurement(sketch.subSketches)
	randomProbeActual := newActualErrorMeasurement(1)
	for i := 0; i < workload.n; i++ {
		// select next key
		k := z.Uint64()
		// to string
		key := keys[k]
		truth[key]++

		// Insert into each sketch, then record that sketch's real collision
		// overcount for this arrival. The relative-error normalization mirrors
		// the timing used by the corresponding unseen-error implementation.
		sm.SelfMendingCMProcessing(key, 1)
		regularActual.observe(
			t, "regular", sm.EstimateString, key, truth[key],
			uint64(i+1), sm.splitIndex(key),
		)

		paired.SelfMendingCMProcessing(key, 1)
		pairedActual.observe(
			t, "paired", paired.EstimateString, key, truth[key],
			uint64(i+1), paired.splitIndex(key),
		)

		cyclicInterleaved.SelfMendingCMProcessing(key, 1)
		cyclicInterleavedActual.observe(
			t, "cyclic-interleaved", cyclicInterleaved.EstimateString, key, truth[key],
			uint64(i+1), cyclicInterleaved.splitIndex(key),
		)

		roundRobinInterleaved.SelfMendingCMProcessing(key, 1)
		roundRobinInterleavedActual.observe(
			t, "round-robin-interleaved", roundRobinInterleaved.EstimateString, key, truth[key],
			uint64(i+1), roundRobinInterleaved.splitIndex(key),
		)

		hashedInterleaved.SelfMendingCMProcessing(key, 1)
		hashedInterleavedActual.observe(
			t, "hashed-interleaved", hashedInterleaved.EstimateString, key, truth[key],
			uint64(i+1), hashedInterleaved.splitIndex(key),
		)

		randomProbe.SelfMendingCMProcessing(key, 1)
		randomProbeActual.observe(
			t, "random-probe", randomProbe.EstimateString, key, truth[key],
			uint64(i+1), 0,
		)
	}

	t.Logf("Zipf workload: n=%d support=%d s=%.2f seed=%d -> %d distinct keys observed",
		workload.n, workload.support, workload.s, workload.seed, len(truth))
	t.Logf("sketch: row=%d col=%d (self-mending = %d sub-sketches of %d cols); load = distinct/col = %.2f",
		sketch.rows, sketch.columns, sketch.subSketches, sketch.columns/sketch.subSketches,
		float64(len(truth))/float64(sketch.columns))

	// Accuracy over all observed keys, then over heavy hitters only.
	for _, minCount := range []uint64{0, 100} {
		smRep := evalMapError(t, sm.EstimateString, truth, minCount)
		pairedRep := evalMapError(t, paired.EstimateString, truth, minCount)
		cyclicInterleavedRep := evalMapError(t, cyclicInterleaved.EstimateString, truth, minCount)
		roundRobinInterleavedRep := evalMapError(t, roundRobinInterleaved.EstimateString, truth, minCount)
		hashedInterleavedRep := evalMapError(t, hashedInterleaved.EstimateString, truth, minCount)
		rpRep := evalMapError(t, randomProbe.EstimateString, truth, minCount)

		label := "all keys"
		if minCount > 0 {
			label = fmt.Sprintf("heavy hitters (truth >= %d)", minCount)
		}
		t.Logf("[%s]", label)
		accuracyReport(t, "regular", smRep)
		accuracyReport(t, "paired", pairedRep)
		accuracyReport(t, "cyclic-interleaved", cyclicInterleavedRep)
		accuracyReport(t, "round-robin-interleaved", roundRobinInterleavedRep)
		accuracyReport(t, "hashed-interleaved", hashedInterleavedRep)
		accuracyReport(t, "random-probe", rpRep)
	}

	// Compare every sketch's self-measurements with its own actual collision-error
	// sequence over the same arrivals.

	var regularSamples, pairedSamples, cyclicInterleavedSamples uint64
	var roundRobinInterleavedSamples, hashedInterleavedSamples uint64
	for j := 0; j < sketch.subSketches; j++ {
		regularSamples += sm.UnseenSamples(j)
		pairedSamples += paired.UnseenSamples(j)
		cyclicInterleavedSamples += cyclicInterleaved.UnseenSamples(j)
		roundRobinInterleavedSamples += roundRobinInterleaved.UnseenSamples(j)
		hashedInterleavedSamples += hashedInterleaved.UnseenSamples(j)
	}
	expectedSamples := uint64(workload.n)
	if regularSamples != expectedSamples ||
		pairedSamples != expectedSamples ||
		cyclicInterleavedSamples != expectedSamples ||
		roundRobinInterleavedSamples != expectedSamples ||
		hashedInterleavedSamples != expectedSamples ||
		randomProbe.UnseenSamples() != expectedSamples {
		t.Errorf(
			"unseen sample counts: regular=%d paired=%d cyclic-interleaved=%d round-robin-interleaved=%d hashed-interleaved=%d random=%d, want %d",
			regularSamples, pairedSamples, cyclicInterleavedSamples,
			roundRobinInterleavedSamples, hashedInterleavedSamples,
			randomProbe.UnseenSamples(), expectedSamples,
		)
	}
	checkActualSampleCounts(
		t, expectedSamples,
		regularActual, pairedActual, cyclicInterleavedActual,
		roundRobinInterleavedActual, hashedInterleavedActual, randomProbeActual,
	)
	reportSelfMeasurement(
		t, "regular",
		sm.WeightedAvgUnseenError(),
		sm.WeightedAvgRelativeUnseenError(),
		sm.TotalEWMAUnseenError(),
		sm.WeightedAvgEWMAUnseenError(),
		regularSamples,
		regularActual,
	)
	reportSelfMeasurement(
		t, "paired",
		paired.WeightedAvgUnseenError(),
		paired.WeightedAvgRelativeUnseenError(),
		paired.TotalEWMAUnseenError(),
		paired.WeightedAvgEWMAUnseenError(),
		pairedSamples,
		pairedActual,
	)
	reportSelfMeasurement(
		t, "cyclic-interleaved",
		cyclicInterleaved.WeightedAvgUnseenError(),
		cyclicInterleaved.WeightedAvgRelativeUnseenError(),
		cyclicInterleaved.TotalEWMAUnseenError(),
		cyclicInterleaved.WeightedAvgEWMAUnseenError(),
		cyclicInterleavedSamples,
		cyclicInterleavedActual,
	)
	reportSelfMeasurement(
		t, "round-robin-interleaved",
		roundRobinInterleaved.WeightedAvgUnseenError(),
		roundRobinInterleaved.WeightedAvgRelativeUnseenError(),
		roundRobinInterleaved.TotalEWMAUnseenError(),
		roundRobinInterleaved.WeightedAvgEWMAUnseenError(),
		roundRobinInterleavedSamples,
		roundRobinInterleavedActual,
	)
	reportSelfMeasurement(
		t, "hashed-interleaved",
		hashedInterleaved.WeightedAvgUnseenError(),
		hashedInterleaved.WeightedAvgRelativeUnseenError(),
		hashedInterleaved.TotalEWMAUnseenError(),
		hashedInterleaved.WeightedAvgEWMAUnseenError(),
		hashedInterleavedSamples,
		hashedInterleavedActual,
	)
	reportSelfMeasurement(
		t, "random-probe",
		randomProbe.AvgUnseenError(),
		randomProbe.AvgRelativeUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.UnseenSamples(),
		randomProbeActual,
	)
}

// TestSelfMendingTraceAccuracy runs the accuracy comparison over a real key
// stream produced by utils/pcapkeys.go.
func TestSelfMendingTraceAccuracy(t *testing.T) {
	trace := defaultRealTraceParams()
	if trace.keysFile == "" {
		t.Skip("set TRACE_KEYS_FILE to run the real-trace accuracy test")
	}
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

	cyclicInterleaved, err := NewCyclicInterleavedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed, sketch.splitSeed,
		sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer cyclicInterleaved.FreeCountSketch()

	roundRobinInterleaved, err := NewRoundRobinInterleavedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed, sketch.splitSeed,
		sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer roundRobinInterleaved.FreeCountSketch()

	randomProbe, err := NewRandomProbeSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.hashSeed, sketch.randomProbeSeed, sketch.minColumns,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer randomProbe.FreeCountSketch()

	truth := make(map[string]uint64)
	var total uint64
	regularActual := newActualErrorMeasurement(sketch.subSketches)
	pairedActual := newActualErrorMeasurement(sketch.subSketches)
	cyclicInterleavedActual := newActualErrorMeasurement(sketch.subSketches)
	roundRobinInterleavedActual := newActualErrorMeasurement(sketch.subSketches)
	randomProbeActual := newActualErrorMeasurement(1)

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

		regular.SelfMendingCMProcessing(key, 1)
		regularActual.observe(
			t, "regular", regular.EstimateString, key, truth[key],
			total+1, regular.splitIndex(key),
		)

		paired.SelfMendingCMProcessing(key, 1)
		pairedActual.observe(
			t, "paired", paired.EstimateString, key, truth[key],
			total+1, paired.splitIndex(key),
		)

		cyclicInterleaved.SelfMendingCMProcessing(key, 1)
		cyclicInterleavedActual.observe(
			t, "cyclic-interleaved", cyclicInterleaved.EstimateString, key, truth[key],
			total+1, cyclicInterleaved.splitIndex(key),
		)

		roundRobinInterleaved.SelfMendingCMProcessing(key, 1)
		roundRobinInterleavedActual.observe(
			t, "round-robin-interleaved", roundRobinInterleaved.EstimateString, key, truth[key],
			total+1, roundRobinInterleaved.splitIndex(key),
		)

		randomProbe.SelfMendingCMProcessing(key, 1)
		randomProbeActual.observe(
			t, "random-probe", randomProbe.EstimateString, key, truth[key],
			total+1, 0,
		)

		total++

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

	t.Log("all point-accuracy metrics below use the same exact key-count ground truth")
	for _, minCount := range []uint64{1, 100} {
		label := "all keys"
		if minCount > 1 {
			label = fmt.Sprintf("heavy hitters (truth >= %d)", minCount)
		}
		t.Logf("[%s]", label)
		accuracyReport(t, "regular", evalMapError(t, regular.EstimateString, truth, minCount))
		accuracyReport(t, "paired", evalMapError(t, paired.EstimateString, truth, minCount))
		accuracyReport(t, "cyclic-interleaved", evalMapError(t, cyclicInterleaved.EstimateString, truth, minCount))
		accuracyReport(t, "round-robin-interleaved", evalMapError(t, roundRobinInterleaved.EstimateString, truth, minCount))
		accuracyReport(t, "random-probe", evalMapError(t, randomProbe.EstimateString, truth, minCount))
	}

	var regularSamples, pairedSamples, cyclicInterleavedSamples uint64
	var roundRobinInterleavedSamples uint64
	for i := 0; i < sketch.subSketches; i++ {
		regularSamples += regular.UnseenSamples(i)
		pairedSamples += paired.UnseenSamples(i)
		cyclicInterleavedSamples += cyclicInterleaved.UnseenSamples(i)
		roundRobinInterleavedSamples += roundRobinInterleaved.UnseenSamples(i)
	}
	if regularSamples != total || pairedSamples != total ||
		cyclicInterleavedSamples != total ||
		roundRobinInterleavedSamples != total ||
		randomProbe.UnseenSamples() != total {
		t.Errorf(
			"unseen sample counts: regular=%d paired=%d cyclic-interleaved=%d round-robin-interleaved=%d random=%d, want %d",
			regularSamples, pairedSamples, cyclicInterleavedSamples,
			roundRobinInterleavedSamples,
			randomProbe.UnseenSamples(), total,
		)
	}
	checkActualSampleCounts(
		t, total,
		regularActual, pairedActual, cyclicInterleavedActual,
		roundRobinInterleavedActual, randomProbeActual,
	)

	reportSelfMeasurement(
		t,
		"regular",
		regular.WeightedAvgUnseenError(),
		regular.WeightedAvgRelativeUnseenError(),
		regular.TotalEWMAUnseenError(),
		regular.WeightedAvgEWMAUnseenError(),
		regularSamples,
		regularActual,
	)
	reportSelfMeasurement(
		t,
		"paired",
		paired.WeightedAvgUnseenError(),
		paired.WeightedAvgRelativeUnseenError(),
		paired.TotalEWMAUnseenError(),
		paired.WeightedAvgEWMAUnseenError(),
		pairedSamples,
		pairedActual,
	)
	reportSelfMeasurement(
		t,
		"cyclic-interleaved",
		cyclicInterleaved.WeightedAvgUnseenError(),
		cyclicInterleaved.WeightedAvgRelativeUnseenError(),
		cyclicInterleaved.TotalEWMAUnseenError(),
		cyclicInterleaved.WeightedAvgEWMAUnseenError(),
		cyclicInterleavedSamples,
		cyclicInterleavedActual,
	)
	reportSelfMeasurement(
		t,
		"round-robin-interleaved",
		roundRobinInterleaved.WeightedAvgUnseenError(),
		roundRobinInterleaved.WeightedAvgRelativeUnseenError(),
		roundRobinInterleaved.TotalEWMAUnseenError(),
		roundRobinInterleaved.WeightedAvgEWMAUnseenError(),
		roundRobinInterleavedSamples,
		roundRobinInterleavedActual,
	)
	reportSelfMeasurement(
		t,
		"random-probe",
		randomProbe.AvgUnseenError(),
		randomProbe.AvgRelativeUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.EWMAUnseenError(),
		randomProbe.UnseenSamples(),
		randomProbeActual,
	)
}

type actualErrorAccumulator struct {
	sum         float64
	relativeSum float64
	ewma        float64
	samples     uint64
}

// actualErrorMeasurement aggregates the real collision overcount of one sketch
// over the same insertion sequence that produces its unseen-error samples.
// Per-sub-sketch accumulators let the ground truth reproduce the sketch's
// first-sample-initialized, sample-weighted EWMA as well as its chronological
// global EWMA using the same definition as the sketch implementations.
type actualErrorMeasurement struct {
	total       actualErrorAccumulator
	bySubSketch []actualErrorAccumulator
}

func newActualErrorMeasurement(numSubSketches int) *actualErrorMeasurement {
	return &actualErrorMeasurement{
		bySubSketch: make([]actualErrorAccumulator, numSubSketches),
	}
}

func (m *actualErrorMeasurement) observe(
	t *testing.T,
	name string,
	estimate func(string) float64,
	key string,
	exactCount uint64,
	normalizationCount uint64,
	subSketchIndex int,
) {
	t.Helper()
	actualOvercount := estimate(key) - float64(exactCount)
	if actualOvercount < 0 {
		t.Errorf(
			"%s underestimate during insertion for key %q: over=%.0f",
			name, key, actualOvercount,
		)
	}
	if subSketchIndex < 0 || subSketchIndex >= len(m.bySubSketch) {
		t.Fatalf(
			"%s ground-truth sub-sketch index %d outside [0, %d)",
			name, subSketchIndex, len(m.bySubSketch),
		)
	}
	m.add(actualOvercount, normalizationCount, subSketchIndex)
}

func (m *actualErrorMeasurement) add(
	value float64,
	normalizationCount uint64,
	subSketchIndex int,
) {
	m.total.add(value, normalizationCount)
	m.bySubSketch[subSketchIndex].add(value, normalizationCount)
}

func (a *actualErrorAccumulator) add(
	value float64,
	normalizationCount uint64,
) {
	a.sum += value
	if normalizationCount > 0 {
		a.relativeSum += value / float64(normalizationCount)
	}
	a.samples++
	a.ewma = updateEWMA(a.ewma, value, a.samples)
}

func (m actualErrorMeasurement) weightedEWMA() float64 {
	var weightedSum float64
	var totalSamples uint64
	for _, actual := range m.bySubSketch {
		weightedSum += actual.ewma * float64(actual.samples)
		totalSamples += actual.samples
	}
	if totalSamples == 0 {
		return 0
	}
	return weightedSum / float64(totalSamples)
}

func TestActualErrorMeasurementAggregation(t *testing.T) {
	values := []float64{10, 20, 30}
	routes := []int{0, 1, 0}

	regular := newActualErrorMeasurement(2)
	randomProbe := newActualErrorMeasurement(1)
	for i, value := range values {
		regular.add(value, uint64(i+1), routes[i])
		randomProbe.add(value, uint64(i+1), 0)
	}

	assertClose := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-12 {
			t.Errorf("%s = %.12f, want %.12f", name, got, want)
		}
	}

	assertClose("regular average", regular.total.average(), 20)
	assertClose("regular relative average", regular.total.relativeAverage(), 10)

	firstSampleInitializedEWMA := values[0]
	for _, value := range values[1:] {
		firstSampleInitializedEWMA =
			EWMAUnseenAlpha*value +
				(1-EWMAUnseenAlpha)*firstSampleInitializedEWMA
	}
	assertClose("regular chronological EWMA", regular.total.ewma, firstSampleInitializedEWMA)

	routeZeroEWMA :=
		EWMAUnseenAlpha*values[2] +
			(1-EWMAUnseenAlpha)*values[0]
	routeOneEWMA := values[1]
	wantWeightedEWMA :=
		(routeZeroEWMA*2 + routeOneEWMA) / 3
	assertClose("regular weighted EWMA", regular.weightedEWMA(), wantWeightedEWMA)

	assertClose("random-probe chronological EWMA", randomProbe.total.ewma, firstSampleInitializedEWMA)
	assertClose("random-probe weighted EWMA", randomProbe.weightedEWMA(), firstSampleInitializedEWMA)
	assertClose(
		"random-probe relative average",
		randomProbe.total.relativeAverage(),
		10,
	)

	if got := regular.total.samples; got != uint64(len(values)) {
		t.Errorf("regular total samples = %d, want %d", got, len(values))
	}
	if got := regular.bySubSketch[0].samples; got != 2 {
		t.Errorf("regular sub-sketch 0 samples = %d, want 2", got)
	}
	if got := regular.bySubSketch[1].samples; got != 1 {
		t.Errorf("regular sub-sketch 1 samples = %d, want 1", got)
	}
}

func checkActualSampleCounts(
	t *testing.T,
	want uint64,
	measurements ...*actualErrorMeasurement,
) {
	t.Helper()
	for i, measurement := range measurements {
		if measurement.total.samples != want {
			t.Errorf(
				"actual-error samples for measurement %d = %d, want %d",
				i, measurement.total.samples, want,
			)
		}
	}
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
	actual *actualErrorMeasurement,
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
		measuredAverage, actual.total.average(), measuredAverage-actual.total.average(),
		measuredRelative, actual.total.relativeAverage(), measuredRelative-actual.total.relativeAverage(),
		measuredEWMA, actual.total.ewma, measuredEWMA-actual.total.ewma,
		measuredWeightedEWMA, actual.weightedEWMA(), measuredWeightedEWMA-actual.weightedEWMA(),
		measuredSamples, actual.total.samples,
	)

	// Cross-probing is a statistical estimate rather than an exact identity, but
	// it should remain on the same order of magnitude as the observed collision
	// error. A deliberately loose factor catches broken/random estimators without
	// making the synthetic workload test brittle to hash variance.
	assertWithinFactor(t, name+" average", measuredAverage, actual.total.average(), 4)
	assertWithinFactor(t, name+" relative average", measuredRelative, actual.total.relativeAverage(), 4)
	assertWithinFactor(t, name+" chronological EWMA", measuredEWMA, actual.total.ewma, 4)
	assertWithinFactor(t, name+" weighted EWMA", measuredWeightedEWMA, actual.weightedEWMA(), 4)
}

func assertWithinFactor(t *testing.T, name string, got, want, factor float64) {
	t.Helper()
	if want == 0 {
		if got != 0 {
			t.Errorf("%s = %v, want 0", name, got)
		}
		return
	}
	if got < want/factor || got > want*factor {
		t.Errorf("%s = %v, want within factor %.1f of %v", name, got, factor, want)
	}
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
