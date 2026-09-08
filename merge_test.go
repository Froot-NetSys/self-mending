package self_mending

import (
	"math"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func TestMergeTrivialAndIncompatibleCases(t *testing.T) {
	seeds := testSeed
	mk := func(row int) SelfMendingCountMinSketch {
		s, err := NewSelfMeasuringCountMinSketch(row, CM_MIN_COL_NO*2, seeds, 12345, CM_MIN_COL_NO)
		if err != nil {
			t.Fatalf("NewSelfMeasuringCountMinSketch(row=%d): %v", row, err)
		}
		return s
	}

	// Zero sketches is an error.
	if _, err := Merge(nil); err == nil {
		t.Fatalf("Merge(nil) = nil error, want error")
	}

	// One sketch merges trivially into a fresh sketch of the same shape.
	one := mk(CM_ROW_NO)
	defer func() { _ = one.FreeCountSketch() }()
	got, err := Merge([]SelfMendingCountMinSketch{one})
	if err != nil {
		t.Fatalf("Merge(single) error = %v, want nil", err)
	}
	if got.Row() != one.Row() || got.NumSubSketches() != one.NumSubSketches() {
		t.Fatalf("Merge(single) shape = (row %d, subs %d), want (row %d, subs %d)",
			got.Row(), got.NumSubSketches(), one.Row(), one.NumSubSketches())
	}
	_ = got.FreeCountSketch()

	// Two compatible sketches merge into a single sketch of the shared shape.
	twoA, twoB := mk(CM_ROW_NO), mk(CM_ROW_NO)
	defer func() { _ = twoA.FreeCountSketch() }()
	defer func() { _ = twoB.FreeCountSketch() }()
	merged, err := Merge([]SelfMendingCountMinSketch{twoA, twoB})
	if err != nil {
		t.Fatalf("Merge(two compatible) error = %v, want nil", err)
	}
	if merged.Row() != twoA.Row() || merged.NumSubSketches() != twoA.NumSubSketches() {
		t.Fatalf("Merge(two) shape = (row %d, subs %d), want (row %d, subs %d)",
			merged.Row(), merged.NumSubSketches(), twoA.Row(), twoA.NumSubSketches())
	}
	_ = merged.FreeCountSketch()

	// Incompatible row counts are rejected.
	lo := mk(CM_ROW_NO - 1)
	defer func() { _ = lo.FreeCountSketch() }()
	if _, err := Merge([]SelfMendingCountMinSketch{one, lo}); err == nil {
		t.Fatalf("Merge(incompatible) error = nil, want a shape-mismatch error")
	}
}

func mergeRangeConfig() TumblingConfig {
	return TumblingConfig{
		WindowSize:      10,
		Origin:          0,
		Row:             4,
		Seed:            testSeed,
		SplitSeed:       0x1234,
		InitCol:         64,
		GlobalMinCMSCol: 16,
		Retain:          10,
	}
}

func TestMergeRangeAggregatesWindows(t *testing.T) {
	ps := newIndex(t, mergeRangeConfig())
	lset := labels.FromStrings("__name__", "reqs")

	// 2 samples in window 0, 2 in window 1, 1 in window 2 (window 2 stays open).
	for _, ts := range []int64{1, 2, 11, 12, 21} {
		if err := ps.SketchInsertOrCreate(lset, ts, 1); err != nil {
			t.Fatalf("insert t=%d: %v", ts, err)
		}
	}

	// Whole span [0,29] -> all three windows merge into one sketch; the stats are
	// exact and the merged sketch is available.
	mr, ok := ps.MergeRange(lset, 0, 29)
	if !ok {
		t.Fatalf("MergeRange(0,29) not ok")
	}
	if mr.Windows != 3 {
		t.Errorf("Windows = %d, want 3", mr.Windows)
	}
	if mr.Stats.Samples != 5 {
		t.Errorf("Samples = %d, want 5", mr.Stats.Samples)
	}
	if !mr.HasSketch {
		t.Errorf("HasSketch = false, want true for a multi-window merge")
	}
	if mr.MergeErr != nil {
		t.Errorf("MergeErr = %v, want nil on a successful merge", mr.MergeErr)
	}
	// Windows 0..2 span [0,10) [10,20) [20,30); the merged sketch covers their union.
	if got := mr.Sketch.MinTime(); got != 0 {
		t.Errorf("merged MinTime = %d, want 0", got)
	}
	if got := mr.Sketch.MaxTime(); got != 30 {
		t.Errorf("merged MaxTime = %d, want 30", got)
	}

	// A single-window span merges trivially: stats from that window and a usable
	// merged sketch.
	mr1, ok := ps.MergeRange(lset, 0, 9)
	if !ok {
		t.Fatalf("MergeRange(0,9) not ok")
	}
	if mr1.Windows != 1 || mr1.Stats.Samples != 2 {
		t.Errorf("single-window merge = (windows %d, samples %d), want (1, 2)", mr1.Windows, mr1.Stats.Samples)
	}
	if !mr1.HasSketch {
		t.Errorf("HasSketch = false, want true for a single-window range")
	}
	// A single window [0,10) merges into a sketch covering exactly that span.
	if got := mr1.Sketch.MinTime(); got != 0 {
		t.Errorf("single-window merged MinTime = %d, want 0", got)
	}
	if got := mr1.Sketch.MaxTime(); got != 10 {
		t.Errorf("single-window merged MaxTime = %d, want 10", got)
	}

	// Unknown series declines.
	if _, ok := ps.MergeRange(labels.FromStrings("__name__", "missing"), 0, 29); ok {
		t.Errorf("MergeRange(unknown) ok = true, want false")
	}
}

func TestMergeCountMinSketchesSameSizeValidation(t *testing.T) {
	seeds := testSeed

	a := mergeTestNewCMS(t, 2, 4, seeds, 2)
	defer func() { _ = a.FreeCountSketch() }()

	b := mergeTestNewCMS(t, 2, 4, seeds, 2)
	defer func() { _ = b.FreeCountSketch() }()

	if err := mergeCountMinSketchesSameSize(nil, b); err == nil {
		t.Fatalf("mergeCountMinSketchesSameSize(nil, b) error = nil, want error")
	}

	diffRow := mergeTestNewCMS(t, 3, 4, seeds, 2)
	defer func() { _ = diffRow.FreeCountSketch() }()
	if err := mergeCountMinSketchesSameSize(&a, diffRow); err == nil {
		t.Fatalf("merge with different row count error = nil, want error")
	}

	diffCol := mergeTestNewCMS(t, 2, 6, seeds, 2)
	defer func() { _ = diffCol.FreeCountSketch() }()
	if err := mergeCountMinSketchesSameSize(&a, diffCol); err == nil {
		t.Fatalf("merge with different col error = nil, want error")
	}

	diffSeed := mergeTestNewCMS(t, 2, 4, uint64(111)|uint64(222)<<32, 2)
	defer func() { _ = diffSeed.FreeCountSketch() }()
	if err := mergeCountMinSketchesSameSize(&a, diffSeed); err == nil {
		t.Fatalf("merge with different seed error = nil, want error")
	}
}

func TestMergeCountMinSketchesSameSizeAddsCells(t *testing.T) {
	seeds := testSeed

	a := mergeTestNewCMS(t, 2, 4, seeds, 2)
	defer func() { _ = a.FreeCountSketch() }()

	b := mergeTestNewCMS(t, 2, 4, seeds, 2)
	defer func() { _ = b.FreeCountSketch() }()

	mergeTestSetRows(t, &a, [][]float64{
		{1, 2, 3, 4},
		{5, 6, 7, 8},
	})
	mergeTestSetRows(t, &b, [][]float64{
		{10, 20, 30, 40},
		{50, 60, 70, 80},
	})

	if err := mergeCountMinSketchesSameSize(&a, b); err != nil {
		t.Fatalf("mergeCountMinSketchesSameSize: %v", err)
	}

	want := [][]float64{
		{11, 22, 33, 44},
		{55, 66, 77, 88},
	}

	testHelpersAssertRows(t, &a, want)
}

func mergeTestNewCMS(t *testing.T, row, col int, seeds uint64, globalMinCol int) CountMinSketch {
	t.Helper()

	s, err := NewCountMinSketch(row, col, seeds, globalMinCol)
	if err != nil {
		t.Fatalf("NewCountMinSketch: %v", err)
	}
	return s
}

func TestMergeSelfMendingCountMinSketchesSameSizeValidation(t *testing.T) {
	seeds := testSeed

	a := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	if err := mergeSelfMendingCountMinSketchesSameSize(nil, b); err == nil {
		t.Fatalf("merge nil destination error = nil, want error")
	}

	diffRow := testNewSelfMendingCMS(t, 3, 8, 2, seeds, 12345, 4)
	defer func() { _ = diffRow.FreeCountSketch() }()
	if err := mergeSelfMendingCountMinSketchesSameSize(&a, diffRow); err == nil {
		t.Fatalf("merge different row count error = nil, want error")
	}

	diffSubCol := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 12345, 4)
	defer func() { _ = diffSubCol.FreeCountSketch() }()
	if err := mergeSelfMendingCountMinSketchesSameSize(&a, diffSubCol); err == nil {
		t.Fatalf("merge different subCol error = nil, want error")
	}

	diffSplitSeed := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 99999, 4)
	defer func() { _ = diffSplitSeed.FreeCountSketch() }()
	if err := mergeSelfMendingCountMinSketchesSameSize(&a, diffSplitSeed); err == nil {
		t.Fatalf("merge different split seed error = nil, want error")
	}

	malformed := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = malformed.FreeCountSketch() }()
	malformed.unseenSum = malformed.unseenSum[:1]
	if err := mergeSelfMendingCountMinSketchesSameSize(&a, malformed); err == nil {
		t.Fatalf("merge malformed unseen state error = nil, want error")
	}
}

func TestMergeSelfMendingCountMinSketchesSameSizeMergesCMSAndUnseenState(t *testing.T) {
	seeds := testSeed

	a := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	mergeTestSetRows(t, &a.cm[0], [][]float64{
		{1, 2, 3, 4},
		{5, 6, 7, 8},
	})
	mergeTestSetRows(t, &b.cm[0], [][]float64{
		{10, 20, 30, 40},
		{50, 60, 70, 80},
	})

	mergeTestSetRows(t, &a.cm[1], [][]float64{
		{9, 8, 7, 6},
		{5, 4, 3, 2},
	})
	mergeTestSetRows(t, &b.cm[1], [][]float64{
		{90, 80, 70, 60},
		{50, 40, 30, 20},
	})

	a.unseenSum = []float64{12, 30}
	a.unseenSamples = []uint64{3, 5}
	a.EWMAUnseenAvg = []float64{2, 4}

	b.unseenSum = []float64{8, 10}
	b.unseenSamples = []uint64{1, 15}
	b.EWMAUnseenAvg = []float64{10, 8}

	if err := mergeSelfMendingCountMinSketchesSameSize(&a, b); err != nil {
		t.Fatalf("mergeSelfMendingCountMinSketchesSameSize: %v", err)
	}

	wantCM0 := [][]float64{
		{11, 22, 33, 44},
		{55, 66, 77, 88},
	}
	wantCM1 := [][]float64{
		{99, 88, 77, 66},
		{55, 44, 33, 22},
	}

	testHelpersAssertRows(t, &a.cm[0], wantCM0)

	testHelpersAssertRows(t, &a.cm[1], wantCM1)

	if a.unseenSum[0] != 20 || a.unseenSum[1] != 40 {
		t.Fatalf("unseenSum = %v, want [20 40]", a.unseenSum)
	}
	if a.unseenSamples[0] != 4 || a.unseenSamples[1] != 20 {
		t.Fatalf("unseenSamples = %v, want [4 20]", a.unseenSamples)
	}
	if a.EWMAUnseenAvg[0] != 4 {
		t.Fatalf("EWMAUnseenAvg[0] = %v, want 4", a.EWMAUnseenAvg[0])
	}
	if a.EWMAUnseenAvg[1] != 7 {
		t.Fatalf("EWMAUnseenAvg[1] = %v, want 7", a.EWMAUnseenAvg[1])
	}
}

func TestMergeValidation(t *testing.T) {
	seeds := testSeed

	if _, err := Merge(nil); err == nil {
		t.Fatalf("Merge(nil) error = nil, want error")
	}

	valid := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = valid.FreeCountSketch() }()

	diffRow := testNewSelfMendingCMS(t, 3, 8, 2, seeds, 12345, 4)
	defer func() { _ = diffRow.FreeCountSketch() }()
	if _, err := Merge([]SelfMendingCountMinSketch{valid, diffRow}); err == nil {
		t.Fatalf("Merge with different row count error = nil, want error")
	}

	diffSplitSeed := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 99999, 4)
	defer func() { _ = diffSplitSeed.FreeCountSketch() }()
	if _, err := Merge([]SelfMendingCountMinSketch{valid, diffSplitSeed}); err == nil {
		t.Fatalf("Merge with different split seed error = nil, want error")
	}

	diffSubSketchCount := testNewSelfMendingCMS(t, 2, 12, 3, seeds, 12345, 6)
	defer func() { _ = diffSubSketchCount.FreeCountSketch() }()
	if _, err := Merge([]SelfMendingCountMinSketch{valid, diffSubSketchCount}); err == nil {
		t.Fatalf("Merge with different sub-sketch count error = nil, want error")
	}

	malformed := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = malformed.FreeCountSketch() }()
	malformed.unseenSum = malformed.unseenSum[:1]
	if _, err := Merge([]SelfMendingCountMinSketch{valid, malformed}); err == nil {
		t.Fatalf("Merge with malformed unseen state error = nil, want error")
	}
}

func TestMergePreservesInsertedMass(t *testing.T) {
	mergers := []struct {
		name string
		fn   func([]SelfMendingCountMinSketch) (SelfMendingCountMinSketch, error)
	}{
		{"physical", Merge},
		{"efficient", EfficientMerge},
	}

	for _, tc := range mergers {
		t.Run(tc.name, func(t *testing.T) {
			a := testNewSelfMendingCMS(t, 2, 8, 2, testSeed, 12345, 4)
			b := testNewSelfMendingCMS(t, 2, 8, 2, testSeed, 12345, 4)
			defer a.FreeCountSketch()
			defer b.FreeCountSketch()

			a.SelfMendingCMProcessing("apple", 3)
			b.SelfMendingCMProcessing("banana", 5)
			wantMass := []float64{
				a.insertedMass[0] + b.insertedMass[0],
				a.insertedMass[1] + b.insertedMass[1],
			}

			merged, err := tc.fn([]SelfMendingCountMinSketch{a, b})
			if err != nil {
				t.Fatalf("merge: %v", err)
			}
			defer merged.FreeCountSketch()

			for i, want := range wantMass {
				if got := merged.insertedMass[i]; got != want {
					t.Fatalf("insertedMass[%d] = %v, want %v", i, got, want)
				}
			}
			if got, want := merged.totalInsertedMass, 8.0; got != want {
				t.Fatalf("totalInsertedMass = %v, want %v", got, want)
			}
		})
	}
}
func TestMergeExpandsAndCombinesSelfMendingSketches(t *testing.T) {
	seeds := testSeed

	wide := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 12345, 4)
	defer func() { _ = wide.FreeCountSketch() }()

	mid := testNewSelfMendingCMS(t, 2, 10, 2, seeds, 12345, 4)
	defer func() { _ = mid.FreeCountSketch() }()

	narrow := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = narrow.FreeCountSketch() }()

	mergeTestSetRows(t, &wide.cm[0], [][]float64{
		{100, 200, 300, 400, 500, 600},
		{700, 800, 900, 1000, 1100, 1200},
	})
	mergeTestSetRows(t, &wide.cm[1], [][]float64{
		{10, 20, 30, 40, 50, 60},
		{70, 80, 90, 100, 110, 120},
	})

	mergeTestSetRows(t, &mid.cm[0], [][]float64{
		{20, 30, 40, 50, 60},
		{70, 80, 90, 100, 110},
	})
	mergeTestSetRows(t, &mid.cm[1], [][]float64{
		{12, 14, 16, 18, 20},
		{22, 24, 26, 28, 30},
	})

	mergeTestSetRows(t, &narrow.cm[0], [][]float64{
		{1, 2, 3, 4},
		{5, 6, 7, 8},
	})
	mergeTestSetRows(t, &narrow.cm[1], [][]float64{
		{9, 8, 7, 6},
		{5, 4, 3, 2},
	})

	wide.unseenSum = []float64{12, 30}
	wide.unseenSamples = []uint64{3, 5}
	wide.EWMAUnseenAvg = []float64{2, 4}

	mid.unseenSum = []float64{6, 20}
	mid.unseenSamples = []uint64{2, 10}
	mid.EWMAUnseenAvg = []float64{5, 6}

	narrow.unseenSum = []float64{8, 10}
	narrow.unseenSamples = []uint64{1, 15}
	narrow.EWMAUnseenAvg = []float64{10, 8}

	merged, err := Merge([]SelfMendingCountMinSketch{narrow, wide, mid})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	defer func() { _ = merged.FreeCountSketch() }()

	if merged.SubSketchCol() != 6 {
		t.Fatalf("merged subCol = %d, want 6", merged.SubSketchCol())
	}
	if merged.NumSubSketches() != 2 {
		t.Fatalf("merged sub-sketch count = %d, want 2", merged.NumSubSketches())
	}

	wantCM0 := [][]float64{
		{121, 232, 343, 454, 561, 632},
		{775, 886, 997, 1108, 1215, 1286},
	}

	wantCM1 := [][]float64{
		{31, 42, 53, 64, 79, 82},
		{97, 108, 119, 130, 145, 148},
	}

	testHelpersAssertRows(t, &merged.cm[0], wantCM0)

	testHelpersAssertRows(t, &merged.cm[1], wantCM1)

	if merged.unseenSum[0] != 26 || merged.unseenSum[1] != 60 {
		t.Fatalf("unseenSum = %v, want [26 60]", merged.unseenSum)
	}
	if merged.unseenSamples[0] != 6 || merged.unseenSamples[1] != 30 {
		t.Fatalf("unseenSamples = %v, want [6 30]", merged.unseenSamples)
	}

	if merged.EWMAUnseenAvg[0] != float64(26.0/6.0) {
		t.Fatalf("EWMAUnseenAvg[0] = %v, want %v", merged.EWMAUnseenAvg[0], float64(26.0/6.0))
	}
	if merged.EWMAUnseenAvg[1] != float64(200.0/30.0) {
		t.Fatalf("EWMAUnseenAvg[1] = %v, want %v", merged.EWMAUnseenAvg[1], float64(200.0/30.0))
	}
}

func testNewSelfMendingCMS(
	t *testing.T,
	row int,
	col int,
	numSubSketches int,
	seeds uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) SelfMendingCountMinSketch {
	t.Helper()

	s, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		row,
		col,
		numSubSketches,
		seeds,
		splitSeed,
		globalMinCMSCol,
	)
	if err != nil {
		t.Fatalf("NewSelfMeasuringCountMinSketchWithSubSketches: %v", err)
	}
	return s
}

func mergeTestSetRows(t *testing.T, s *CountMinSketch, rows [][]float64) {
	t.Helper()

	for r, vals := range rows {
		if len(vals) != s.col {
			t.Fatalf("row %d length = %d, want %d", r, len(vals), s.col)
		}
		for c, v := range vals {
			testHelpersSetCell(s, r, c, v)
		}
	}
}

// TestMergeAtFullRowWidth exercises Clone/Merge at the production row width
// (row = CM_ROW_NO > 2) rather than only the row=2 unit-test width. It is a
// regression test for a historical Clone/Merge seed bug that only surfaced at
// row > 2; the single-uint64 seed now makes that failure mode impossible by
// construction, but keeping a realistic width means a future regression is
// caught by the merge tests themselves rather than only by the higher-level
// MergeRange/stub tests.
func TestMergeAtFullRowWidth(t *testing.T) {
	seeds := testSeed

	a := testNewSelfMendingCMS(t, CM_ROW_NO, 8, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, CM_ROW_NO, 8, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	// Clone alone must succeed at row > 2 (the constructor path the bug tripped).
	clone, err := a.Clone()
	if err != nil {
		t.Fatalf("Clone at row=%d: %v", CM_ROW_NO, err)
	}
	_ = clone.FreeCountSketch()

	a.SelfMendingCMProcessing("apple", 3)
	a.SelfMendingCMProcessing("banana", 5)
	b.SelfMendingCMProcessing("apple", 4)
	b.SelfMendingCMProcessing("cherry", 7)

	merged, err := Merge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatalf("Merge at row=%d: %v", CM_ROW_NO, err)
	}
	defer func() { _ = merged.FreeCountSketch() }()

	if merged.Row() != CM_ROW_NO {
		t.Fatalf("merged row = %d, want %d", merged.Row(), CM_ROW_NO)
	}
	if merged.NumSubSketches() != 2 {
		t.Fatalf("merged sub-sketch count = %d, want 2", merged.NumSubSketches())
	}

	// Count estimates are upper bounds; the merged sketch must be at least the
	// summed true counts across both inputs.
	if got := merged.EstimateString("apple"); got < 2 {
		t.Fatalf("merged count(apple) = %v, want >= 2 (inserted in both inputs)", got)
	}
	if got := merged.EstimateString("banana"); got < 1 {
		t.Fatalf("merged count(banana) = %v, want >= 1", got)
	}
	if got := merged.EstimateString("cherry"); got < 1 {
		t.Fatalf("merged count(cherry) = %v, want >= 1", got)
	}
}

// TestMergeReconcilesTimeBounds is a regression test for a bug where the merged
// sketch's min_time stayed at the zero value: the empty accumulator started at
// min_time == 0, which always won the min against any positive timestamp, so the
// merged range's start was pinned to the epoch. The merged bounds must span the
// union of the inputs' bounds.
func TestMergeReconcilesTimeBounds(t *testing.T) {
	seeds := testSeed

	a := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	// Positive, overlapping-but-distinct bounds per sub-sketch so a zero-valued
	// accumulator would visibly corrupt the min.
	for i := range a.cm {
		a.cm[i].min_time = 100
		a.cm[i].max_time = 200
		b.cm[i].min_time = 50
		b.cm[i].max_time = 300
	}

	merged, err := Merge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	defer func() { _ = merged.FreeCountSketch() }()

	for i := range merged.cm {
		if got := merged.cm[i].min_time; got != 50 {
			t.Fatalf("merged cm[%d] min_time = %d, want 50", i, got)
		}
		if got := merged.cm[i].max_time; got != 300 {
			t.Fatalf("merged cm[%d] max_time = %d, want 300", i, got)
		}
	}
}

func TestMergeFirstInitializedEWMAComposesChronologically(t *testing.T) {
	evaluate := func(values []float64, firstInitialized bool) float64 {
		if len(values) == 0 {
			return 0
		}
		value := 0.0
		start := 0
		if firstInitialized {
			value = values[0]
			start = 1
		}
		for _, sample := range values[start:] {
			value = EWMAUnseenAlpha*sample + (1-EWMAUnseenAlpha)*value
		}
		return value
	}

	a := []float64{0.2, 0.4}
	b := []float64{0.7, 0.1, 0.9}
	gotFirst, gotZero := mergeFirstInitializedEWMA(
		evaluate(a, true), evaluate(a, false), uint64(len(a)),
		evaluate(b, true), evaluate(b, false), uint64(len(b)),
	)
	all := append(append([]float64{}, a...), b...)
	if want := evaluate(all, true); math.Abs(gotFirst-want) > 1e-12 {
		t.Fatalf("merged first-initialized EWMA = %v, want chronological %v", gotFirst, want)
	}
	if want := evaluate(all, false); math.Abs(gotZero-want) > 1e-12 {
		t.Fatalf("merged zero-initialized EWMA = %v, want chronological %v", gotZero, want)
	}
}
