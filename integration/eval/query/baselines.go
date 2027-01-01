package query

import (
	"fmt"
	"time"

	sm "github.com/froot-netsys/self-mending"
)

// Baseline names, in the fixed order Baselines reports them. Stable strings,
// because they are a CSV column (see eval/cmd/figure2).
const (
	BaselineVirtual       = "virtual-expansion"
	BaselinePhysical      = "physical-expansion"
	BaselineIndependent   = "independent-queries"
	BaselineRangeEstimate = "range-estimate"
)

// Sample is one timed execution of one baseline over one Workload. Merge,
// Score, Free and Total are always populated; the finer merge fields are
// populated only when the caller selects QueryLatencyPhases.
//
// Total is Merge+Score+Free rather than just Merge+Score. Releasing the merged
// sketch is a real cost of the merge baselines -- self-mending's counters are
// pool-backed, so a caller of MergeRange must hand every page back -- and
// excluding it would flatter exactly the two baselines that incur it. The
// no-merge baselines allocate nothing and so report Merge = Free = 0, which is
// not an omission but their actual advantage.
type Sample struct {
	Merge                                time.Duration // build the merged sketch, if this baseline builds one
	Score                                time.Duration // produce an estimate for every queried key
	Free                                 time.Duration // release the merged sketch, if this baseline built one
	Total                                time.Duration
	Clone, PhysicalExpand, VirtualExpand time.Duration
	Accumulator, CounterMerge            time.Duration

	// Checksum is the sum of every queried key's estimate. It is not a
	// performance number: it is what makes a sweep verifiable, since the two
	// merge baselines and RangeEstimate must agree on it exactly (see
	// TestMergeBaselinesAgreeExactly) while independent queries may legitimately
	// come in lower.
	Checksum float64
}

// Baseline is one way to answer a multi-window range query.
type Baseline struct {
	Name string
	// Plan reports whether this is one of the evaluation plan's own named
	// baselines. RangeEstimate is the one entry for which it is false.
	Plan bool
	Run  func(w *Workload) (Sample, error)
}

// Baselines are the mechanisms Figure 2 compares, in report order.
//
// There is no "uniform CMS merge" entry, and that is not an omission: uniform
// merging is the WidthDiff == 0 condition of the sweep, exercised through
// BaselineVirtual and BaselinePhysical like any other point (see Point's doc).
// Adding a fifth entry here would imply a fifth merge implementation exists in
// self-mending, and none does.
var Baselines = []Baseline{
	{Name: BaselineVirtual, Plan: true, Run: runVirtual},
	{Name: BaselinePhysical, Plan: true, Run: runPhysical},
	{Name: BaselineIndependent, Plan: true, Run: runIndependent},
	{Name: BaselineRangeEstimate, Plan: false, Run: runRangeEstimate},
}

// BaselineByName returns the named baseline.
func BaselineByName(name string) (Baseline, bool) {
	for _, b := range Baselines {
		if b.Name == name {
			return b, true
		}
	}
	return Baseline{}, false
}

// runVirtual is the plan's proposed mechanism: sm.EfficientMerge merges every
// window into one fresh, widest-shaped accumulator without ever cloning or
// physically resizing an input -- each narrower window is read through
// virtualExpandedColumnSources, an index remap from a wide destination column
// back to the narrow source column that would have been copied into it.
//
// Worth knowing when reading these numbers: EfficientMerge is exported and
// tested but is not wired into self-mending's production query path.
// TumblingWindowManager.MergeRange still goes through sm.Merge (runPhysical).
// This baseline measures what switching would buy; it does not switch anything.
func runVirtual(w *Workload) (Sample, error) {
	return runVirtualMode(w, sm.QueryLatencyEndToEnd)
}

func runVirtualMode(w *Workload, mode sm.QueryLatencyMode) (Sample, error) {
	return timedMerge(w, mode, sm.EfficientMergeWithLatency)
}

// runPhysical is the plan's "physical expansion" baseline, and also what
// self-mending does today: sm.Merge Clones every window, calls Expand on each
// clone narrower than the widest (materialising the wider counter array for
// real), then adds equal-width sketches into the accumulator.
//
// Note that the clone is unconditional -- it happens even when every window is
// already the same width -- so this baseline is expected to lose to virtual
// expansion at WidthDiff == 0 too, not only where there is something to expand.
func runPhysical(w *Workload) (Sample, error) {
	return runPhysicalMode(w, sm.QueryLatencyEndToEnd)
}

func runPhysicalMode(w *Workload, mode sm.QueryLatencyMode) (Sample, error) {
	return timedMerge(w, mode, sm.MergeWithLatency)
}

// timedMerge runs one merge-then-score baseline, timing the three phases the
// public API exposes.
func timedMerge(w *Workload, mode sm.QueryLatencyMode, merge func([]sm.SelfMendingCountMinSketch, sm.QueryLatencyMode) (sm.SelfMendingCountMinSketch, sm.QueryLatency, error)) (Sample, error) {
	start := time.Now()
	merged, phases, err := merge(w.Sketches, mode)
	mergeDone := time.Now()
	if err != nil {
		return Sample{}, fmt.Errorf("merging %d windows: %w", len(w.Sketches), err)
	}

	var checksum float64
	for _, key := range w.Keys {
		checksum += merged.EstimateString(key)
	}
	scoreDone := time.Now()

	freeErr := merged.FreeCountSketch()
	freeDone := time.Now()
	if freeErr != nil {
		return Sample{}, fmt.Errorf("freeing merged sketch: %w", freeErr)
	}

	return Sample{
		Merge:    mergeDone.Sub(start),
		Score:    scoreDone.Sub(mergeDone),
		Free:     freeDone.Sub(scoreDone),
		Total:    freeDone.Sub(start),
		Checksum: checksum,
		Clone:    phases.Clone, PhysicalExpand: phases.PhysicalExpand,
		VirtualExpand: phases.VirtualExpand, Accumulator: phases.Accumulator,
		CounterMerge: phases.CounterMerge,
	}, nil
}

func runBaseline(b Baseline, w *Workload, mode sm.QueryLatencyMode) (Sample, error) {
	switch b.Name {
	case BaselineVirtual:
		return runVirtualMode(w, mode)
	case BaselinePhysical:
		return runPhysicalMode(w, mode)
	default:
		return b.Run(w)
	}
}

// runIndependent is the plan's "independent queries" baseline, taken
// literally: query each window separately and sum the estimates. Every window
// returns its OWN, already row-reduced estimate (sm.EstimateString), and those
// are summed per key. Nothing is merged, allocated, or freed.
//
// This is NOT sm.RangeEstimate, which is a strictly different (and tighter)
// computation -- see runRangeEstimate. The distinction matters: summing
// per-window minima gives sum_w min_r cell, where every merge, and
// RangeEstimate, give min_r sum_w cell. A sum of minima never exceeds the
// minimum of the sums, so this baseline's estimate is actually the tighter of
// the two while still never undershooting the truth. What it gives up is
// amortisation, not accuracy: its cost is O(keys * windows) with nothing
// reusable between keys, so it wins only while the key count stays small
// relative to the sketch width -- the tradeoff self-mending's own
// rangeEstimateBreakEven (window_merge.go) encodes as maxCol/4 keys.
func runIndependent(w *Workload) (Sample, error) {
	start := time.Now()
	var checksum float64
	for _, key := range w.Keys {
		var sum float64
		for i := range w.Sketches {
			sum += w.Sketches[i].EstimateString(key)
		}
		checksum += sum
	}
	elapsed := time.Since(start)

	return Sample{Score: elapsed, Total: elapsed, Checksum: checksum}, nil
}

// runRangeEstimate is sm.RangeEstimate: NOT one of the plan's four baselines,
// reported alongside them because it is the mechanism self-mending's own query
// path actually weighs a merge against (window_merge.go's topK picks between
// RangeEstimate and Merge at rangeEstimateBreakEven(maxCol) keys), and because
// leaving it out would make "independent queries" look like the best no-merge
// option available, which it is not.
//
// It sums each window's RAW per-row cells for a key and takes the min across
// rows once at the end -- min_r sum_w cell, exactly what a merged sketch
// returns -- while paying only O(windows * row) per key and allocating nothing.
// So it matches the merge baselines' Checksum exactly and beats independent
// queries on both accuracy and speed; the only thing it cannot do is leave
// behind a reusable sketch.
func runRangeEstimate(w *Workload) (Sample, error) {
	start := time.Now()
	var checksum float64
	for _, key := range w.Keys {
		checksum += sm.RangeEstimate(key, w.Sketches)
	}
	elapsed := time.Since(start)

	return Sample{Score: elapsed, Total: elapsed, Checksum: checksum}, nil
}
