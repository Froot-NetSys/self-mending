package tests

import (
	"encoding/csv"
	"math/rand"
	"os"
	"strconv"
	"testing"

	sm "github.com/froot-netsys/self-mending"
)

var sensitivitySubSketchCounts = [...]int{2, 4, 8}

type sensitivityResult struct {
	subSketches int
	metrics     [metricCount]measuredMetric
}

// TestScaledCyclicSubSketchSensitivity keeps the total counter count fixed
// while comparing cyclic self-mending with 2, 4, and 8 sub-sketches.
func TestScaledCyclicSubSketchSensitivity(t *testing.T) {
	output := os.Getenv("SENSITIVITY_RESULTS_CSV")
	if output == "" {
		t.Skip("set SENSITIVITY_RESULTS_CSV to run the sensitivity workloads")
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

	records := [][]string{{"workload", "sub_sketches", "metric", "gt", "measured_gt_ratio"}}
	appendResults := func(t *testing.T, name string, results []sensitivityResult) {
		t.Helper()
		for _, result := range results {
			for i, metric := range result.metrics {
				if metric.gt == 0 {
					t.Fatalf("%s %d sub-sketches %s ground truth is zero", name, result.subSketches, selectedMetricNames[i])
				}
				records = append(records, []string{
					name,
					strconv.Itoa(result.subSketches),
					selectedMetricNames[i],
					strconv.FormatFloat(metric.gt, 'g', 17, 64),
					strconv.FormatFloat(metric.measured/metric.gt, 'g', 17, 64),
				})
			}
		}
	}

	for _, exponent := range []float64{1.5, 1.2, 1.3, 1.05} {
		name := "zipf_" + strconv.FormatFloat(exponent, 'f', -1, 64)
		t.Run(name, func(t *testing.T) {
			results := runSensitivityStream(t, func(consume func(string)) error {
				zipf := rand.NewZipf(
					rand.New(rand.NewSource(zipfSeed)), exponent, 1,
					uint64(zipfSupport-1),
				)
				for i := 0; i < zipfLength; i++ {
					consume(strconv.FormatUint(zipf.Uint64(), 10))
				}
				return nil
			})
			appendResults(t, name, results)
		})
	}

	for _, dataset := range []struct{ name, path string }{
		{"mawi_five_tuple", fiveTuple},
		{"mawi_src_dst", ipPair},
	} {
		t.Run(dataset.name, func(t *testing.T) {
			results := runSensitivityStream(t, func(consume func(string)) error {
				return readSelectedTrace(dataset.path, uint64(traceLength), consume)
			})
			appendResults(t, dataset.name, results)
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

type sensitivitySketch struct {
	subSketches         int
	sketch              *sm.CyclicInterleavedSelfMendingCountMinSketch
	actual              *actualErrorMeasurement
	insertedBySubSketch []uint64
}

func runSensitivityStream(t *testing.T, produce func(consume func(string)) error) []sensitivityResult {
	t.Helper()
	variants := make([]sensitivitySketch, 0, len(sensitivitySubSketchCounts))
	defer func() {
		for i := range variants {
			_ = variants[i].sketch.FreeCountSketch()
		}
	}()

	for _, subSketches := range sensitivitySubSketchCounts {
		sketch, err := sm.NewCyclicInterleavedSelfMendingCountMinSketch(
			selectedRows, selectedColumns, subSketches, selectedHashSeed,
			selectedSplitSeed, selectedMinColumns*subSketches,
		)
		if err != nil {
			t.Fatal(err)
		}
		if cells := sketch.Row() * sketch.SubSketchCol() * sketch.NumSubSketches(); cells != selectedRows*selectedColumns {
			_ = sketch.FreeCountSketch()
			t.Fatalf("%d sub-sketches have %d counters, want %d", subSketches, cells, selectedRows*selectedColumns)
		}
		variants = append(variants, sensitivitySketch{
			subSketches:         subSketches,
			sketch:              sketch,
			actual:              newActualErrorMeasurement(subSketches),
			insertedBySubSketch: make([]uint64, subSketches),
		})
	}

	truth := make(map[string]uint64)
	var count uint64
	err := produce(func(key string) {
		count++
		truth[key]++
		trueCount := float64(truth[key])

		for i := range variants {
			variant := &variants[i]
			variant.sketch.SelfMendingCMProcessing(key, 1)
			overcount := variant.sketch.EstimateString(key) - trueCount
			if overcount < 0 {
				t.Fatalf("%d sub-sketches underestimated key %q after %d inserts", variant.subSketches, key, count)
			}
			subSketchIndex := -1
			for j := range variant.insertedBySubSketch {
				inserted := variant.sketch.InsertedElements(j)
				if inserted != variant.insertedBySubSketch[j] {
					if inserted != variant.insertedBySubSketch[j]+1 || subSketchIndex != -1 {
						t.Fatalf("unexpected insertion counts for %d sub-sketches after %d keys", variant.subSketches, count)
					}
					variant.insertedBySubSketch[j] = inserted
					subSketchIndex = j
				}
			}
			if subSketchIndex == -1 {
				t.Fatalf("%d sub-sketches did not record insertion after %d keys", variant.subSketches, count)
			}
			variant.actual.add(overcount, count, subSketchIndex)
		}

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

	results := make([]sensitivityResult, 0, len(variants))
	for i := range variants {
		variant := &variants[i]
		if inserted := variant.sketch.TotalInsertedElements(); inserted != count {
			t.Fatalf("%d sub-sketches recorded %d inserts, want %d", variant.subSketches, inserted, count)
		}
		results = append(results, sensitivityResult{
			subSketches: variant.subSketches,
			metrics: [metricCount]measuredMetric{
				{measured: variant.sketch.ScaledAvg(), gt: variant.actual.total.average()},
				{measured: variant.sketch.ScaledAvgRelative(), gt: variant.actual.total.relativeAverage()},
				{measured: variant.sketch.ScaledAvgEWMA(), gt: variant.actual.weightedEWMA()},
			},
		})
	}
	return results
}
