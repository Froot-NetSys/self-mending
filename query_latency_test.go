package self_mending

import (
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func latencyTestSketches(t *testing.T) []SelfMendingCountMinSketch {
	t.Helper()
	narrow := testNewSelfMendingCMS(t, 4, 64, 2, testSeed, 12345, 16)
	wide := testNewSelfMendingCMS(t, 4, 128, 2, testSeed, 12345, 16)
	for i := 0; i < 100; i++ {
		narrow.SelfMendingCMProcessing("key", 1)
		wide.SelfMendingCMProcessing("key", 1)
	}
	return []SelfMendingCountMinSketch{narrow, wide}
}

func TestMergeLatencyModes(t *testing.T) {
	sketches := latencyTestSketches(t)
	defer freeSelfMendingSketchList(sketches)

	merged, disabled, err := MergeWithLatency(sketches, QueryLatencyDisabled)
	if err != nil {
		t.Fatal(err)
	}
	_ = merged.FreeCountSketch()
	if disabled != (QueryLatency{}) {
		t.Fatalf("disabled timing = %+v, want zero", disabled)
	}

	merged, e2e, err := MergeWithLatency(sketches, QueryLatencyEndToEnd)
	if err != nil {
		t.Fatal(err)
	}
	_ = merged.FreeCountSketch()
	if e2e.Total <= 0 || e2e.Clone != 0 || e2e.CounterMerge != 0 {
		t.Fatalf("end-to-end timing = %+v, want only Total", e2e)
	}

	merged, phases, err := MergeWithLatency(sketches, QueryLatencyPhases)
	if err != nil {
		t.Fatal(err)
	}
	_ = merged.FreeCountSketch()
	if phases.Total <= 0 || phases.Clone <= 0 || phases.PhysicalExpand <= 0 || phases.CounterMerge <= 0 {
		t.Fatalf("physical phase timing incomplete: %+v", phases)
	}
}

func TestEfficientMergePhaseLatency(t *testing.T) {
	sketches := latencyTestSketches(t)
	defer freeSelfMendingSketchList(sketches)
	merged, phases, err := EfficientMergeWithLatency(sketches, QueryLatencyPhases)
	if err != nil {
		t.Fatal(err)
	}
	defer merged.FreeCountSketch()
	if phases.Total <= 0 || phases.VirtualExpand <= 0 || phases.CounterMerge <= 0 || phases.Clone != 0 {
		t.Fatalf("virtual phase timing incomplete: %+v", phases)
	}
}

func TestMergeRangeWithLatencyPreservesResult(t *testing.T) {
	ps := newIndex(t, mergeRangeConfig())
	lset := labels.FromStrings("__name__", "latency")
	for _, ts := range []int64{1, 11, 21} {
		if err := ps.SketchInsertOrCreate(lset, ts, 1); err != nil {
			t.Fatal(err)
		}
	}
	plain, ok := ps.MergeRange(lset, 0, 29)
	if !ok {
		t.Fatal("plain MergeRange not ok")
	}
	defer plain.Sketch.FreeCountSketch()
	profiled, timing, ok := ps.MergeRangeWithLatency(lset, 0, 29, QueryLatencyPhases)
	if !ok {
		t.Fatal("profiled MergeRange not ok")
	}
	defer profiled.Sketch.FreeCountSketch()
	if timing.Total <= 0 || timing.Clone <= 0 || timing.CounterMerge <= 0 {
		t.Fatalf("MergeRange phase timing incomplete: %+v", timing)
	}
	if profiled.Windows != plain.Windows || profiled.Stats.Samples != plain.Stats.Samples {
		t.Fatalf("profiled result differs: got %+v, want %+v", profiled.Stats, plain.Stats)
	}
}

func TestTopKWithLatencyMeasuresCompleteFinalComputation(t *testing.T) {
	cfg := mergeRangeConfig()
	cfg.HeavyHitters = 8
	ps := newIndex(t, cfg)
	lset := labels.FromStrings("__name__", "topk-latency")
	for window := int64(0); window < 3; window++ {
		for i := 0; i < 20; i++ {
			value := float64(i % 4)
			if err := ps.SketchInsertOrCreate(lset, window*10+int64(i%10), value); err != nil {
				t.Fatal(err)
			}
		}
	}

	plain, ok := ps.TopK(lset, 3, 0, 29)
	if !ok {
		t.Fatal("plain TopK not ok")
	}
	profiled, timing, ok := ps.TopKWithLatency(lset, 3, 0, 29, QueryLatencyPhases)
	if !ok {
		t.Fatal("profiled TopK not ok")
	}
	if timing.Total <= 0 || timing.FinalComputation <= 0 {
		t.Fatalf("TopK phase timing incomplete: %+v", timing)
	}
	if len(profiled) != len(plain) {
		t.Fatalf("profiled TopK length = %d, want %d", len(profiled), len(plain))
	}
	for i := range plain {
		if profiled[i] != plain[i] {
			t.Fatalf("profiled TopK[%d] = %+v, want %+v", i, profiled[i], plain[i])
		}
	}
}
