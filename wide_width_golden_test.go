package self_mending

import (
	"hash/fnv"
	"math"
	"testing"
)

// wideEstimateDigest hashes the estimates of plain and aligned sketches whose
// widths lie between the routing anchor (4096) and 65536 columns. The golden
// value was recorded when the width cap was 65536, so raising the cap further
// must leave every sketch up to that width bit-identical.
func wideEstimateDigest(t *testing.T) uint64 {
	t.Helper()
	digest := fnv.New64a()
	put := func(v float64) {
		bits := math.Float64bits(v)
		var buf [8]byte
		for i := range buf {
			buf[i] = byte(bits >> (8 * i))
		}
		digest.Write(buf[:])
	}
	keys := insertPathKeys
	var plain []CountMinSketch
	for _, col := range []int{8192, 20000, 65536} {
		s, err := NewCountMinSketch(5, col, testSeed, 128)
		if err != nil {
			t.Fatal(err)
		}
		defer s.FreeCountSketch()
		plain = append(plain, s)
	}
	// 128 total columns over 2 sub-sketches doubled 9 levels: 32768 per sub-sketch.
	aligned, err := NewAlignedSelfMeasuringCountMinSketchAtStep(5, 45, 2, testSeed, benchSplit, 128)
	if err != nil {
		t.Fatal(err)
	}
	defer aligned.FreeCountSketch()
	for i := 0; i < 100_000; i++ {
		key := keys[(i*7919)%len(keys)]
		delta := float64(i%1500 + 1)
		for _, s := range plain {
			s.CMProcessing(key, delta)
		}
		aligned.SelfMendingCMProcessing(key, delta)
	}
	put(aligned.WeightedAvgUnseenError())
	put(float64(aligned.CellCount()))
	for q := 0; q < 5_000; q++ {
		key := keys[(q*104729)%len(keys)]
		for _, s := range plain {
			put(s.EstimateString(key))
		}
		put(aligned.EstimateString(key))
	}
	return digest.Sum64()
}

func TestWideEstimatesMatchGolden(t *testing.T) {
	const golden uint64 = 0xef0563f449ae3ef1
	if got := wideEstimateDigest(t); got != golden {
		t.Fatalf("estimate digest = %#x, want %#x (estimates at widths up to 65536 changed)", got, golden)
	}
}
