package self_mending

import (
	"math"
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

type perSubSketchComparison struct {
	massShare            float64
	cyclicActual         [metricCount]float64
	adaptiveCyclicActual [metricCount]float64
	cyclic               [metricCount]float64
	adaptiveCyclic       [metricCount]float64
}

type interleavedZipfComparison struct {
	cyclic         [metricCount]weightedScaledMetric
	adaptiveCyclic [metricCount]weightedScaledMetric
	all            [metricCount]weightedScaledMetric
	bySubSketch    []perSubSketchComparison
	random         [metricCount]measuredMetric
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

	adaptiveCyclic, err := NewAdaptiveCyclicInterleavedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed,
		sketch.splitSeed, sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer adaptiveCyclic.FreeCountSketch()

	allProbe, err := NewAllProbeInterleavedSelfMendingCountMinSketch(
		sketch.rows, sketch.columns, sketch.subSketches, sketch.hashSeed,
		sketch.splitSeed, sketch.minColumns*sketch.subSketches,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer allProbe.FreeCountSketch()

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
	adaptiveCyclicActual := newActualErrorMeasurement(sketch.subSketches)
	allProbeActual := newActualErrorMeasurement(sketch.subSketches)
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

		adaptiveCyclic.SelfMendingCMProcessing(key, 1)
		adaptiveCyclicActual.observe(
			t, "adaptive-cyclic-interleaved", adaptiveCyclic.EstimateString,
			key, truth[key], uint64(i+1), adaptiveCyclic.splitIndex(key),
		)

		allProbe.SelfMendingCMProcessing(key, 1)
		allProbeActual.observe(
			t, "all-probe-interleaved", allProbe.EstimateString,
			key, truth[key], uint64(i+1), allProbe.splitIndex(key),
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

	totalInsertions := cyclic.TotalInsertedElements()
	bySubSketch := make([]perSubSketchComparison, sketch.subSketches)
	for index := 0; index < sketch.subSketches; index++ {
		if totalInsertions > 0 {
			share := float64(cyclic.InsertedElements(index)) /
				float64(totalInsertions)
			bySubSketch[index].massShare = share
		}

		cyclicActualForSketch := cyclicActual.bySubSketch[index]
		bySubSketch[index].cyclicActual = [metricCount]float64{
			cyclicActualForSketch.average(),
			cyclicActualForSketch.relativeAverage(),
			cyclicActualForSketch.ewma,
		}
		adaptiveActualForSketch := adaptiveCyclicActual.bySubSketch[index]
		bySubSketch[index].adaptiveCyclicActual = [metricCount]float64{
			adaptiveActualForSketch.average(),
			adaptiveActualForSketch.relativeAverage(),
			adaptiveActualForSketch.ewma,
		}
		bySubSketch[index].cyclic = [metricCount]float64{
			cyclic.AvgUnseenError(index),
			cyclic.AvgRelativeUnseenError(index),
			cyclic.EWMAUnseenError(index),
		}
		bySubSketch[index].adaptiveCyclic = [metricCount]float64{
			adaptiveCyclic.AvgUnseenError(index),
			adaptiveCyclic.AvgRelativeUnseenError(index),
			adaptiveCyclic.EWMAUnseenError(index),
		}
	}

	return interleavedZipfComparison{
		cyclic:         summarize(cyclic.groupedSelfMendingCountMinSketch, cyclicActual),
		adaptiveCyclic: summarize(adaptiveCyclic.groupedSelfMendingCountMinSketch, adaptiveCyclicActual),
		all:            summarize(allProbe.groupedSelfMendingCountMinSketch, allProbeActual),
		bySubSketch:    bySubSketch,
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
	checkWeightedScaledMetrics(t, "adaptive-cyclic-interleaved", result.adaptiveCyclic, true)
	checkWeightedScaledMetrics(t, "all-probe-interleaved", result.all, true)
	checkRandomMetrics(t, "random-probe", result.random, true)
}

func TestInterleavedScaledVsWeightedAcrossZipfSeeds(t *testing.T) {
	const (
		seedRuns      = 5
		strategyCount = 2
	)
	workload := defaultZipfParams()
	baseSeed := workload.seed + 2000
	sketch := defaultSketchParams()
	strategyNames := [strategyCount]string{"cyclic-interleaved", "adaptive-cyclic-interleaved"}
	var metricSums [strategyCount][metricCount]weightedScaledMetric
	var metricRatioSums [strategyCount][metricCount]weightedScaledMetric
	var randomMetricSums [metricCount]measuredMetric
	var randomRatioSums [metricCount]float64
	type perSubSketchAggregate struct {
		massShareSum              float64
		cyclicActualSum           float64
		adaptiveCyclicActualSum   float64
		cyclicSum                 float64
		adaptiveCyclicSum         float64
		cyclicAbsoluteGap         float64
		adaptiveCyclicAbsoluteGap float64
	}
	bySubSketch := make([]perSubSketchAggregate, sketch.subSketches)

	for run := 0; run < seedRuns; run++ {
		workload.seed = baseSeed + int64(run)
		result := runInterleavedZipfComparison(t, workload, sketch)
		strategies := [strategyCount][metricCount]weightedScaledMetric{
			result.cyclic,
			result.adaptiveCyclic,
		}

		for strategyIndex, metrics := range strategies {
			name := strategyNames[strategyIndex] + " seed=" + strconv.FormatInt(workload.seed, 10)
			checkWeightedScaledMetrics(t, name, metrics, false)
			for metricIndex, metric := range metrics {
				if metric.gt == 0 {
					t.Fatalf("%s %s GT is zero", name, comparisonMetricNames[metricIndex])
				}
				metricSums[strategyIndex][metricIndex].weighted += metric.weighted
				metricSums[strategyIndex][metricIndex].scaled += metric.scaled
				metricSums[strategyIndex][metricIndex].gt += metric.gt
				metricRatioSums[strategyIndex][metricIndex].weighted += metric.weighted / metric.gt
				metricRatioSums[strategyIndex][metricIndex].scaled += metric.scaled / metric.gt
			}
		}
		for index, comparison := range result.bySubSketch {
			aggregate := &bySubSketch[index]
			aggregate.massShareSum += comparison.massShare
			cyclicActual := comparison.cyclicActual[averageMetric]
			adaptiveCyclicActual := comparison.adaptiveCyclicActual[averageMetric]
			cyclicEstimate := comparison.cyclic[averageMetric]
			adaptiveCyclicEstimate := comparison.adaptiveCyclic[averageMetric]
			aggregate.cyclicActualSum += cyclicActual
			aggregate.adaptiveCyclicActualSum += adaptiveCyclicActual
			aggregate.cyclicSum += cyclicEstimate
			aggregate.adaptiveCyclicSum += adaptiveCyclicEstimate
			aggregate.cyclicAbsoluteGap += math.Abs(cyclicEstimate - cyclicActual)
			aggregate.adaptiveCyclicAbsoluteGap += math.Abs(
				adaptiveCyclicEstimate - adaptiveCyclicActual,
			)
		}

		checkRandomMetrics(t, "random-probe seed="+strconv.FormatInt(workload.seed, 10), result.random, false)
		for metricIndex, metric := range result.random {
			if metric.gt == 0 {
				t.Fatalf("random-probe %s GT is zero", comparisonMetricNames[metricIndex])
			}
			randomMetricSums[metricIndex].measured += metric.measured
			randomMetricSums[metricIndex].gt += metric.gt
			randomRatioSums[metricIndex] += metric.measured / metric.gt
		}
	}

	for strategyIndex, name := range strategyNames {
		for metricIndex, metricName := range comparisonMetricNames {
			sum := metricSums[strategyIndex][metricIndex]
			ratioSum := metricRatioSums[strategyIndex][metricIndex]
			t.Logf(
				"%s %s over %d seeds: AVERAGE-WEIGHTED=%.9f AVERAGE-SCALED=%.9f AVERAGE-GT=%.9f AVERAGE-WEIGHTED-RATIO=%.9f AVERAGE-SCALED-RATIO=%.9f",
				name, metricName, seedRuns,
				sum.weighted/seedRuns, sum.scaled/seedRuns,
				sum.gt/seedRuns, ratioSum.weighted/seedRuns,
				ratioSum.scaled/seedRuns,
			)
		}
	}
	for metricIndex, metricName := range comparisonMetricNames {
		sum := randomMetricSums[metricIndex]
		t.Logf(
			"random-probe %s over %d seeds: AVERAGE-MEASURED=%.9f AVERAGE-GT=%.9f AVERAGE-MEASURED-RATIO=%.9f",
			metricName, seedRuns, sum.measured/seedRuns,
			sum.gt/seedRuns, randomRatioSums[metricIndex]/seedRuns,
		)
	}

	for index, aggregate := range bySubSketch {
		cyclicGap := aggregate.cyclicAbsoluteGap / seedRuns
		adaptiveCyclicGap := aggregate.adaptiveCyclicAbsoluteGap / seedRuns
		better := "tie"
		if cyclicGap < adaptiveCyclicGap {
			better = "cyclic"
		} else if adaptiveCyclicGap < cyclicGap {
			better = "adaptive-cyclic"
		}
		t.Logf(
			"sub-sketch %d (mass %.1f%%): cyclic-actual=%.3f cyclic=%.3f (gap %.3f) adaptive-actual=%.3f adaptive-cyclic=%.3f (gap %.3f) better=%s",
			index, 100*aggregate.massShareSum/seedRuns,
			aggregate.cyclicActualSum/seedRuns,
			aggregate.cyclicSum/seedRuns, cyclicGap,
			aggregate.adaptiveCyclicActualSum/seedRuns,
			aggregate.adaptiveCyclicSum/seedRuns, adaptiveCyclicGap,
			better,
		)
	}
}
