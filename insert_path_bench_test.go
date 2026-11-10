package self_mending

import (
	"fmt"
	"testing"
)

// Insert-path benchmarks for each CountMinSketch layout: one sub-sketch, two
// unaligned sub-sketches, two aligned sub-sketches at several expansion steps,
// and a plain CMS for reference. Keys are IPv4-like strings, the insert delta is
// a packet size, so the numbers match a flow-size workload.
//
//	go test -run='^$' -bench='Insert(Path|PlainCMS)' -count=6 -benchmem

const (
	insertPathKeyCount = 500_000
	insertPathDelta    = 1500
)

var insertPathKeys = func() []string {
	keys := make([]string, insertPathKeyCount)
	for i := range keys {
		keys[i] = fmt.Sprintf("%d.%d.%d.%d", 10+i%200, (i/200)%256, (i/51200)%256, (i*7)%256)
	}
	return keys
}()

func runSelfMendingInsert(b *testing.B, s SelfMendingCountMinSketch, err error) {
	if err != nil {
		b.Fatal(err)
	}
	defer s.FreeCountSketch()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.SelfMendingCMProcessing(insertPathKeys[i%len(insertPathKeys)], insertPathDelta)
	}
}

func BenchmarkInsertPathOneSub(b *testing.B) {
	s, err := NewSelfMeasuringCountMinSketchWithSubSketches(5, 920, 1, testSeed, benchSplit, 128)
	runSelfMendingInsert(b, s, err)
}

func BenchmarkInsertPathTwoSubUnaligned(b *testing.B) {
	s, err := NewSelfMeasuringCountMinSketchWithSubSketches(5, 1210, 2, testSeed, benchSplit, 128)
	runSelfMendingInsert(b, s, err)
}

func BenchmarkInsertPathTwoSubAligned(b *testing.B) {
	for _, step := range []int{0, 5, 7, 10} {
		b.Run(fmt.Sprintf("step=%d", step), func(b *testing.B) {
			s, err := NewAlignedSelfMeasuringCountMinSketchAtStep(5, step, 2, testSeed, benchSplit, 256)
			runSelfMendingInsert(b, s, err)
		})
	}
}

func BenchmarkInsertPlainCMS(b *testing.B) {
	s, err := NewCountMinSketch(5, 920, testSeed, 920)
	if err != nil {
		b.Fatal(err)
	}
	defer s.FreeCountSketch()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.CMProcessing(insertPathKeys[i%len(insertPathKeys)], insertPathDelta)
	}
}
