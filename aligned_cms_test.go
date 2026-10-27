package self_mending

import (
	"fmt"
	"testing"
)

func TestAlignedCountMinSketchExpandsOneRowAtATime(t *testing.T) {
	s, err := NewAlignedCountMinSketch(3, 4, 17, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()
	s.CMProcessing("existing", 7)
	for step, wantWidths := range [][]int{
		{8, 4, 4}, {8, 8, 4}, {8, 8, 8},
		{16, 8, 8}, {16, 16, 8}, {16, 16, 16},
	} {
		before := s.EstimateString("existing")
		if err := s.ExpandOneRow(); err != nil {
			t.Fatalf("step %d: %v", step+1, err)
		}
		if got := s.EstimateString("existing"); got != before {
			t.Fatalf("step %d changed estimate from %v to %v", step+1, before, got)
		}
		cells := 0
		for r, want := range wantWidths {
			_, width := s.rowLayout(r)
			if width != want {
				t.Fatalf("step %d row %d width = %d, want %d", step+1, r, width, want)
			}
			cells += want
		}
		if got := s.CellCount(); got != cells {
			t.Fatalf("step %d cells = %d, want %d", step+1, got, cells)
		}
		s.CMProcessing("existing", 1)
		if got, want := s.EstimateString("existing"), float64(8+step); got != want {
			t.Fatalf("step %d estimate after insert = %v, want %v", step+1, got, want)
		}
	}
}

func TestAlignedExpansionPreservesExistingEstimates(t *testing.T) {
	s, err := NewAlignedCountMinSketch(4, 3, 17, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()
	keys := make([]string, 40)
	for i := range keys {
		keys[i] = fmt.Sprintf("key-%d", i)
		s.CMProcessing(keys[i], float64(i%3+1))
	}
	for step := 0; step < 10; step++ {
		before := make([]float64, len(keys))
		for i, key := range keys {
			before[i] = s.EstimateString(key)
		}
		if err := s.ExpandOneRow(); err != nil {
			t.Fatal(err)
		}
		for i, key := range keys {
			if got := s.EstimateString(key); got != before[i] {
				t.Fatalf("step %d key %q: estimate changed from %v to %v", step+1, key, before[i], got)
			}
		}
	}
}

func TestAlignedExpansionStopsAtMaximumRowWidth(t *testing.T) {
	s, err := NewAlignedCountMinSketch(2, CM_COL_NO, 17, CM_COL_NO)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.FreeCountSketch() }()
	if err := s.ExpandOneRow(); err == nil {
		t.Fatal("expected expansion past maximum row width to fail")
	}
	if got, want := s.CellCount(), 2*CM_COL_NO; got != want {
		t.Fatalf("cells after rejected expansion = %d, want %d", got, want)
	}
}

func TestAlignedAndExistingHashingMatchAtFullLevels(t *testing.T) {
	aligned, err := NewAlignedCountMinSketch(3, 16, 17, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = aligned.FreeCountSketch() }()
	existing, err := NewCountMinSketch(3, 16, 17, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = existing.FreeCountSketch() }()
	for i := 0; i < 100; i++ {
		key := fmt.Sprintf("key-%d", i)
		var alignedPos, existingPos [3]int
		aligned.position(key, alignedPos[:])
		existing.position(key, existingPos[:])
		if alignedPos != existingPos {
			t.Fatalf("key %q: aligned positions %v differ from existing %v", key, alignedPos, existingPos)
		}
	}
}

func TestAlignedSelfMendingMergeAndRangeEstimate(t *testing.T) {
	a, err := NewAlignedSelfMeasuringCountMinSketch(3, 8, 17, 29, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.FreeCountSketch() }()
	b, err := NewAlignedSelfMeasuringCountMinSketch(3, 8, 17, 29, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.FreeCountSketch() }()
	for i := 0; i < 4; i++ {
		a.SelfMendingCMProcessing("key", 1)
	}
	for i := 0; i < 3; i++ {
		if err := b.ExpandOneRow(); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 6; i++ {
		b.SelfMendingCMProcessing("key", 1)
	}
	if got, want := a.CellCount(), 24; got != want {
		t.Fatalf("base cells = %d, want %d", got, want)
	}
	if got, want := b.CellCount(), 48; got != want {
		t.Fatalf("expanded cells = %d, want %d", got, want)
	}
	windows := []SelfMendingCountMinSketch{a, b}
	want := RangeEstimate("key", windows)
	physical, err := Merge(windows)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = physical.FreeCountSketch() }()
	virtual, err := EfficientMerge(windows)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = virtual.FreeCountSketch() }()
	if got := physical.EstimateString("key"); got != want {
		t.Fatalf("physical merge estimate = %v, range estimate = %v", got, want)
	}
	if got := virtual.EstimateString("key"); got != want {
		t.Fatalf("efficient merge estimate = %v, range estimate = %v", got, want)
	}
	if got := a.CellCount(); got != 24 {
		t.Fatalf("merge mutated source: cells = %d", got)
	}
}

func TestAlignedSelfMendingDividesColAcrossSubSketches(t *testing.T) {
	const rows, col, subSketches, globalMin = 3, 24, 3, 12
	aligned, err := NewAlignedSelfMeasuringCountMinSketchWithSubSketches(
		rows, col, subSketches, 17, 29, globalMin,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = aligned.FreeCountSketch() }()
	regular, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		rows, col, subSketches, 17, 29, globalMin,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = regular.FreeCountSketch() }()
	for i := 0; i < subSketches; i++ {
		if got, want := aligned.cm[i].Col(), col/subSketches; got != want {
			t.Fatalf("aligned sub-sketch %d row width = %d, want %d", i, got, want)
		}
		if got := regular.cm[i].Col(); got != aligned.cm[i].Col() {
			t.Fatalf("sub-sketch %d width differs from regular: aligned %d, regular %d", i, aligned.cm[i].Col(), got)
		}
		if got, want := aligned.cm[i].CellCount(), rows*col/subSketches; got != want {
			t.Fatalf("aligned sub-sketch %d cells = %d, want %d", i, got, want)
		}
	}
	if got, want := aligned.CellCount(), rows*col; got != want {
		t.Fatalf("aligned total cells = %d, want %d", got, want)
	}
}

type alignedTestAdaptPolicy struct{ col int }

func (p alignedTestAdaptPolicy) NextCol(WindowStats) int { return p.col }

type alignedHoldPolicy struct{}

func (alignedHoldPolicy) NextCol(prev WindowStats) int { return prev.Col }

func TestAlignedWindowHoldKeepsExactLayout(t *testing.T) {
	manager, err := NewTumblingWindowManager(TumblingConfig{
		WindowSize: 1, Row: 3, InitCol: 16, MaxCol: 64,
		GlobalMinCMSCol: 8, AlignedHashing: true, Adapt: alignedHoldPolicy{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manager.Free() }()
	for ts := int64(0); ts < 4; ts++ {
		if err := manager.Insert("series", ts, 1); err != nil {
			t.Fatal(err)
		}
		window, _ := manager.CurrentWindow("series")
		step, aligned := window.cms.alignedStep()
		if !aligned || step != 3 {
			t.Fatalf("window %d aligned step = %d, aligned = %v; want step 3", ts, step, aligned)
		}
	}
}

func TestAlignedConstructorsRejectUnsupportedWidths(t *testing.T) {
	for _, col := range []int{2, 5, 12, CM_COL_NO + 1} {
		if _, err := NewAlignedCountMinSketch(3, col, 17, 4); err == nil {
			t.Fatalf("NewAlignedCountMinSketch col %d should fail", col)
		}
	}
	if _, err := NewAlignedCountMinSketch(CM_ROW_NO+1, 4, 17, 4); err == nil {
		t.Fatal("excess row count should fail")
	}
	if _, err := NewAlignedSelfMeasuringCountMinSketch(3, 10, 17, 29, 8); err == nil {
		t.Fatal("self-mending col 10 should fail for global minimum 8")
	}
	if _, err := NewAlignedSelfMeasuringCountMinSketchWithSubSketches(3, 18, 3, 17, 29, 12); err == nil {
		t.Fatal("self-mending col 18 should fail for global minimum 12")
	}
}

func TestAlignedWindowRejectsUnsupportedWidths(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize: 1, Row: 3, InitCol: 10, MaxCol: 64,
		GlobalMinCMSCol: 8, AlignedHashing: true,
	}
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Fatal("unaligned InitCol should fail at construction")
	}
	cfg.InitCol = 8
	cfg.GlobalMinCMSCol = 9
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Fatal("odd global minimum should fail instead of rounding")
	}
	cfg.GlobalMinCMSCol = 8
	cfg.MaxCol = 63
	if _, err := NewTumblingWindowManager(cfg); err == nil {
		t.Fatal("odd maximum should fail instead of rounding")
	}
	cfg.MaxCol = 64
	cfg.Adapt = alignedTestAdaptPolicy{col: 10}
	manager, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manager.Free() }()
	if err := manager.Insert("series", 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := manager.Insert("series", 1, 1); err == nil {
		t.Fatal("unaligned policy result should fail")
	}
	window, ok := manager.CurrentWindow("series")
	if !ok || window.Index() != 0 || window.stats().Cells != 24 {
		t.Fatal("invalid policy result changed the current window")
	}
}

func TestAlignedTumblingWindowKeepsLegacyOptional(t *testing.T) {
	for _, tc := range []struct {
		aligned   bool
		nextCol   int
		wantCells int
	}{
		{false, 10, 30},
		{true, 16, 48},
	} {
		manager, err := NewTumblingWindowManager(TumblingConfig{
			WindowSize: 1, Row: 3, InitCol: 8, MaxCol: 64,
			GlobalMinCMSCol: 8, AlignedHashing: tc.aligned,
			Adapt: alignedTestAdaptPolicy{col: tc.nextCol},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := manager.Insert("series", 0, 1); err != nil {
			t.Fatal(err)
		}
		if err := manager.Insert("series", 1, 1); err != nil {
			t.Fatal(err)
		}
		window, ok := manager.CurrentWindow("series")
		if !ok {
			t.Fatal("missing current window")
		}
		if window.stats().Cells != tc.wantCells {
			t.Fatalf("aligned = %v: window cells = %d, want %d", tc.aligned, window.stats().Cells, tc.wantCells)
		}
		_ = manager.Free()
	}
}

func TestAlignedSelfMendingAtStepBuildsMixedRows(t *testing.T) {
	sketch, err := NewAlignedSelfMeasuringCountMinSketchAtStep(3, 1, 4, 17, 29, 12)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sketch.FreeCountSketch() }()
	if got, want := sketch.CellCount(), 48; got != want {
		t.Fatalf("cells = %d, want %d", got, want)
	}
	if got, aligned := sketch.alignedStep(); !aligned || got != 1 {
		t.Fatalf("aligned step = %d, aligned = %v; want step 1", got, aligned)
	}
	for i := range sketch.cm {
		for row, want := range []int{6, 3, 3} {
			_, width := sketch.cm[i].rowLayout(row)
			if width != want {
				t.Fatalf("sub-sketch %d row %d width = %d, want %d", i, row, width, want)
			}
		}
	}
	sketch.SelfMendingCMProcessing("key", 1)
	if got := sketch.EstimateString("key"); got != 1 {
		t.Fatalf("estimate after insert = %v, want 1", got)
	}
	if _, err := NewAlignedSelfMeasuringCountMinSketchAtStep(3, -1, 4, 17, 29, 12); err == nil {
		t.Fatal("negative step should fail rather than choose a uniform layout")
	}
	if _, err := NewAlignedSelfMeasuringCountMinSketchAtStep(3, alignedMaxStep(3, 3)+1, 4, 17, 29, 12); err == nil {
		t.Fatal("step beyond the maximum row width should fail")
	}
}

func TestAlignedRelativeWindowRejectsInvalidConfiguration(t *testing.T) {
	base := TumblingConfig{
		WindowSize: 1, Row: 3, NumSubSketches: 4,
		InitCol: 24, MaxCol: 32, GlobalMinCMSCol: 12,
		AlignedHashing: true, AlignedRelativeControl: true, TargetError: 0.1,
	}
	for _, tc := range []struct {
		name string
		edit func(*TumblingConfig)
	}{
		{"missing aligned hashing", func(cfg *TumblingConfig) { cfg.AlignedHashing = false }},
		{"conflicting width policy", func(cfg *TumblingConfig) { cfg.Adapt = NewProportionalErrController(0.1, 0, 0) }},
		{"missing target", func(cfg *TumblingConfig) { cfg.TargetError = 0 }},
		{"unaligned starting width", func(cfg *TumblingConfig) { cfg.InitCol = 20 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base
			tc.edit(&cfg)
			if _, err := NewTumblingWindowManager(cfg); err == nil {
				t.Fatal("invalid aligned relative configuration was accepted")
			}
		})
	}
}

func TestAlignedRelativeErrControllerSelectsRowSteps(t *testing.T) {
	controller := alignedRelativeErrController{
		target: 0.1, row: 3, globalMinCol: 12, maxCol: 48, numSubSketches: 4,
	}
	base := WindowStats{Row: 3, Cells: 72, Aligned: true, AlignedStep: 3, Samples: 100}
	for _, tc := range []struct {
		name  string
		error float64
		want  int
	}{
		{name: "one row growth", error: 0.11, want: 4},
		{name: "proportional growth", error: 0.2, want: 6},
		{name: "hold near target", error: 0.085, want: 3},
		{name: "shrink one row", error: 0.06, want: 2},
		{name: "hold when next row lacks headroom", error: 0.07, want: 3},
		{name: "shrink multiple rows when well below target", error: 0.04, want: 1},
		{name: "shrink far below target", error: 0.01, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stats := base
			stats.ScaledAvgRelativeUnseenError = tc.error
			if got := controller.NextStep(stats); got != tc.want {
				t.Fatalf("next step = %d, want %d", got, tc.want)
			}
		})
	}
	wideController := controller
	wideController.maxCol = 192
	base.ScaledAvgRelativeUnseenError = 0.9
	if got := wideController.NextStep(base); got != 12 {
		t.Fatalf("large error next step = %d, want 12 at the maximum", got)
	}
	base.AlignedStep = 6
	base.Cells = 144
	base.ScaledAvgRelativeUnseenError = 0.01
	if got := controller.NextStep(base); got != 3 {
		t.Fatalf("half-size shrink next step = %d, want 3", got)
	}
	base.AlignedStep = 0
	base.Cells = 36
	base.ScaledAvgRelativeUnseenError = 0.01
	if got := controller.NextStep(base); got != 0 {
		t.Fatalf("minimum layout next step = %d, want 0", got)
	}
	base.AlignedStep = 3
	base.Cells = 72
	base.Samples = 0
	base.ScaledAvgRelativeUnseenError = 1
	if got := controller.NextStep(base); got != 3 {
		t.Fatalf("empty window next step = %d, want 3", got)
	}
	controller.maxCol = 32
	base.Samples = 100
	if got := controller.NextStep(base); got != 4 {
		t.Fatalf("capped next step = %d, want 4", got)
	}
}

func TestAlignedRelativeWindowBuildsFreshMixedLayouts(t *testing.T) {
	cfg := TumblingConfig{
		WindowSize: 1, Row: 3, NumSubSketches: 4,
		InitCol: 24, MaxCol: 32, GlobalMinCMSCol: 12,
		AlignedHashing: true, AlignedRelativeControl: true,
		TargetError: 1e-8, Retain: 2,
	}
	manager, err := NewTumblingWindowManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manager.Free() }()
	for i := 0; i < 1000; i++ {
		if err := manager.Insert("series", 0, float64(i)); err != nil {
			t.Fatal(err)
		}
	}
	stats, ok := manager.WindowStatsAt("series", 0)
	if !ok || stats.AlignedStep != 3 || stats.Cells != 72 || stats.ScaledAvgRelativeUnseenError <= cfg.TargetError {
		t.Fatalf("first window stats = %+v, found = %v", stats, ok)
	}
	firstWindow, _ := manager.CurrentWindow("series")
	if got, want := stats.ScaledAvgRelativeUnseenError, firstWindow.cms.ScaledAvgRelative(); got != want {
		t.Fatalf("controller signal = %v, ScaledAvgRelative = %v", got, want)
	}
	if got := stats.WeightedAvgUnseenError / float64(stats.Samples); got == stats.ScaledAvgRelativeUnseenError {
		t.Fatal("scaled relative error unexpectedly equals final-count-normalized absolute error")
	}
	if err := manager.Insert("series", 1, 0); err != nil {
		t.Fatal(err)
	}
	stats, ok = manager.WindowStatsAt("series", 1)
	if !ok || stats.AlignedStep != 4 || stats.Cells != 96 {
		t.Fatalf("grown window stats = %+v, found = %v; want mixed step 4 and 96 cells", stats, ok)
	}
	for i := 0; i < 100; i++ {
		if err := manager.Insert("series", 1, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := manager.Insert("series", 2, 1); err != nil {
		t.Fatal(err)
	}
	stats, ok = manager.WindowStatsAt("series", 2)
	if !ok || stats.AlignedStep != 1 || stats.Cells != 48 || stats.Samples != 1 {
		t.Fatalf("shrunk window stats = %+v, found = %v; want fresh mixed step 1", stats, ok)
	}
	old, ok := manager.WindowStatsAt("series", 0)
	if !ok || old.AlignedStep != 3 || old.Cells != 72 {
		t.Fatalf("first window changed after later adaptation: %+v, found = %v", old, ok)
	}
}

func TestTumblingWindowAllowsFourRegularSubSketches(t *testing.T) {
	manager, err := NewTumblingWindowManager(TumblingConfig{
		WindowSize: 1, Row: 3, NumSubSketches: 4,
		InitCol: 24, MaxCol: 32, GlobalMinCMSCol: 12,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manager.Free() }()
	if err := manager.Insert("series", 0, 1); err != nil {
		t.Fatal(err)
	}
	window, _ := manager.CurrentWindow("series")
	if got := window.cms.NumSubSketches(); got != 4 {
		t.Fatalf("sub-sketches = %d, want 4", got)
	}
	if got := window.stats().Cells; got != 72 {
		t.Fatalf("cells = %d, want 72", got)
	}
}
