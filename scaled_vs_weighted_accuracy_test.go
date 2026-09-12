package self_mending

import (
	"math/rand"
	"strconv"
	"testing"
)

const (
	averageMetric = iota
	relativeAverageMetric
	ewmaMetric
	metricCount
)

var comparisonMetricNames = [metricCount]string{"average", "relative average", "EWMA"}

type weightedScaledMetric struct {
	weighted float64
	scaled   float64
	gt       float64
}

type measuredMetric struct {
	measured float64
	gt       float64
}

type interleavedZipfComparison struct {
	cyclic [metricCount]weightedScaledMetric
	hashed [metricCount]weightedScaledMetric
	random [metricCount]measuredMetric
}

func runInterleavedZipfComparison(
	t *testing.T,
	workload zipfParams,
	sketch sketchParams,
) interleavedZipfComparison {
	t.Helper()

	cyclic, err := NewCyclicInterleavedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed,
		sketch.splitSeed, sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer cyclic.FreeCountSketch()

	hashed, err := NewHashedInterleavedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed,
		sketch.splitSeed, sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer hashed.FreeCountSketch()

	randomProbe, err := NewRandomProbeSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.hashSeed,
		sketch.randomProbeSeed, sketch.minColumns,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer randomProbe.FreeCountSketch()

	truth := make(map[string]uint64)
	cyclicActual := newActualErrorMeasurement(sketch.subSketches)
	hashedActual := newActualErrorMeasurement(sketch.subSketches)
	randomActual := newActualErrorMeasurement(1)
	z := rand.NewZipf(
		rand.New(rand.NewSource(workload.seed)),
		workload.s, 1, uint64(workload.support-1),
	)

	for i := 0; i < workload.n; i++ {
		key := strconv.FormatUint(z.Uint64(), 10)
		truth[key]++

		cyclic.SelfMendingCMProcessing(key, 1)
		cyclicActual.observe(
			t, "cyclic-interleaved", cyclic.EstimateString,
			key, truth[key], uint64(i+1), cyclic.splitIndex(key),
		)

		hashed.SelfMendingCMProcessing(key, 1)
		hashedActual.observe(
			t, "hashed-interleaved", hashed.EstimateString,
			key, truth[key], uint64(i+1), hashed.splitIndex(key),
		)

		randomProbe.SelfMendingCMProcessing(key, 1)
		randomActual.observe(
			t, "random-probe", randomProbe.EstimateString,
			key, truth[key], uint64(i+1), 0,
		)
	}

	summarize := func(
		interleaved *groupedSelfMendingCountMinSketch,
		measurement *actualErrorMeasurement,
	) [metricCount]weightedScaledMetric {
		return [metricCount]weightedScaledMetric{
			averageMetric: {
				weighted: interleaved.WeightedAvgUnseenError(),
				scaled:   interleaved.ScaledAvg(),
				gt:       measurement.total.average(),
			},
			relativeAverageMetric: {
				weighted: interleaved.WeightedAvgRelativeUnseenError(),
				scaled:   interleaved.ScaledAvgRelative(),
				gt:       measurement.total.relativeAverage(),
			},
			ewmaMetric: {
				weighted: interleaved.WeightedAvgEWMAUnseenError(),
				scaled:   interleaved.ScaledAvgEWMA(),
				gt:       measurement.weightedEWMA(),
			},
		}
	}

	return interleavedZipfComparison{
		cyclic: summarize(cyclic.groupedSelfMendingCountMinSketch, cyclicActual),
		hashed: summarize(hashed.groupedSelfMendingCountMinSketch, hashedActual),
		random: [metricCount]measuredMetric{
			averageMetric: {
				measured: randomProbe.AvgUnseenError(),
				gt:       randomActual.total.average(),
			},
			relativeAverageMetric: {
				measured: randomProbe.AvgRelativeUnseenError(),
				gt:       randomActual.total.relativeAverage(),
			},
			ewmaMetric: {
				measured: randomProbe.EWMAUnseenError(),
				gt:       randomActual.total.ewma,
			},
		},
	}
}

func checkWeightedScaledMetrics(
	t *testing.T,
	name string,
	metrics [metricCount]weightedScaledMetric,
	report bool,
) {
	t.Helper()
	for i, metric := range metrics {
		metricName := comparisonMetricNames[i]
		if report {
			t.Logf(
				"%s %s: weighted=%.9f WEIGHTED-GT=%.9f scaled=%.9f SCALED-GT=%.9f GT=%.9f",
				name, metricName, metric.weighted, metric.weighted-metric.gt,
				metric.scaled, metric.scaled-metric.gt, metric.gt,
			)
		}
		assertWithinFactor(t, name+" weighted "+metricName, metric.weighted, metric.gt, 4)
		assertWithinFactor(t, name+" scaled "+metricName, metric.scaled, metric.gt, 4)
	}
}

func checkRandomMetrics(
	t *testing.T,
	name string,
	metrics [metricCount]measuredMetric,
	report bool,
) {
	t.Helper()
	for i, metric := range metrics {
		metricName := comparisonMetricNames[i]
		if report {
			t.Logf(
				"%s %s: measured=%.9f MEASURED-GT=%.9f GT=%.9f",
				name, metricName, metric.measured, metric.measured-metric.gt, metric.gt,
			)
		}
		assertWithinFactor(t, name+" "+metricName, metric.measured, metric.gt, 4)
	}
}

func TestInterleavedScaledVsWeightedZipfAccuracy(t *testing.T) {
	result := runInterleavedZipfComparison(t, defaultZipfParams(), defaultSketchParams())
	checkWeightedScaledMetrics(t, "cyclic-interleaved", result.cyclic, true)
	checkWeightedScaledMetrics(t, "hashed-interleaved", result.hashed, true)
	checkRandomMetrics(t, "random-probe", result.random, true)
}

func TestInterleavedScaledVsWeightedAcrossZipfSeeds(t *testing.T) {
	const seedRuns = 5
	workload := defaultZipfParams()
	baseSeed := workload.seed + 1000
	sketch := defaultSketchParams()
	strategyNames := [2]string{"cyclic-interleaved", "hashed-interleaved"}
	var gapSums [2][metricCount][2]float64
	var randomGapSums [metricCount]float64

	for run := 0; run < seedRuns; run++ {
		workload.seed = baseSeed + int64(run)
		result := runInterleavedZipfComparison(t, workload, sketch)
		strategies := [2][metricCount]weightedScaledMetric{result.cyclic, result.hashed}

		for strategyIndex, metrics := range strategies {
			name := strategyNames[strategyIndex] + " seed=" + strconv.FormatInt(workload.seed, 10)
			checkWeightedScaledMetrics(t, name, metrics, false)
			for metricIndex, metric := range metrics {
				gapSums[strategyIndex][metricIndex][0] += metric.weighted - metric.gt
				gapSums[strategyIndex][metricIndex][1] += metric.scaled - metric.gt
			}
		}

		checkRandomMetrics(t, "random-probe seed="+strconv.FormatInt(workload.seed, 10), result.random, false)
		for metricIndex, metric := range result.random {
			randomGapSums[metricIndex] += metric.measured - metric.gt
		}
	}

	for strategyIndex, name := range strategyNames {
		for metricIndex, metricName := range comparisonMetricNames {
			t.Logf(
				"%s %s over %d seeds: AVERAGE-WEIGHTED-GT=%.9f AVERAGE-SCALED-GT=%.9f",
				name, metricName, seedRuns,
				gapSums[strategyIndex][metricIndex][0]/seedRuns,
				gapSums[strategyIndex][metricIndex][1]/seedRuns,
			)
		}
	}
	for metricIndex, metricName := range comparisonMetricNames {
		t.Logf(
			"random-probe %s over %d seeds: AVERAGE-MEASURED-GT=%.9f",
			metricName, seedRuns, randomGapSums[metricIndex]/seedRuns,
		)
	}
}
