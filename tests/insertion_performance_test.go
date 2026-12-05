package tests

import (
	"math/rand"
	"strconv"
	"testing"

	sm "github.com/froot-netsys/self-mending"
	"github.com/froot-netsys/self-mending/baselines/imc21"
	"github.com/froot-netsys/self-mending/baselines/scream"
)

const (
	benchmarkRows        = 5
	benchmarkColumns     = 4096
	benchmarkSubSketches = 4

	benchmarkSupport    = 1 << 19
	benchmarkStreamSize = 1 << 22
	useZipfStream       = true

	zipfS = 1.5
	zipfV = 1.0

	hashSeed   = uint64(0x10E568975F7EC963)
	splitSeed  = uint32(0xABCDEF)
	randomSeed = int64(42)
	streamSeed = int64(21)
	globalMin  = 128

	screamHHThreshold = 100.0
	imc21Delta        = 0.05
)

var measurementSink float64

type insertionBenchmarkSketch struct {
	insert         func(string, float64)
	measurement    func() float64
	candidateCount func() int
	close          func() error
}

type weightedInsertionSketch interface {
	SelfMendingCMProcessing(string, float64)
	WeightedAvgUnseenError() float64
	FreeCountSketch() error
}

func wrapWeightedSketch[S weightedInsertionSketch](
	sketch S,
	err error,
) (insertionBenchmarkSketch, error) {
	if err != nil {
		return insertionBenchmarkSketch{}, err
	}

	return insertionBenchmarkSketch{
		insert:      sketch.SelfMendingCMProcessing,
		measurement: sketch.WeightedAvgUnseenError,
		close:       sketch.FreeCountSketch,
	}, nil
}

func groupedBenchmarkFactory[S weightedInsertionSketch](
	constructor func(int, int, int, uint64, uint32, int) (S, error),
) func() (insertionBenchmarkSketch, error) {
	return func() (insertionBenchmarkSketch, error) {
		return wrapWeightedSketch(constructor(
			benchmarkRows,
			benchmarkColumns,
			benchmarkSubSketches,
			hashSeed,
			splitSeed,
			globalMin*benchmarkSubSketches,
		))
	}
}

func regularBenchmarkFactory() (insertionBenchmarkSketch, error) {
	sketch, err := sm.NewSelfMeasuringCountMinSketchWithSubSketches(
		benchmarkRows,
		benchmarkColumns,
		benchmarkSubSketches,
		hashSeed,
		splitSeed,
		globalMin*benchmarkSubSketches,
	)
	return wrapWeightedSketch(&sketch, err)
}

func randomProbeBenchmarkFactory() (insertionBenchmarkSketch, error) {
	sketch, err := sm.NewRandomProbeSelfMendingCountMinSketch(
		benchmarkRows,
		benchmarkColumns,
		hashSeed,
		randomSeed,
		globalMin,
	)
	if err != nil {
		return insertionBenchmarkSketch{}, err
	}

	return insertionBenchmarkSketch{
		insert:      sketch.SelfMendingCMProcessing,
		measurement: sketch.AvgUnseenError,
		close:       sketch.FreeCountSketch,
	}, nil
}

func screamBenchmarkFactory() (insertionBenchmarkSketch, error) {
	var currentKey string
	// A fixed timestamp keeps every insertion in the same fixed-width window.
	manager, err := scream.NewTumblingWindowManager(scream.TumblingConfig{
		WindowSize:   1,
		Rows:         benchmarkRows,
		Seed:         hashSeed,
		InitialWidth: benchmarkColumns,
		MinWidth:     benchmarkColumns,
		MaxWidth:     benchmarkColumns,
		HHThreshold:  screamHHThreshold,
		Key: func(_ string, _ int64, _ float64) string {
			return currentKey
		},
		Weight: func(_ string, _ int64, value float64) float64 {
			return value
		},
	})
	if err != nil {
		return insertionBenchmarkSketch{}, err
	}
	return insertionBenchmarkSketch{
		insert: func(key string, delta float64) {
			currentKey = key
			if err := manager.Insert("benchmark", 0, delta); err != nil {
				panic(err)
			}
		},
		measurement: func() float64 {
			window, ok := manager.CurrentWindow("benchmark")
			if !ok {
				panic("SCREAM benchmark has no current window")
			}
			return window.CurrentPrecision(screamHHThreshold)
		},
		candidateCount: func() int {
			window, ok := manager.CurrentWindow("benchmark")
			if !ok {
				return 0
			}
			return window.CandidateCount()
		},
		close: func() error { return nil },
	}, nil
}

func imc21BenchmarkFactory() (insertionBenchmarkSketch, error) {
	sketch, err := imc21.NewCountMinSketch(benchmarkRows, benchmarkColumns, hashSeed)
	if err != nil {
		return insertionBenchmarkSketch{}, err
	}
	return insertionBenchmarkSketch{
		insert: sketch.Add,
		measurement: func() float64 {
			bound, err := imc21.ErrorBound(sketch, imc21Delta)
			if err != nil {
				panic(err)
			}
			return bound
		},
		close: func() error { return nil },
	}, nil
}

func makeBenchmarkStream() []string {
	keys := make([]string, benchmarkSupport)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}

	rng := rand.New(rand.NewSource(streamSeed))
	stream := make([]string, benchmarkStreamSize)

	if useZipfStream {
		zipf := rand.NewZipf(
			rng,
			zipfS,
			zipfV,
			uint64(benchmarkSupport-1),
		)

		for i := range stream {
			stream[i] = keys[int(zipf.Uint64())]
		}

		return stream
	}

	for i := range stream {
		stream[i] = keys[rng.Intn(benchmarkSupport)]
	}

	return stream
}

func streamName() string {
	if useZipfStream {
		return "zipf"
	}
	return "uniform"
}

func insertionBenchmarkStream(b *testing.B) []string {
	b.Helper()
	if benchmarkSubSketches < 2 {
		b.Fatal("at least two sub-sketches are required")
	}
	if benchmarkSubSketches%2 != 0 {
		b.Fatal("paired self-mending requires an even number of sub-sketches")
	}
	if benchmarkColumns%benchmarkSubSketches != 0 {
		b.Fatal("columns must be divisible by the number of sub-sketches")
	}
	if benchmarkColumns/benchmarkSubSketches < globalMin {
		b.Fatal("each sub-sketch must have at least globalMin columns")
	}
	if benchmarkStreamSize&(benchmarkStreamSize-1) != 0 {
		b.Fatal("stream size must be a power of two")
	}

	return makeBenchmarkStream()
}

func BenchmarkInsertionPerformance(b *testing.B) {
	stream := insertionBenchmarkStream(b)
	distribution := streamName()
	subSketchName := "subsketches=" + strconv.Itoa(benchmarkSubSketches)

	benchmarkCases := []struct {
		name             string
		newSketch        func() (insertionBenchmarkSketch, error)
		measurementEvery int
	}{
		{
			name:      distribution + "/regular/" + subSketchName,
			newSketch: regularBenchmarkFactory,
		},
		{
			name: distribution + "/paired/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewPairedSelfMendingCountMinSketch,
			),
		},
		{
			name: distribution + "/cyclic-interleaved/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewCyclicInterleavedSelfMendingCountMinSketch,
			),
		},
		{
			name: distribution + "/round-robin-interleaved/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewRoundRobinInterleavedSelfMendingCountMinSketch,
			),
		},
		{
			name: distribution + "/hashed-interleaved/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewHashedInterleavedSelfMendingCountMinSketch,
			),
		},
		{
			name: distribution + "/adaptive-cyclic-interleaved/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewAdaptiveCyclicInterleavedSelfMendingCountMinSketch,
			),
		},
		{
			name: distribution + "/mass-deficit-interleaved/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewMassDeficitInterleavedSelfMendingCountMinSketch,
			),
		},
		{
			name: distribution + "/all-probe-interleaved/" + subSketchName,
			newSketch: groupedBenchmarkFactory(
				sm.NewAllProbeInterleavedSelfMendingCountMinSketch,
			),
		},
		{
			name:      distribution + "/random-probe",
			newSketch: randomProbeBenchmarkFactory,
		},
		{
			name:             distribution + "/scream-hh-precision",
			newSketch:        screamBenchmarkFactory,
			measurementEvery: 1,
		},
		{
			name:             distribution + "/imc21-error-bound",
			newSketch:        imc21BenchmarkFactory,
			measurementEvery: 1,
		},
	}

	for _, benchmarkCase := range benchmarkCases {
		b.Run(benchmarkCase.name, func(b *testing.B) {
			runInsertionBenchmark(b, stream, benchmarkCase.newSketch, benchmarkCase.measurementEvery)
		})
	}
}

// Use a fixed -benchtime (for example 100000x) so all methods and intervals
// see the same stream prefix and SCREAM tracks the same set of candidates.
func BenchmarkInsertionMeasurementCadence(b *testing.B) {
	stream := insertionBenchmarkStream(b)
	distribution := streamName()
	b.Run(distribution+"/cyclic-interleaved", func(b *testing.B) {
		runInsertionBenchmark(b, stream, groupedBenchmarkFactory(sm.NewCyclicInterleavedSelfMendingCountMinSketch), 0)
	})
	b.Run(distribution+"/random-probe", func(b *testing.B) {
		runInsertionBenchmark(b, stream, randomProbeBenchmarkFactory, 0)
	})
	for _, method := range []struct {
		name      string
		newSketch func() (insertionBenchmarkSketch, error)
	}{
		{"scream-hh-precision", screamBenchmarkFactory},
		{"imc21-error-bound", imc21BenchmarkFactory},
	} {
		for _, every := range []int{1, 10, 100, 1000, 10000} {
			b.Run(distribution+"/"+method.name+"/every="+strconv.Itoa(every), func(b *testing.B) {
				runInsertionBenchmark(b, stream, method.newSketch, every)
			})
		}
	}
}

// A zero interval uses the sketch's built-in per-insertion probing and reads
// its accumulated signal after timing. A positive interval times fresh
// measurement calls after insertions K, 2K, and so on.
func runInsertionBenchmark(b *testing.B, stream []string, newSketch func() (insertionBenchmarkSketch, error), measurementEvery int) {
	b.Helper()
	sketch, err := newSketch()
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		_ = sketch.close()
	})

	mask := len(stream) - 1
	var lastMeasurement float64
	measurements := 0
	b.ReportAllocs()
	b.ResetTimer()
	if measurementEvery == 0 {
		for i := 0; i < b.N; i++ {
			sketch.insert(stream[i&mask], 1)
		}
	} else {
		nextMeasurement := measurementEvery
		for i := 0; i < b.N; i++ {
			sketch.insert(stream[i&mask], 1)
			if i+1 == nextMeasurement {
				lastMeasurement = sketch.measurement()
				measurements++
				nextMeasurement += measurementEvery
			}
		}
	}
	b.StopTimer()

	if measurementEvery == 0 {
		lastMeasurement = sketch.measurement()
	} else {
		if want := b.N / measurementEvery; measurements != want {
			b.Fatalf("got %d measurements after %d insertions, want %d", measurements, b.N, want)
		}
		b.ReportMetric(float64(measurements), "measurements")
	}
	measurementSink = lastMeasurement
	if sketch.candidateCount != nil {
		b.ReportMetric(float64(sketch.candidateCount()), "candidates")
	}
}
