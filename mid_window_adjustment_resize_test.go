package self_mending

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"testing"
)

func TestMAWIAdjustmentCheckpoint(t *testing.T) {
	sketch := SelfMendingCountMinSketch{
		cm:                make([]CountMinSketch, 2),
		relativeUnseenSum: []float64{0.002, 0.006},
		unseenSamples:     []uint64{4, 6},
		insertedElements:  []uint64{6, 4},
	}
	checkpoint := make(adjustmentCheckpoint, 2)
	if got := checkpoint.measure(&sketch).scaledAvgRelative; got != sketch.ScaledAvgRelative() {
		t.Fatalf("whole-window measurement %g, production %g", got, sketch.ScaledAvgRelative())
	}
	checkpoint.save(&sketch)
	sketch.relativeUnseenSum = []float64{0.003, 0.009}
	sketch.unseenSamples = []uint64{6, 9}
	sketch.insertedElements = []uint64{9, 6}
	result := checkpoint.measure(&sketch)
	if result.samples != 5 || math.Abs(result.scaledAvgRelative-0.0007) > 1e-12 {
		t.Fatalf("post-resize measurement = %+v", result)
	}
	checkpoint.save(&sketch)
	if next := checkpoint.measure(&sketch); next != (adjustmentMeasurement{}) || sketch.unseenSamples[0] != 6 {
		t.Fatalf("saving a checkpoint changed cumulative measurements: %+v", next)
	}
}

func TestMAWIAdjustmentMidpointStep(t *testing.T) {
	_, controller := mawiAdjustmentConfig()
	// From step 6, step 7 adds only 1/6 more counters. Step 8 meets the 20% floor.
	for _, tc := range []struct {
		name                        string
		step                        int
		firstRatio, recentRatio     float64
		firstSamples, recentSamples uint64
		want                        int
	}{
		{"rising error keeps the growth floor", 6, 1.01, 1.23, 8, 4, 8},
		{"growth follows a larger observed ratio", 6, 1.6, 2, 8, 4, 10},
		{"hold at growth threshold", 6, 1, 1.3, 8, 4, 6},
		{"flat or falling error defers growth", 6, 1.05, 1.02, 8, 4, 6},
		{"small increase defers growth", 6, 1.05, 1.21, 8, 4, 6},
		{"one step releases pages", 7, .64, .62, 8, 4, 6},
		{"deeper fold has headroom", 6, .39, .40, 8, 4, 3},
		{"paper would hold at marginal headroom", 7, .78, .79, 8, 4, 7},
		{"recent error vetoes deeper fold", 6, .45, .60, 8, 4, 6},
		{"no smaller page layout exists", 2, .10, .10, 8, 4, 2},
		{"hold at recent shrink threshold", 6, 0.7, 0.8, 8, 4, 6},
		{"hold at first-half shrink threshold", 6, 0.8, 0.2, 8, 4, 6},
		{"no recent probes vetoes shrink", 6, 0.2, 0, 8, 0, 6},
		{"no first-half probes", 6, 0, 0, 0, 0, 6},
		{"hold at minimum step", 0, 0.2, 0.1, 8, 4, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, cells := alignedLayout(controller.row, controller.globalMinCol, tc.step)
			first := WindowStats{Aligned: true, AlignedStep: tc.step, Cells: cells,
				Samples: tc.firstSamples, ScaledAvgRelativeUnseenError: tc.firstRatio * controller.target}
			recent := adjustmentMeasurement{samples: tc.recentSamples, scaledAvgRelative: tc.recentRatio * controller.target}
			if got := pageSavingMidpointStep(controller, first, recent); got != tc.want {
				t.Errorf("midpoint selected step %d, want %d", got, tc.want)
			}
		})
	}
	// This cap permits step 7, but a 20% increase from step 6 needs step 8.
	controller.maxCol = 384
	_, _, cells := alignedLayout(controller.row, controller.globalMinCol, 6)
	first := WindowStats{Aligned: true, AlignedStep: 6, Cells: cells, Samples: 8, ScaledAvgRelativeUnseenError: 2 * controller.target}
	recent := adjustmentMeasurement{samples: 4, scaledAvgRelative: 3 * controller.target}
	if got := pageSavingMidpointStep(controller, first, recent); got != 6 {
		t.Errorf("midpoint selected step %d when the growth floor exceeds the cap", got)
	}
}

func TestMAWIAdjustmentRolloverInterval(t *testing.T) {
	cfg, controller := mawiAdjustmentConfig()
	input := mawiAdjustmentInput{keys: []string{"a", "a", "a", "a", "a", "a", "a", "a"}}
	clock := newMAWIAdjustmentClock()
	for _, tc := range []struct {
		name           string
		midpoint       bool
		opening, final int
		samples        uint64
	}{
		{"paper", false, 7, 7, 8},
		{"hold", true, 2, 2, 8},
		{"shrink", true, 7, 6, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := replayMAWIAdjustment(t, cfg, controller, tc.opening, input, tc.midpoint, clock)
			if run.closingStats.AlignedStep != tc.final || run.closingStats.Samples != tc.samples {
				t.Fatalf("rollover at step %d with %d samples, want step %d with %d samples",
					run.closingStats.AlignedStep, run.closingStats.Samples, tc.final, tc.samples)
			}
		})
	}
}

func newMAWIAlignedResizeTestSketch(t *testing.T, step int) *SelfMendingCountMinSketch {
	t.Helper()
	sketch, err := NewAlignedSelfMeasuringCountMinSketchAtStep(5, step, 4, 42, 123, 128)
	if err != nil {
		t.Fatal(err)
	}
	sketch.SetTimeRange(10, 30)
	t.Cleanup(func() {
		if err := sketch.FreeCountSketch(); err != nil {
			t.Error(err)
		}
	})
	return &sketch
}

func TestMAWIAdjustmentAlignedShrink(t *testing.T) {
	// Cover a shrink within a page, across a level, and across several levels.
	for _, steps := range [][2]int{{2, 1}, {6, 4}, {13, 0}} {
		t.Run(fmt.Sprintf("%d_to_%d", steps[0], steps[1]), func(t *testing.T) {
			wide := newMAWIAlignedResizeTestSketch(t, steps[0])
			want := newMAWIAlignedResizeTestSketch(t, steps[1])
			original := make([][][]float64, len(wide.cm))
			for i, src := range wide.cm {
				dst := &want.cm[i]
				original[i] = slices.Clone(src.pages)
				for row := range src.row {
					oldBase, oldWidth := src.rowLayout(row)
					newBase, newWidth := dst.rowLayout(row)
					for col := range oldWidth {
						oldIndex := oldBase + col
						newIndex := newBase + col%newWidth
						value := float64((oldIndex*37 + i*17) % 257)
						src.pages[oldIndex>>pageShift][oldIndex&pageMask] = value
						cell := &dst.pages[newIndex>>pageShift][newIndex&pageMask]
						*cell = max(*cell, value)
					}
				}
			}
			resizeMAWIAligned(t, wide, steps[1])
			if wide.SubSketchCol() != want.SubSketchCol() {
				t.Fatalf("widest row = %d, want %d", wide.SubSketchCol(), want.SubSketchCol())
			}
			for i, sub := range wide.cm {
				ref := want.cm[i]
				if step, ok := sub.AlignedStep(); !ok || step != steps[1] ||
					sub.n != ref.n || sub.col != ref.col || len(sub.pages) != len(ref.pages) ||
					sub.MinTime() != ref.MinTime() || sub.MaxTime() != ref.MaxTime() {
					t.Fatalf("sub-sketch %d has incorrect aligned layout or time range", i)
				}
				for p, page := range sub.pages {
					cells := min(pageSizeFloats, sub.n-p*pageSizeFloats)
					if &page[0] != &original[i][p][0] || !slices.Equal(page[:cells], ref.pages[p][:cells]) {
						t.Fatalf("sub-sketch %d page %d was replaced or differs from a fresh fold", i, p)
					}
				}
			}
		})
	}
}

func TestMAWIAdjustmentAlignedResizeKeepsMeasurementsAndUpperBounds(t *testing.T) {
	sketch := newMAWIAlignedResizeTestSketch(t, 2)
	truth := make(map[string]float64)
	for batch, target := range []int{2, 8, 3, 5} {
		for i := range 2000 {
			key := fmt.Sprintf("flow-%d", (i*139+batch*7)%503)
			sketch.SelfMendingCMProcessing(key, 1)
			truth[key]++
			if got := sketch.EstimateString(key); got < truth[key] {
				t.Fatalf("batch %d underestimated %s after insert: %g < %g", batch, key, got, truth[key])
			}
		}
		current, _ := sketch.alignedStep()
		estimates := make(map[string]float64, len(truth))
		for key := range truth {
			estimates[key] = sketch.EstimateString(key)
		}
		before := make(adjustmentCheckpoint, len(sketch.cm))
		before.save(sketch)
		total := sketch.totalInsertedElements
		resizeMAWIAligned(t, sketch, target)
		after := make(adjustmentCheckpoint, len(sketch.cm))
		after.save(sketch)
		if !slices.Equal(before, after) || total != sketch.totalInsertedElements {
			t.Fatalf("resize %d to %d changed probe or insertion history", current, target)
		}
		for i, sub := range sketch.cm {
			if step, ok := sub.AlignedStep(); !ok || step != target || sub.Col() != sketch.SubSketchCol() {
				t.Fatalf("sub-sketch %d failed to reach aligned step %d", i, target)
			}
		}
		for key, prior := range estimates {
			got := sketch.EstimateString(key)
			if got < prior || (target >= current && got != prior) {
				t.Fatalf("resize %d to %d changed estimate for %s from %g to %g", current, target, key, prior, got)
			}
		}
	}
}

func TestMAWIAdjustmentInPlaceGrowthMatchesNative(t *testing.T) {
	got, want := newMAWIAlignedResizeTestSketch(t, 1), newMAWIAlignedResizeTestSketch(t, 1)
	for i := range got.cm {
		for cell := range got.cm[i].n {
			value := float64(1 + i*1000 + cell)
			got.cm[i].pages[cell>>pageShift][cell&pageMask] = value
			want.cm[i].pages[cell>>pageShift][cell&pageMask] = value
		}
	}
	// Exercise a growth within one set of pages, a new partial page, a
	// multilevel growth, shrink and regrowth, and a hold.
	for _, target := range []int{2, 4, 13, 5, 12, 12} {
		oldPages := make([][][]float64, len(got.cm))
		for i := range got.cm {
			oldPages[i] = slices.Clone(got.cm[i].pages)
		}
		for i := range 350 {
			key := strconv.Itoa((i*19 + target) % 137)
			got.SelfMendingCMProcessing(key, 1)
			want.SelfMendingCMProcessing(key, 1)
		}
		resizeMAWIAligned(t, got, target)
		if current, _ := want.alignedStep(); target > current {
			if err := want.expandAlignedToStep(target); err != nil {
				t.Fatal(err)
			}
		} else {
			resizeMAWIAligned(t, want, target)
		}
		for i, sub := range got.cm {
			ref := want.cm[i]
			if sub.n != ref.n || sub.col != ref.col || sub.alignedStep != target || len(sub.pages) != len(ref.pages) {
				t.Fatalf("step %d sub %d: layout differs", target, i)
			}
			for p, page := range sub.pages {
				if p < len(oldPages[i]) && &page[0] != &oldPages[i][p][0] {
					t.Fatalf("step %d sub %d: replaced existing page %d", target, i, p)
				}
				if !slices.Equal(page, ref.pages[p]) {
					t.Fatalf("step %d sub %d page %d: contents or unused tail differ", target, i, p)
				}
			}
		}
		for i := range 137 {
			key := strconv.Itoa(i)
			if got.EstimateString(key) != want.EstimateString(key) {
				t.Fatalf("step %d: key %q estimate differs from native", target, key)
			}
		}
	}
}
