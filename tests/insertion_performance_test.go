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
	var lastPrecision float64
	return insertionBenchmarkSketch{
		insert: func(key string, delta float64) {
			currentKey = key
			if err := manager.Insert("benchmark", 0, delta); err != nil {
				panic(err)
			}
			window, ok := manager.CurrentWindow("benchmark")
			if !ok {
				panic("SCREAM benchmark has no current window")
			}
			lastPrecision = window.CurrentPrecision(screamHHThreshold)
		},
		measurement: func() float64 { return lastPrecision },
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
	var lastBound float64
	return insertionBenchmarkSketch{
		insert: func(key string, delta float64) {
			sketch.Add(key, delta)
			lastBound, err = imc21.ErrorBound(sketch, imc21Delta)
			if err != nil {
				panic(err)
			}
		},
		measurement: func() float64 { return lastBound },
		close:       func() error { return nil },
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

func BenchmarkInsertionPerformance(b *testing.B) {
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

	stream := makeBenchmarkStream()
	mask := len(stream) - 1
	distribution := streamName()
	subSketchName := "subsketches=" + strconv.Itoa(benchmarkSubSketches)

	benchmarkCases := []struct {
		name      string
		newSketch func() (insertionBenchmarkSketch, error)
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
			name:      distribution + "/scream-hh-precision",
			newSketch: screamBenchmarkFactory,
		},
		{
			name:      distribution + "/imc21-error-bound",
			newSketch: imc21BenchmarkFactory,
		},
	}

	for _, benchmarkCase := range benchmarkCases {
		b.Run(benchmarkCase.name, func(b *testing.B) {
			sketch, err := benchmarkCase.newSketch()
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.close()
			})

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sketch.insert(stream[i&mask], 1)
			}

			b.StopTimer()
			measurementSink = sketch.measurement()
			if sketch.candidateCount != nil {
				b.ReportMetric(float64(sketch.candidateCount()), "candidates")
			}
		})
	}
}
