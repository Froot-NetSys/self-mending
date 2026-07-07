package self_mending

import "testing"

func TestMergeCountMinSketchesValidation(t *testing.T) {
	seeds := testSeeds(2)

	dst, err := NewCountMinSketch(2, 6, seeds, 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch dst: %v", err)
	}
	defer func() { _ = dst.FreeCountSketch() }()

	if err := mergeCountMinSketches(nil, dst); err == nil {
		t.Fatalf("mergeCountMinSketches nil destination error = nil, want error")
	}

	sourceWider, err := NewCountMinSketch(2, 8, seeds, 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch sourceWider: %v", err)
	}
	defer func() { _ = sourceWider.FreeCountSketch() }()

	if err := mergeCountMinSketches(&dst, sourceWider); err == nil {
		t.Fatalf("mergeCountMinSketches source wider error = nil, want error")
	}

	differentRow, err := NewCountMinSketch(1, 4, testSeeds(1), 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch differentRow: %v", err)
	}
	defer func() { _ = differentRow.FreeCountSketch() }()

	if err := mergeCountMinSketches(&dst, differentRow); err == nil {
		t.Fatalf("mergeCountMinSketches different row error = nil, want error")
	}

	differentSeed, err := NewCountMinSketch(2, 4, []uint32{111, 222}, 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch differentSeed: %v", err)
	}
	defer func() { _ = differentSeed.FreeCountSketch() }()

	if err := mergeCountMinSketches(&dst, differentSeed); err == nil {
		t.Fatalf("mergeCountMinSketches different seed error = nil, want error")
	}

	differentGlobalMin, err := NewCountMinSketch(2, 4, seeds, 4)
	if err != nil {
		t.Fatalf("NewCountMinSketch differentGlobalMin: %v", err)
	}
	defer func() { _ = differentGlobalMin.FreeCountSketch() }()

	if err := mergeCountMinSketches(&dst, differentGlobalMin); err == nil {
		t.Fatalf("mergeCountMinSketches different global_min_col error = nil, want error")
	}
}

func TestMergeCountMinSketchesVirtualExpansionLogic(t *testing.T) {
	seeds := testSeeds(2)

	a, err := NewCountMinSketch(2, 8, seeds, 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch a: %v", err)
	}
	defer func() { _ = a.FreeCountSketch() }()

	b, err := NewCountMinSketch(2, 6, seeds, 2)
	if err != nil {
		t.Fatalf("NewCountMinSketch b: %v", err)
	}
	defer func() { _ = b.FreeCountSketch() }()

	mergeTestSetRows(t, &a, [][]float64{
		{100, 200, 300, 400, 500, 600, 700, 800},
		{900, 1000, 1100, 1200, 1300, 1400, 1500, 1600},
	})

	mergeTestSetRows(t, &b, [][]float64{
		{1, 2, 3, 4, 5, 6},
		{10, 20, 30, 40, 50, 60},
	})

	if err := mergeCountMinSketches(&a, b); err != nil {
		t.Fatalf("mergeCountMinSketches: %v", err)
	}

	want := [][]float64{
		{101, 202, 303, 404, 505, 606, 703, 804},
		{910, 1020, 1130, 1240, 1350, 1460, 1530, 1640},
	}

	testHelpersAssertRows(t, &a, testHelpersCount, want)
	testHelpersAssertRows(t, &a, testHelpersSum, testHelpersScale2D(want, 10))
	testHelpersAssertRows(t, &a, testHelpersSum2, testHelpersScale2D(want, 100))
	testHelpersAssertNorms(t, &a, want)

	testHelpersAssertRows(t, &b, testHelpersCount, [][]float64{
		{1, 2, 3, 4, 5, 6},
		{10, 20, 30, 40, 50, 60},
	})
}

func TestMergeSelfMendingCountMinSketchesValidation(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

	a := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	if err := mergeSelfMendingCountMinSketches(nil, a); err == nil {
		t.Fatalf("mergeSelfMendingCountMinSketches nil destination error = nil, want error")
	}

	differentRow := testNewSelfMendingCMS(t, 1, 12, 2, seeds, 12345, 4)
	defer func() { _ = differentRow.FreeCountSketch() }()

	if err := mergeSelfMendingCountMinSketches(&a, differentRow); err == nil {
		t.Fatalf("mergeSelfMendingCountMinSketches different row error = nil, want error")
	}

	differentSplitSeed := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 99999, 4)
	defer func() { _ = differentSplitSeed.FreeCountSketch() }()

	if err := mergeSelfMendingCountMinSketches(&a, differentSplitSeed); err == nil {
		t.Fatalf("mergeSelfMendingCountMinSketches different split seed error = nil, want error")
	}

	differentSubSketchCount := testNewSelfMendingCMS(t, 2, 12, 1, seeds, 12345, 4)
	defer func() { _ = differentSubSketchCount.FreeCountSketch() }()

	if err := mergeSelfMendingCountMinSketches(&a, differentSubSketchCount); err == nil {
		t.Fatalf("mergeSelfMendingCountMinSketches different sub-sketch count error = nil, want error")
	}

	sourceWider := testNewSelfMendingCMS(t, 2, 16, 2, seeds, 12345, 4)
	defer func() { _ = sourceWider.FreeCountSketch() }()

	if err := mergeSelfMendingCountMinSketches(&a, sourceWider); err == nil {
		t.Fatalf("mergeSelfMendingCountMinSketches source wider error = nil, want error")
	}

	malformed := a
	malformed.unseenSum = malformed.unseenSum[:1]

	if err := mergeSelfMendingCountMinSketches(&a, malformed); err == nil {
		t.Fatalf("mergeSelfMendingCountMinSketches malformed unseen state error = nil, want error")
	}
}

func TestMergeSelfMendingCountMinSketchesVirtualExpansionLogic(t *testing.T) {
	seeds := testSeeds(CM_ROW_NO)

	a := testNewSelfMendingCMS(t, 2, 12, 2, seeds, 12345, 4)
	defer func() { _ = a.FreeCountSketch() }()

	b := testNewSelfMendingCMS(t, 2, 8, 2, seeds, 12345, 4)
	defer func() { _ = b.FreeCountSketch() }()

	mergeTestSetRows(t, &a.cm[0], [][]float64{
		{100, 200, 300, 400, 500, 600},
		{700, 800, 900, 1000, 1100, 1200},
	})
	mergeTestSetRows(t, &a.cm[1], [][]float64{
		{10, 20, 30, 40, 50, 60},
		{70, 80, 90, 100, 110, 120},
	})

	mergeTestSetRows(t, &b.cm[0], [][]float64{
		{1, 2, 3, 4},
		{5, 6, 7, 8},
	})
	mergeTestSetRows(t, &b.cm[1], [][]float64{
		{9, 8, 7, 6},
		{5, 4, 3, 2},
	})

	a.unseenSum = []float64{10, 20}
	a.unseenSamples = []uint64{2, 4}
	a.EWMAUnseenAvg = []float64{3, 5}

	b.unseenSum = []float64{1, 2}
	b.unseenSamples = []uint64{1, 6}
	b.EWMAUnseenAvg = []float64{9, 7}

	if err := mergeSelfMendingCountMinSketches(&a, b); err != nil {
		t.Fatalf("mergeSelfMendingCountMinSketches: %v", err)
	}

	wantCM0 := [][]float64{
		{101, 202, 303, 404, 501, 602},
		{705, 806, 907, 1008, 1105, 1206},
	}
	wantCM1 := [][]float64{
		{19, 28, 37, 46, 59, 68},
		{75, 84, 93, 102, 115, 124},
	}

	testHelpersAssertRows(t, &a.cm[0], testHelpersCount, wantCM0)
	testHelpersAssertRows(t, &a.cm[0], testHelpersSum, testHelpersScale2D(wantCM0, 10))
	testHelpersAssertRows(t, &a.cm[0], testHelpersSum2, testHelpersScale2D(wantCM0, 100))
	testHelpersAssertNorms(t, &a.cm[0], wantCM0)

	testHelpersAssertRows(t, &a.cm[1], testHelpersCount, wantCM1)
	testHelpersAssertRows(t, &a.cm[1], testHelpersSum, testHelpersScale2D(wantCM1, 10))
	testHelpersAssertRows(t, &a.cm[1], testHelpersSum2, testHelpersScale2D(wantCM1, 100))
	testHelpersAssertNorms(t, &a.cm[1], wantCM1)

	if a.unseenSum[0] != 11 || a.unseenSum[1] != 22 {
		t.Fatalf("unseenSum = %v, want [11 22]", a.unseenSum)
	}
	if a.unseenSamples[0] != 3 || a.unseenSamples[1] != 10 {
		t.Fatalf("unseenSamples = %v, want [3 10]", a.unseenSamples)
	}

	wantEWMA0 := (3*float64(2) + 9*float64(1)) / float64(3)
	wantEWMA1 := (5*float64(4) + 7*float64(6)) / float64(10)

	if a.EWMAUnseenAvg[0] != wantEWMA0 {
		t.Fatalf("EWMAUnseenAvg[0] = %v, want %v", a.EWMAUnseenAvg[0], wantEWMA0)
	}
	if a.EWMAUnseenAvg[1] != wantEWMA1 {
		t.Fatalf("EWMAUnseenAvg[1] = %v, want %v", a.EWMAUnseenAvg[1], wantEWMA1)
	}
}
