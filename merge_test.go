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
