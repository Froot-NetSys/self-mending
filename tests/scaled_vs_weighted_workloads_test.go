package tests

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"

	sm "github.com/froot-netsys/self-mending"
)

const (
	selectedRows               = 5
	selectedColumns            = 1024
	selectedSubSketches        = 4
	selectedMinColumns         = 128
	selectedHashSeed    uint64 = 0x10E568975F7EC963
	selectedSplitSeed   uint32 = 0xABCDEF
	selectedRandomSeed  int64  = 22
	selectedZipfSeed           = 645235432
	selectedZipfLength         = 7_000_000
	selectedZipfSupport        = 7_000_000
	selectedTraceLength        = 10_000_000

	metricCount = 3
)

var selectedMetricNames = [metricCount]string{"average", "relative_average", "ewma"}

type measuredMetric struct {
	measured float64
	gt       float64
}

// TestScaledVsWeightedSelectedWorkloads compares the scaled cyclic estimate
// with random sampling on selected Zipf and real-trace streams. It runs only
// when an output CSV and both extracted MAWI key files are supplied.
func TestScaledVsWeightedSelectedWorkloads(t *testing.T) {
	output := os.Getenv("SCALED_RESULTS_CSV")
	if output == "" {
		t.Skip("set SCALED_RESULTS_CSV to run the selected workloads")
	}
	fiveTuple := os.Getenv("SCALED_MAWI_FIVE_TUPLE_KEYS")
	ipPair := os.Getenv("SCALED_MAWI_IP_PAIR_KEYS")
	if fiveTuple == "" || ipPair == "" {
		t.Fatal("set SCALED_MAWI_FIVE_TUPLE_KEYS and SCALED_MAWI_IP_PAIR_KEYS")
	}

	zipfLength := selectedEnvInt("ZIPF_N", selectedZipfLength)
	zipfSupport := selectedEnvInt("ZIPF_SUPPORT", selectedZipfSupport)
	zipfSeed := int64(selectedEnvInt("ZIPF_SEED", selectedZipfSeed))
	traceLength := selectedEnvInt("TRACE_MAX_KEYS", selectedTraceLength)
	if zipfLength < 1 || zipfSupport < 2 || traceLength < 1 {
		t.Fatal("invalid Zipf or trace length parameters")
	}

	records := [][]string{{"workload", "strategy", "metric", "gt", "measured_gt_ratio"}}
	appendResult := func(t *testing.T, name string, result selectedAccuracyResult) {
		t.Helper()
		for _, strategy := range []struct {
			name    string
			metrics [metricCount]measuredMetric
		}{
			{"random_sampling", result.random},
			{"cyclic_self_mending_scaled", result.cyclic},
		} {
			for i, metric := range strategy.metrics {
				if metric.gt == 0 {
					t.Fatalf("%s %s %s ground truth is zero", name, strategy.name, selectedMetricNames[i])
				}
				records = append(records, []string{
					name, strategy.name, selectedMetricNames[i],
					strconv.FormatFloat(metric.gt, 'g', 17, 64),
					strconv.FormatFloat(metric.measured/metric.gt, 'g', 17, 64),
				})
			}
		}
	}

	for _, exponent := range []float64{1.5, 1.2, 1.3} {
		name := fmt.Sprintf("zipf_%.1f", exponent)
		t.Run(name, func(t *testing.T) {
			result := runSelectedAccuracyStream(t, func(consume func(string)) error {
				zipf := rand.NewZipf(
					rand.New(rand.NewSource(zipfSeed)), exponent, 1,
					uint64(zipfSupport-1),
				)
				for i := 0; i < zipfLength; i++ {
					consume(strconv.FormatUint(zipf.Uint64(), 10))
				}
				return nil
			})
			appendResult(t, name, result)
		})
	}

	for _, dataset := range []struct{ name, path string }{
		{"mawi_five_tuple", fiveTuple},
		{"mawi_src_dst", ipPair},
	} {
		t.Run(dataset.name, func(t *testing.T) {
			result := runSelectedAccuracyStream(t, func(consume func(string)) error {
				return readSelectedTrace(dataset.path, uint64(traceLength), consume)
			})
			appendResult(t, dataset.name, result)
		})
	}

	if t.Failed() {
		return
	}
	file, err := os.Create(output)
	if err != nil {
		t.Fatal(err)
	}
	writer := csv.NewWriter(file)
	err = writer.WriteAll(records)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d result rows to %s", len(records)-1, output)
}

type selectedAccuracyResult struct {
	cyclic [metricCount]measuredMetric
	random [metricCount]measuredMetric
}

func runSelectedAccuracyStream(
	t *testing.T,
	produce func(consume func(string)) error,
) selectedAccuracyResult {
	t.Helper()
	cyclic, err := sm.NewCyclicInterleavedSelfMendingCountMinSketch(
		selectedRows, selectedColumns, selectedSubSketches, selectedHashSeed,
		selectedSplitSeed, selectedMinColumns*selectedSubSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer cyclic.FreeCountSketch()
	randomProbe, err := sm.NewRandomProbeSelfMendingCountMinSketch(
		selectedRows, selectedColumns, selectedHashSeed,
		selectedRandomSeed, selectedMinColumns,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer randomProbe.FreeCountSketch()

	truth := make(map[string]uint64)
	cyclicActual := newActualErrorMeasurement(selectedSubSketches)
	randomActual := newActualErrorMeasurement(1)
	insertedBySubSketch := make([]uint64, selectedSubSketches)
	var count uint64
	err = produce(func(key string) {
		count++
		truth[key]++
		trueCount := float64(truth[key])

		cyclic.SelfMendingCMProcessing(key, 1)
		cyclicOvercount := cyclic.EstimateString(key) - trueCount
		if cyclicOvercount < 0 {
			t.Fatalf("cyclic underestimated key %q after %d inserts", key, count)
		}
		subSketchIndex := -1
		for i := range insertedBySubSketch {
			inserted := cyclic.InsertedElements(i)
			if inserted != insertedBySubSketch[i] {
				if inserted != insertedBySubSketch[i]+1 || subSketchIndex != -1 {
					t.Fatalf("unexpected cyclic insertion counts after %d keys", count)
				}
				insertedBySubSketch[i] = inserted
				subSketchIndex = i
			}
		}
		if subSketchIndex == -1 {
			t.Fatalf("cyclic insertion did not update a sub-sketch after %d keys", count)
		}
		cyclicActual.add(cyclicOvercount, count, subSketchIndex)

		randomProbe.SelfMendingCMProcessing(key, 1)
		randomOvercount := randomProbe.EstimateString(key) - trueCount
		if randomOvercount < 0 {
			t.Fatalf("random sampling underestimated key %q after %d inserts", key, count)
		}
		randomActual.add(randomOvercount, count, 0)

		if count%1_000_000 == 0 {
			t.Logf("processed %d keys (%d distinct)", count, len(truth))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("empty workload")
	}
	t.Logf("finished %d keys (%d distinct)", count, len(truth))

	return selectedAccuracyResult{
		cyclic: [metricCount]measuredMetric{
			{measured: cyclic.ScaledAvg(), gt: cyclicActual.total.average()},
			{measured: cyclic.ScaledAvgRelative(), gt: cyclicActual.total.relativeAverage()},
			{measured: cyclic.ScaledAvgEWMA(), gt: cyclicActual.weightedEWMA()},
		},
		random: [metricCount]measuredMetric{
			{measured: randomProbe.AvgUnseenError(), gt: randomActual.total.average()},
			{measured: randomProbe.AvgRelativeUnseenError(), gt: randomActual.total.relativeAverage()},
			{measured: randomProbe.EWMAUnseenError(), gt: randomActual.total.ewma},
		},
	}
}

func readSelectedTrace(path string, limit uint64, consume func(string)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var count uint64
	for scanner.Scan() {
		if count == limit {
			break
		}
		key := scanner.Text()
		if key == "" {
			continue
		}
		consume(key)
		count++
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if count != limit {
		return fmt.Errorf("%s has %d non-empty keys; need %d", path, count, limit)
	}
	return nil
}

func selectedEnvInt(name string, fallback int) int {
	if value := os.Getenv(name); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			return parsed
		}
	}
	return fallback
}

type actualErrorAccumulator struct {
	sum         float64
	relativeSum float64
	ewma        float64
	samples     uint64
}

func (a *actualErrorAccumulator) add(value float64, normalizationCount uint64) {
	a.sum += value
	if normalizationCount > 0 {
		a.relativeSum += value / float64(normalizationCount)
	}
	a.samples++
	if a.samples == 1 {
		a.ewma = value
	} else {
		a.ewma = sm.EWMAUnseenAlpha*value + (1-sm.EWMAUnseenAlpha)*a.ewma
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

type actualErrorMeasurement struct {
	total       actualErrorAccumulator
	bySubSketch []actualErrorAccumulator
}

func newActualErrorMeasurement(subSketches int) *actualErrorMeasurement {
	return &actualErrorMeasurement{bySubSketch: make([]actualErrorAccumulator, subSketches)}
}

func (m *actualErrorMeasurement) add(value float64, normalizationCount uint64, subSketchIndex int) {
	m.total.add(value, normalizationCount)
	m.bySubSketch[subSketchIndex].add(value, normalizationCount)
}

func (m actualErrorMeasurement) weightedEWMA() float64 {
	var weightedSum float64
	var samples uint64
	for _, actual := range m.bySubSketch {
		weightedSum += actual.ewma * float64(actual.samples)
		samples += actual.samples
	}
	if samples == 0 {
		return 0
	}
	return weightedSum / float64(samples)
}
