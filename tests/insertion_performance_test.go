package tests

import (
	"math/rand"
	"strconv"
	"testing"

	sm "github.com/froot-netsys/self-mending"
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
)

var unseenErrorSink float64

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
	subSketchName :=
		"subsketches=" + strconv.Itoa(benchmarkSubSketches)

	b.Run(
		distribution+"/regular/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewSelfMeasuringCountMinSketchWithSubSketches(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/paired/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewPairedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/cyclic-interleaved/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewCyclicInterleavedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/round-robin-interleaved/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewRoundRobinInterleavedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/hashed-interleaved/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewHashedInterleavedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/adaptive-cyclic-interleaved/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewAdaptiveCyclicInterleavedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/mass-deficit-interleaved/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewMassDeficitInterleavedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/all-probe-interleaved/"+subSketchName,
		func(b *testing.B) {
			sketch, err :=
				sm.NewAllProbeInterleavedSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					benchmarkSubSketches,
					hashSeed,
					splitSeed,
					globalMin*benchmarkSubSketches,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.WeightedAvgUnseenError()
		},
	)

	b.Run(
		distribution+"/random-probe",
		func(b *testing.B) {
			sketch, err :=
				sm.NewRandomProbeSelfMendingCountMinSketch(
					benchmarkRows,
					benchmarkColumns,
					hashSeed,
					randomSeed,
					globalMin,
				)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				_ = sketch.FreeCountSketch()
			})

			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				sketch.SelfMendingCMProcessing(
					stream[i&mask],
					1,
				)
			}

			b.StopTimer()
			unseenErrorSink =
				sketch.AvgUnseenError()
		},
	)
}
