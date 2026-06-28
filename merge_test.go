package self_mending

import (
	"errors"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func TestMergeStub(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)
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

	// One sketch merges trivially: returned as-is, no ErrMergeNotImplemented.
	one := mk(CM_ROW_NO)
	got, err := Merge([]SelfMendingCountMinSketch{one})
	if err != nil {
		t.Fatalf("Merge(single) error = %v, want nil", err)
	}
	if got.Row() != one.Row() || got.NumSubSketches() != one.NumSubSketches() {
		t.Fatalf("Merge(single) shape = (row %d, subs %d), want (row %d, subs %d)",
			got.Row(), got.NumSubSketches(), one.Row(), one.NumSubSketches())
	}

	// Two compatible sketches: still a stub.
	if _, err := Merge([]SelfMendingCountMinSketch{mk(CM_ROW_NO), mk(CM_ROW_NO)}); !errors.Is(err, ErrMergeNotImplemented) {
		t.Fatalf("Merge(two compatible) error = %v, want ErrMergeNotImplemented", err)
	}

	// Incompatible row counts: rejected before the stub.
	if _, err := Merge([]SelfMendingCountMinSketch{mk(CM_ROW_NO), mk(CM_ROW_NO - 1)}); err == nil || errors.Is(err, ErrMergeNotImplemented) {
		t.Fatalf("Merge(incompatible) error = %v, want a shape-mismatch error", err)
	}
}

func mergeRangeConfig() TumblingConfig {
	return TumblingConfig{
		WindowSize:      10,
		Origin:          0,
		Row:             4,
		Seed1:           testSeeds(4),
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

	// Whole span [0,29] -> all three windows merge; multi-window so the sketch
	// combine is still stubbed (HasSketch false) but the stats are exact.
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
	if mr.HasSketch {
		t.Errorf("HasSketch = true, want false while multi-window merge is stubbed")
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

	// Unknown series declines.
	if _, ok := ps.MergeRange(labels.FromStrings("__name__", "missing"), 0, 29); ok {
		t.Errorf("MergeRange(unknown) ok = true, want false")
	}
}

func TestMergeCountMinSketchesSameSizeValidation(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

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

	diffSeed := mergeTestNewCMS(t, 2, 4, []uint32{111, 222}, 2)
	defer func() { _ = diffSeed.FreeCountSketch() }()
	if err := mergeCountMinSketchesSameSize(&a, diffSeed); err == nil {
		t.Fatalf("merge with different seed error = nil, want error")
	}
}

func TestMergeCountMinSketchesSameSizeAddsRegionsAndRecomputesNorms(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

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

	testHelpersAssertRows(t, &a, testHelpersCount, want)
	testHelpersAssertRows(t, &a, testHelpersSum, testHelpersScale2D(want, 10))
	testHelpersAssertRows(t, &a, testHelpersSum2, testHelpersScale2D(want, 100))
	testHelpersAssertNorms(t, &a, want)
}

func mergeTestNewCMS(t *testing.T, row, col int, seeds []uint32, globalMinCol int) CountMinSketch {
	t.Helper()

	s, err := NewCountMinSketch(row, col, seeds, globalMinCol)
	if err != nil {
		t.Fatalf("NewCountMinSketch: %v", err)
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
			testHelpersSetRegionCell(s, testHelpersCount, r, c, v)
			testHelpersSetRegionCell(s, testHelpersSum, r, c, v*10)
			testHelpersSetRegionCell(s, testHelpersSum2, r, c, v*100)
		}
	}
}

func TestMergeSelfMendingCountMinSketchesSameSizeValidation(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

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
	seeds := testSeeds(CM_ROW_NO)

	a := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	testSetCMSRows(t, &a.cm[0], [][]float64{
		{1, 2, 3, 4},
		{5, 6, 7, 8},
	})
	testSetCMSRows(t, &b.cm[0], [][]float64{
		{10, 20, 30, 40},
		{50, 60, 70, 80},
	})

	testSetCMSRows(t, &a.cm[1], [][]float64{
		{9, 8, 7, 6},
		{5, 4, 3, 2},
	})
	testSetCMSRows(t, &b.cm[1], [][]float64{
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

	testHelpersAssertRows(t, &a.cm[0], testHelpersCount, wantCM0)
	testHelpersAssertRows(t, &a.cm[0], testHelpersSum, testHelpersScale2D(wantCM0, 10))
	testHelpersAssertRows(t, &a.cm[0], testHelpersSum2, testHelpersScale2D(wantCM0, 100))
	testHelpersAssertNorms(t, &a.cm[0], wantCM0)

	testHelpersAssertRows(t, &a.cm[1], testHelpersCount, wantCM1)
	testHelpersAssertRows(t, &a.cm[1], testHelpersSum, testHelpersScale2D(wantCM1, 10))
	testHelpersAssertRows(t, &a.cm[1], testHelpersSum2, testHelpersScale2D(wantCM1, 100))
	testHelpersAssertNorms(t, &a.cm[1], wantCM1)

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

func testNewSelfMendingCMS(
	t *testing.T,
	row int,
	col int,
	numSubSketches int,
	seeds []uint32,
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

func testSetCMSRows(t *testing.T, s *CountMinSketch, rows [][]float64) {
	t.Helper()

	for r, vals := range rows {
		if len(vals) != s.col {
			t.Fatalf("row %d length = %d, want %d", r, len(vals), s.col)
		}
		for c, v := range vals {
			testHelpersSetRegionCell(s, testHelpersCount, r, c, v)
			testHelpersSetRegionCell(s, testHelpersSum, r, c, v*10)
			testHelpersSetRegionCell(s, testHelpersSum2, r, c, v*100)
		}
	}

	testHelpersRefreshNorms(t, s)
}
