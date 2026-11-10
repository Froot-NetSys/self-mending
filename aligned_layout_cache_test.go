package self_mending

import (
	"hash/fnv"
	"math"
	"testing"
)

// alignedEstimateDigest feeds a fixed key stream through aligned, unaligned and
// plain sketches, expanding the aligned ones row by row mid-stream, and hashes
// the bits of every estimate, unseen-error statistic, clone, merge and range
// estimate. The golden value was recorded on the code before the aligned layout
// cache, so any change to positions, cells or estimates changes the digest.
func alignedEstimateDigest(t *testing.T) uint64 {
	t.Helper()
	const (
		inserts     = 120_000
		expandEvery = 15_000
		queries     = 5_000
	)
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

	aligned, err := NewAlignedSelfMeasuringCountMinSketchAtStep(5, 0, 2, testSeed, benchSplit, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer aligned.FreeCountSketch()
	alignedNarrow, err := NewAlignedSelfMeasuringCountMinSketchAtStep(5, 3, 2, testSeed, benchSplit, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer alignedNarrow.FreeCountSketch()
	unaligned, err := NewSelfMeasuringCountMinSketchWithSubSketches(5, 1210, 2, testSeed, benchSplit, 128)
	if err != nil {
		t.Fatal(err)
	}
	defer unaligned.FreeCountSketch()
	plain, err := NewCountMinSketch(5, 920, testSeed, 920)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.FreeCountSketch()

	for i := 0; i < inserts; i++ {
		key := keys[(i*7919)%len(keys)]
		delta := float64(i%1500 + 1)
		aligned.SelfMendingCMProcessing(key, delta)
		alignedNarrow.SelfMendingCMProcessing(key, delta)
		unaligned.SelfMendingCMProcessing(key, delta)
		plain.CMProcessing(key, delta)
		if (i+1)%expandEvery == 0 {
			if err := aligned.ExpandOneRow(); err != nil {
				t.Fatal(err)
			}
		}
	}

	clone, err := aligned.Clone()
	if err != nil {
		t.Fatal(err)
	}
	defer clone.FreeCountSketch()
	merged, err := Merge([]SelfMendingCountMinSketch{alignedNarrow, aligned})
	if err != nil {
		t.Fatal(err)
	}
	defer merged.FreeCountSketch()
	efficient, err := EfficientMerge([]SelfMendingCountMinSketch{alignedNarrow, aligned})
	if err != nil {
		t.Fatal(err)
	}
	defer efficient.FreeCountSketch()

	for _, s := range []SelfMendingCountMinSketch{aligned, alignedNarrow, unaligned, clone, merged, efficient} {
		put(s.WeightedAvgUnseenError())
		put(s.WeightedAvgEWMAUnseenError())
		put(s.WeightedAvgRelativeUnseenError())
		put(s.TotalEWMAUnseenError())
		put(float64(s.CellCount()))
	}
	for q := 0; q < queries; q++ {
		key := keys[(q*104729)%len(keys)]
		put(aligned.EstimateString(key))
		put(alignedNarrow.EstimateString(key))
		put(unaligned.EstimateString(key))
		put(clone.EstimateString(key))
		put(merged.EstimateString(key))
		put(efficient.EstimateString(key))
		put(plain.EstimateString(key))
		put(RangeEstimate(key, []SelfMendingCountMinSketch{alignedNarrow, aligned}))
	}
	return digest.Sum64()
}

func TestAlignedEstimatesMatchGolden(t *testing.T) {
	const golden = 0x3937f6a5d13bf5f1
	if got := alignedEstimateDigest(t); got != golden {
		t.Fatalf("estimate digest = %#x, want %#x (estimates changed)", got, golden)
	}
}

// checkAlignedCache asserts that the cached per-row base offsets and routing
// bits equal what rowLayout and alignedLayout derive from alignedStep.
func checkAlignedCache(t *testing.T, s *CountMinSketch, context string) {
	t.Helper()
	baseWidth, expandedRows, _ := alignedLayout(s.row, s.global_min_col, s.alignedStep)
	level := uint(s.alignedStep / s.row)
	for r := 0; r < s.row; r++ {
		base, width := s.rowLayout(r)
		wantBits := level
		if r < expandedRows {
			wantBits++
		}
		if s.alignedRowBase[r] != base || s.alignedRowBits[r] != wantBits {
			t.Fatalf("%s: step %d row %d: cache (base %d, bits %d), want (base %d, bits %d)",
				context, s.alignedStep, r, s.alignedRowBase[r], s.alignedRowBits[r], base, wantBits)
		}
		if width != baseWidth<<(wantBits-level) {
			t.Fatalf("%s: step %d row %d: width %d inconsistent with %d routing bits", context, s.alignedStep, r, width, wantBits)
		}
	}
}

func TestAlignedCacheTracksLayout(t *testing.T) {
	for _, row := range []int{1, 3, CM_ROW_NO} {
		for _, globalMin := range []int{64, 100} {
			s, err := newAlignedCountMinSketchAtStep(row, testSeed, globalMin, 0)
			if err != nil {
				t.Fatal(err)
			}
			checkAlignedCache(t, &s, "construct")
			maxStep := alignedMaxStep(row, globalMin)
			for s.alignedStep < maxStep {
				if err := s.ExpandOneRow(); err != nil {
					t.Fatal(err)
				}
				checkAlignedCache(t, &s, "ExpandOneRow")
				if s.alignedStep%4 == 1 {
					clone, err := s.Clone()
					if err != nil {
						t.Fatal(err)
					}
					checkAlignedCache(t, &clone, "Clone")
					clone.FreeCountSketch()
				}
			}
			s.FreeCountSketch()

			// Multi-step expansion (used by Merge to widen to the widest step).
			for _, target := range []int{row, 2*row + row/2, maxStep} {
				s, err := newAlignedCountMinSketchAtStep(row, testSeed, globalMin, 0)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.expandAlignedToStep(target); err != nil {
					t.Fatal(err)
				}
				checkAlignedCache(t, &s, "expandAlignedToStep")
				s.FreeCountSketch()
			}
		}
	}

	// Self-mending wrappers: constructors at a step, ExpandOneRow, and both merges.
	a, err := NewAlignedSelfMeasuringCountMinSketchAtStep(5, 2, 2, testSeed, benchSplit, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer a.FreeCountSketch()
	b, err := NewAlignedSelfMeasuringCountMinSketch(5, 512, testSeed, benchSplit, 256)
	if err != nil {
		t.Fatal(err)
	}
	defer b.FreeCountSketch()
	if err := b.ExpandOneRow(); err != nil {
		t.Fatal(err)
	}
	merged, err := Merge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatal(err)
	}
	defer merged.FreeCountSketch()
	efficient, err := EfficientMerge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatal(err)
	}
	defer efficient.FreeCountSketch()
	for _, s := range []SelfMendingCountMinSketch{a, b, merged, efficient} {
		for i := range s.cm {
			checkAlignedCache(t, &s.cm[i], "self-mending")
		}
	}
}
