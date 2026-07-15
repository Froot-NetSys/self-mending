package self_mending

import (
	"math"
	"testing"
)

func TestEfficientMergeValidation(t *testing.T) {
	seeds := testSeed

	if _, err := EfficientMerge(nil); err == nil {
		t.Fatalf("EfficientMerge(nil) error = nil, want error")
	}

	valid := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = valid.FreeCountSketch() }()

	diffRow := testNewSelfMendingCMS(t, 3, 8, 2, seeds, 12345, 4)
	defer func() { _ = diffRow.FreeCountSketch() }()
	if _, err := EfficientMerge([]SelfMendingCountMinSketch{valid, diffRow}); err == nil {
		t.Fatalf("EfficientMerge with different row count error = nil, want error")
	}

	diffSplitSeed := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 99999, 4)
	defer func() { _ = diffSplitSeed.FreeCountSketch() }()
	if _, err := EfficientMerge([]SelfMendingCountMinSketch{valid, diffSplitSeed}); err == nil {
		t.Fatalf("EfficientMerge with different split seed error = nil, want error")
	}

	diffSubSketchCount := testNewSelfMendingCMS(t, 2, 12, 3, seeds, 12345, 6)
	defer func() { _ = diffSubSketchCount.FreeCountSketch() }()
	if _, err := EfficientMerge([]SelfMendingCountMinSketch{valid, diffSubSketchCount}); err == nil {
		t.Fatalf("EfficientMerge with different sub-sketch count error = nil, want error")
	}

	malformed := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = malformed.FreeCountSketch() }()
	malformed.unseenSum = malformed.unseenSum[:1]
	if _, err := EfficientMerge([]SelfMendingCountMinSketch{valid, malformed}); err == nil {
		t.Fatalf("EfficientMerge with malformed unseen state error = nil, want error")
	}
}

func TestEfficientMergeVirtuallyExpandsAndCombinesSelfMendingSketches(t *testing.T) {
	seeds := testSeed

	wide := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 12345, 4)
	defer func() { _ = wide.FreeCountSketch() }()

	mid := testNewSelfMendingCMS(t, 2, 10, 2, seeds, 12345, 4)
	defer func() { _ = mid.FreeCountSketch() }()

	narrow := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = narrow.FreeCountSketch() }()

	wideCM0 := [][]float64{
		{100, 200, 300, 400, 500, 600},
		{700, 800, 900, 1000, 1100, 1200},
	}
	wideCM1 := [][]float64{
		{10, 20, 30, 40, 50, 60},
		{70, 80, 90, 100, 110, 120},
	}
	midCM0 := [][]float64{
		{20, 30, 40, 50, 60},
		{70, 80, 90, 100, 110},
	}
	midCM1 := [][]float64{
		{12, 14, 16, 18, 20},
		{22, 24, 26, 28, 30},
	}
	narrowCM0 := [][]float64{
		{1, 2, 3, 4},
		{5, 6, 7, 8},
	}
	narrowCM1 := [][]float64{
		{9, 8, 7, 6},
		{5, 4, 3, 2},
	}

	mergeTestSetRows(t, &wide.cm[0], wideCM0)
	mergeTestSetRows(t, &wide.cm[1], wideCM1)
	mergeTestSetRows(t, &mid.cm[0], midCM0)
	mergeTestSetRows(t, &mid.cm[1], midCM1)
	mergeTestSetRows(t, &narrow.cm[0], narrowCM0)
	mergeTestSetRows(t, &narrow.cm[1], narrowCM1)

	wide.unseenSum = []float64{12, 30}
	wide.unseenSamples = []uint64{3, 5}
	wide.EWMAUnseenAvg = []float64{2, 4}

	mid.unseenSum = []float64{6, 20}
	mid.unseenSamples = []uint64{2, 10}
	mid.EWMAUnseenAvg = []float64{5, 6}

	narrow.unseenSum = []float64{8, 10}
	narrow.unseenSamples = []uint64{1, 15}
	narrow.EWMAUnseenAvg = []float64{10, 8}

	merged, err := EfficientMerge([]SelfMendingCountMinSketch{narrow, wide, mid})
	if err != nil {
		t.Fatalf("EfficientMerge: %v", err)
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
	if want := 26.0 / 6.0; math.Abs(merged.EWMAUnseenAvg[0]-want) > 1e-9 {
		t.Fatalf("EWMAUnseenAvg[0] = %v, want %v", merged.EWMAUnseenAvg[0], want)
	}
	if want := 200.0 / 30.0; math.Abs(merged.EWMAUnseenAvg[1]-want) > 1e-9 {
		t.Fatalf("EWMAUnseenAvg[1] = %v, want %v", merged.EWMAUnseenAvg[1], want)
	}

	if wide.SubSketchCol() != 6 || mid.SubSketchCol() != 5 || narrow.SubSketchCol() != 4 {
		t.Fatalf(
			"input subCols changed: wide=%d mid=%d narrow=%d, want 6,5,4",
			wide.SubSketchCol(),
			mid.SubSketchCol(),
			narrow.SubSketchCol(),
		)
	}

	testHelpersAssertRows(t, &mid.cm[0], midCM0)
	testHelpersAssertRows(t, &mid.cm[1], midCM1)
	testHelpersAssertRows(t, &narrow.cm[0], narrowCM0)
	testHelpersAssertRows(t, &narrow.cm[1], narrowCM1)
}

// TestEfficientMergeAcrossMultiplePages guards against a regression where
// mergeCountMinSketches indexed three n-sized regions per sketch (a stale
// layout from before CountMinSketch moved to a single accumulator). That
// bug stayed hidden in small fixtures because 3*n still fit inside one
// page; sketches wide enough to span multiple pages either panicked with
// an out-of-range page index or, at other sizes, silently summed the
// wrong cells. row*col here is chosen to require more than one page.
func TestEfficientMergeAcrossMultiplePages(t *testing.T) {
	seeds := testSeed

	const row, numSubSketches, totalCol = 2, 2, 200
	const subCol = totalCol / numSubSketches // 100 -> row*subCol = 200 > pageSizeFloats

	a := testNewSelfMendingCMS(t, row, totalCol, numSubSketches, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, row, totalCol, numSubSketches, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	aRows := make([][]float64, row)
	bRows := make([][]float64, row)
	want := make([][]float64, row)
	for r := 0; r < row; r++ {
		aRows[r] = make([]float64, subCol)
		bRows[r] = make([]float64, subCol)
		want[r] = make([]float64, subCol)
		for c := 0; c < subCol; c++ {
			aRows[r][c] = float64(r*1000 + c)
			bRows[r][c] = float64(r*1000+c) * 2
			want[r][c] = aRows[r][c] + bRows[r][c]
		}
	}

	for i := range a.cm {
		mergeTestSetRows(t, &a.cm[i], aRows)
		mergeTestSetRows(t, &b.cm[i], bRows)
	}

	merged, err := EfficientMerge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatalf("EfficientMerge: %v", err)
	}
	defer func() { _ = merged.FreeCountSketch() }()

	for i := range merged.cm {
		testHelpersAssertRows(t, &merged.cm[i], want)
	}
}

func TestEfficientMergeReconcilesTimeBounds(t *testing.T) {
	seeds := testSeed

	a := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	for i := range a.cm {
		a.cm[i].min_time = 100
		a.cm[i].max_time = 200
		b.cm[i].min_time = 50
		b.cm[i].max_time = 300
	}

	merged, err := EfficientMerge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatalf("EfficientMerge: %v", err)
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
