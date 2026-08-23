package self_mending

import (
	"fmt"
	"math/rand"
	"testing"
)

// Phase-resolved benchmarks for the multi-window query path -- the evaluation
// plan's "Figure 2: Multi-Window Query Performance" and, specifically, the
// three finer-grained costs it asks for that the public API cannot separate on
// its own: virtual-expansion cost, counter-merging cost, and final
// query-computation cost.
//
// Why these live inside package self_mending rather than in the evaluation
// harness (self-mending-integration's eval/query, which measures the same
// mechanisms end to end and writes the figure's CSV): both halves of a merge
// happen inside ONE unexported call per input sketch. mergeCountMinSketches
// computes the virtual-expansion mapping (virtualExpandedColumnSources) and
// then runs the counter-add loop over it, and neither is reachable from
// outside the package. An external harness can only ever time
// Merge/EfficientMerge as a whole, so the split has to be measured here.
//
// The two merge mechanisms being split apart:
//
//   - PHYSICAL expansion (Merge, merge.go) -- what the production query path
//     actually calls today (window_merge.go's mergeRange). It Clones every
//     input, calls Expand on each clone narrower than the widest (physically
//     materialising the wider counter array), and then adds equal-width
//     sketches together. Its phases are "clone+Expand" and "same-size add".
//
//   - VIRTUAL expansion (EfficientMerge, efficient_merge.go) -- the mechanism
//     the plan proposes. It never clones and never resizes anything: it adds
//     each input straight into a fresh widest-shaped accumulator through
//     virtualExpandedColumnSources, an index remap from a wide destination
//     column back to the narrow source column that would have been copied
//     into it. Its phases are "compute the mapping" and "apply it".
//
//     Worth knowing while reading these numbers: EfficientMerge is exported
//     and tested (efficient_merge_test.go) but is NOT called anywhere in
//     production yet -- mergeRange still calls Merge. These benchmarks
//     quantify what switching would buy; they deliberately do not make the
//     switch.
//
// A note on how the phase split is done, since the honesty of the numbers
// depends on it:
//
//   - Physical clone+Expand is measured through the exported API only
//     (Clone, Expand).
//   - Physical same-size add has to call the unexported
//     mergeSelfMendingCountMinSketchesSameSize: Merge always clones first, so
//     no public entry point reaches the add loop on its own.
//   - Virtual mapping calls the unexported virtualExpandedColumnSources
//     directly. The APPLY half (the add loop) is not benchmarked directly,
//     because the loop is written inline inside mergeCountMinSketches and
//     copying it into a benchmark would measure a copy that can silently
//     drift from the real one. Instead BenchmarkQueryPhaseVirtualCombine
//     times mapping+apply together, and the apply cost is reported in
//     docs/query-latency-benchmark.md as Combine - Mapping.
//
// Every phase here INCLUDES releasing whatever it allocated, and no benchmark
// calls b.StopTimer inside its iteration loop. Both choices are deliberate:
//
//   - b.StopTimer/b.StartTimer each call runtime.ReadMemStats, which stops the
//     world. Bracketing a per-iteration teardown out of the timer that way
//     cost more in jitter than the teardown itself: an early draft of this
//     file measured clone-only at the same ns/op for a uniform and a
//     1.5x-wider workload, and measured clone+Expand as CHEAPER than clone in
//     the uniform condition where Expand is never called. Both artefacts
//     disappeared once the per-iteration StopTimer went away.
//   - Counting the frees is also the more honest split, because it lets the
//     phases add up: Merge really does have to hand every clone's pages back
//     to the pool, and that release is a cost virtual expansion never pays at
//     all (it has no clones). Charging it to the clone phase is what makes
//     Accumulator + CloneExpand + SameSizeAdd reconstruct the physical total.
//
// Run:
//
//	go test -run='^$' -bench='QueryPhase' -cpu=1 -count=5 ./...
//
// -cpu=1 is not cosmetic. Every benchmark here is single-goroutine but
// allocation-heavy, and on a many-core host the parallel GC's own scheduling
// made run-to-run spread reach 2x -- enough to invert phases that differ by
// less than that. Pinning GOMAXPROCS=1 brought the same measurements inside
// ~3%, and made the uniform-condition self-check (clone == clone+Expand, since
// Expand is never called) actually hold. Numbers taken at the default
// GOMAXPROCS should not be trusted to a factor of two.
//
// Results and their interpretation: docs/query-latency-benchmark.md.

const (
	qpRow            = 4
	qpNumSubSketches = 2
	qpGlobalMinCol   = 64   // total across sub-sketches; must divide evenly by qpNumSubSketches
	qpBaseCol        = 512  // total width of the NARROWEST window sketch
	qpDomain         = 4096 // distinct keys inserted per window
	qpInsertsPerWin  = 4000
	qpQueryKeys      = 64 // heavy hitters scored per query; see queryPhaseFixture.keys
	qpSplitSeed      = uint32(0xa0761d65)
	qpZipfS          = 1.1 // math/rand's Zipf requires s > 1; 1.1 is a mild heavy-hitter skew
)

// queryPhaseShapes is the (window count, width spread) matrix every phase is
// measured over. widthDiff == 0 is the plan's "Uniform CMS merge" condition:
// every window already has the same width, so physical expansion never calls
// Expand and virtual expansion's mapping is the identity. It is a sweep point,
// not a separate merge implementation -- see docs/query-latency-benchmark.md.
var queryPhaseShapes = []struct {
	name      string
	windows   int
	widthDiff int // total-column spread between the narrowest and widest window
}{
	{"windows=4/uniform", 4, 0},
	{"windows=4/widthdiff=512", 4, 512},
	{"windows=16/uniform", 16, 0},
	{"windows=16/widthdiff=512", 16, 512},
}

// queryPhaseFixture is one multi-window query workload: the per-window
// sketches a range query would find, plus the keys it would score.
type queryPhaseFixture struct {
	sketches []SelfMendingCountMinSketch
	keys     []string
	// targetSubCol is the widest input's sub-sketch width -- the width both
	// merge mechanisms expand everything else up to.
	targetSubCol int
}

func (f *queryPhaseFixture) free() {
	freeSelfMendingSketchList(f.sketches)
}

// queryPhaseWidths spreads windows sketch widths linearly from base (the
// narrowest) to base+widthDiff (the widest), rounded to even totals so each
// half-width sub-sketch stays a whole number. A single window has no spread to
// express, so it just gets base.
//
// Monotonically increasing widths stand in for a series whose traffic grew
// over the queried range; the order does not actually matter to either merge
// mechanism (Merge sorts by width, EfficientMerge sizes its accumulator from
// the widest), so this is only about producing a controlled spread.
func queryPhaseWidths(windows, base, widthDiff int) []int {
	widths := make([]int, windows)
	for w := range widths {
		col := base
		if windows > 1 {
			col = base + widthDiff*w/(windows-1)
		}
		if col%2 != 0 {
			col++
		}
		widths[w] = col
	}
	return widths
}

func newQueryPhaseFixture(b *testing.B, windows, widthDiff int) *queryPhaseFixture {
	b.Helper()

	widths := queryPhaseWidths(windows, qpBaseCol, widthDiff)
	f := &queryPhaseFixture{sketches: make([]SelfMendingCountMinSketch, 0, windows)}

	for w, col := range widths {
		s, err := NewSelfMeasuringCountMinSketchWithSubSketches(
			qpRow, col, qpNumSubSketches, testSeed, qpSplitSeed, qpGlobalMinCol,
		)
		if err != nil {
			freeSelfMendingSketchList(f.sketches)
			b.Fatalf("NewSelfMeasuringCountMinSketchWithSubSketches(col=%d): %v", col, err)
		}
		// Each window gets its own RNG stream, so the same key is a heavy
		// hitter everywhere (the regime the query path actually sees) without
		// every window holding a byte-identical distribution.
		rng := rand.New(rand.NewSource(int64(1 + w)))
		zipf := rand.NewZipf(rng, qpZipfS, 1, uint64(qpDomain-1))
		for i := 0; i < qpInsertsPerWin; i++ {
			s.SelfMendingCMProcessing(queryPhaseKey(int(zipf.Uint64())), 1)
		}
		f.sketches = append(f.sketches, s)
		if sub := s.SubSketchCol(); sub > f.targetSubCol {
			f.targetSubCol = sub
		}
	}

	// Zipf concentrates mass on the low indices, so keys 0..qpQueryKeys-1 are
	// the range's heavy hitters -- the keys a top-k query would actually ask
	// about, and the regime rangeEstimateBreakEven (window_merge.go) says is
	// worth answering without a merge at all.
	f.keys = make([]string, qpQueryKeys)
	for i := range f.keys {
		f.keys[i] = queryPhaseKey(i)
	}
	return f
}

func queryPhaseKey(i int) string { return fmt.Sprintf("key-%06d", i) }

// widestOf returns the input both merge mechanisms take their target shape
// from: Merge sorts and expands up to it, EfficientMerge sizes its accumulator
// like it.
func widestOf(sketches []SelfMendingCountMinSketch) SelfMendingCountMinSketch {
	widest := sketches[0]
	for _, s := range sketches[1:] {
		if s.SubSketchCol() > widest.SubSketchCol() {
			widest = s
		}
	}
	return widest
}

// mergedFixtureSketch merges f the way the production path does (Merge), for
// the benchmarks that measure query cost AFTER a merged sketch already exists.
func mergedFixtureSketch(b *testing.B, f *queryPhaseFixture) SelfMendingCountMinSketch {
	b.Helper()
	merged, err := Merge(f.sketches)
	if err != nil {
		b.Fatalf("Merge: %v", err)
	}
	return merged
}

// accumulatorLike builds the empty widest-shaped destination both merge
// mechanisms accumulate into, so the phase benchmarks below can exclude the
// (identical, one-per-merge) accumulator construction from the phase they are
// actually timing.
func accumulatorLike(b *testing.B, widest SelfMendingCountMinSketch) SelfMendingCountMinSketch {
	b.Helper()
	acc, err := newEmptySelfMendingCountMinSketchLike(widest)
	if err != nil {
		b.Fatalf("newEmptySelfMendingCountMinSketchLike: %v", err)
	}
	return acc
}

func forEachQueryPhaseShape(b *testing.B, fn func(b *testing.B, f *queryPhaseFixture)) {
	for _, shape := range queryPhaseShapes {
		b.Run(shape.name, func(b *testing.B) {
			f := newQueryPhaseFixture(b, shape.windows, shape.widthDiff)
			defer f.free()
			b.ReportAllocs()
			b.ResetTimer()
			fn(b, f)
		})
	}
}

// --- Physical expansion (Merge): the path production uses today ---

// BenchmarkQueryPhasePhysicalMergeTotal is the whole public Merge -- clone
// every input, Expand the narrow ones, add them all into a fresh accumulator --
// plus releasing the merged result, which every caller of MergeRange has to do.
// It is the baseline the phase benchmarks below decompose.
func BenchmarkQueryPhasePhysicalMergeTotal(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		for i := 0; i < b.N; i++ {
			merged, err := Merge(f.sketches)
			if err != nil {
				b.Fatal(err)
			}
			_ = merged.FreeCountSketch()
		}
	})
}

// BenchmarkQueryPhasePhysicalClone isolates the clone half of Merge's first
// stage: every input is copied verbatim (and later released) so the merge never
// mutates a live window. This is pure cost -- virtual expansion skips it
// entirely -- and it is paid even in the uniform (widthDiff=0) condition, which
// is why virtual expansion is expected to win there too, not only at a
// nontrivial width spread.
func BenchmarkQueryPhasePhysicalClone(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		clones := make([]SelfMendingCountMinSketch, len(f.sketches))
		for i := 0; i < b.N; i++ {
			for j := range f.sketches {
				c, err := f.sketches[j].Clone()
				if err != nil {
					b.Fatal(err)
				}
				clones[j] = c
			}
			freeSelfMendingSketchList(clones)
		}
	})
}

// BenchmarkQueryPhasePhysicalCloneExpand is Merge's whole first stage: clone,
// physically widen every clone narrower than the widest, release. Subtracting
// BenchmarkQueryPhasePhysicalClone gives the Expand cost on its own -- the
// counter-array reallocation and parent-cell copy that virtual expansion
// replaces with an index lookup.
//
// In the uniform condition Expand is never called, so the two benchmarks should
// land on the same number there; that agreement is the self-check that the
// subtraction means anything.
func BenchmarkQueryPhasePhysicalCloneExpand(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		clones := make([]SelfMendingCountMinSketch, len(f.sketches))
		for i := 0; i < b.N; i++ {
			for j := range f.sketches {
				c, err := f.sketches[j].Clone()
				if err != nil {
					b.Fatal(err)
				}
				if grow := f.targetSubCol - c.SubSketchCol(); grow > 0 {
					if err := c.Expand(grow); err != nil {
						b.Fatal(err)
					}
				}
				clones[j] = c
			}
			freeSelfMendingSketchList(clones)
		}
	})
}

// BenchmarkQueryPhaseAccumulator is the one cost BOTH mechanisms share and
// neither's phases otherwise account for: constructing the empty widest-shaped
// destination sketch a merge accumulates into, and releasing it afterwards.
// Measuring it separately is what lets the phase numbers reconstruct the
// totals:
//
//	physical total ~= Accumulator + CloneExpand + SameSizeAdd
//	virtual  total ~= Accumulator + Combine
func BenchmarkQueryPhaseAccumulator(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		widest := widestOf(f.sketches)
		for i := 0; i < b.N; i++ {
			acc, err := newEmptySelfMendingCountMinSketchLike(widest)
			if err != nil {
				b.Fatal(err)
			}
			_ = acc.FreeCountSketch()
		}
	})
}

// BenchmarkQueryPhasePhysicalSameSizeAdd is the counter-merging cost of the
// physical path with expansion already paid for: adding equal-width sketches
// cell by cell into the accumulator.
//
// This one reaches for the unexported mergeSelfMendingCountMinSketchesSameSize
// on purpose. Merge always clones before it adds, so there is no exported way
// to reach the add loop alone; timing Merge and subtracting clone+Expand would
// fold the accumulator construction and the frees into the remainder.
//
// The inputs are cloned-and-expanded ONCE, outside the timer, and re-added
// every iteration: the add is a pure read of the sources, so reusing them
// changes nothing but the accumulator's (unbounded, and unread) counter
// values.
func BenchmarkQueryPhasePhysicalSameSizeAdd(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		expanded := make([]SelfMendingCountMinSketch, len(f.sketches))
		for j := range f.sketches {
			c, err := f.sketches[j].Clone()
			if err != nil {
				b.Fatal(err)
			}
			if grow := f.targetSubCol - c.SubSketchCol(); grow > 0 {
				if err := c.Expand(grow); err != nil {
					b.Fatal(err)
				}
			}
			expanded[j] = c
		}
		defer freeSelfMendingSketchList(expanded)

		acc := accumulatorLike(b, expanded[0])
		defer func() { _ = acc.FreeCountSketch() }()
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			for j := range expanded {
				if err := mergeSelfMendingCountMinSketchesSameSize(&acc, expanded[j]); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

// --- Virtual expansion (EfficientMerge): the mechanism the plan proposes ---

// BenchmarkQueryPhaseVirtualMergeTotal is the whole public EfficientMerge plus
// releasing its result -- the virtual-expansion counterpart of
// BenchmarkQueryPhasePhysicalMergeTotal, measured identically so the two are
// directly comparable.
func BenchmarkQueryPhaseVirtualMergeTotal(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		for i := 0; i < b.N; i++ {
			merged, err := EfficientMerge(f.sketches)
			if err != nil {
				b.Fatal(err)
			}
			_ = merged.FreeCountSketch()
		}
	})
}

// BenchmarkQueryPhaseVirtualMapping is the virtual-expansion cost proper: for
// every input sub-sketch, building the targetCol-long index remap that says
// which narrow source column each wide destination column reads from. It is
// the entire thing virtual expansion does INSTEAD of physically widening a
// sketch, so it is the number to compare against Expand.
//
// One allocation of targetCol ints per sub-sketch per merge, independent of
// the row count -- which is why the mapping is cheap next to an Expand that
// has to touch row*targetCol counters.
func BenchmarkQueryPhaseVirtualMapping(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		for i := 0; i < b.N; i++ {
			for j := range f.sketches {
				for k := range f.sketches[j].cm {
					if _, err := f.sketches[j].cm[k].virtualExpandedColumnSources(f.targetSubCol); err != nil {
						b.Fatal(err)
					}
				}
			}
		}
	})
}

// BenchmarkQueryPhaseVirtualCombine is mapping plus the counter-add loop that
// consumes it: exactly what EfficientMerge does per input once its accumulator
// exists. Subtracting BenchmarkQueryPhaseVirtualMapping gives the add loop's
// own cost -- the virtual path's counter-merging cost, directly comparable to
// BenchmarkQueryPhasePhysicalSameSizeAdd.
//
// The add loop is not timed on its own because it is written inline inside
// mergeCountMinSketches; a copy of it living in this file would be free to
// drift away from the code it claims to measure. Subtraction keeps the
// measurement anchored to the real loop.
func BenchmarkQueryPhaseVirtualCombine(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		acc := accumulatorLike(b, widestOf(f.sketches))
		defer func() { _ = acc.FreeCountSketch() }()
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			for j := range f.sketches {
				if err := mergeSelfMendingCountMinSketches(&acc, f.sketches[j]); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

// --- Final query computation: scoring keys once a merge exists (or without one) ---

// BenchmarkQueryPhaseEstimateMerged is the final query-computation cost: one
// key's point estimate against an ALREADY merged sketch. It is flat in the
// window count by construction (the windows are gone -- there is one sketch
// left), which is the whole reason a merge is worth paying for when many keys
// are scored.
func BenchmarkQueryPhaseEstimateMerged(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		merged := mergedFixtureSketch(b, f)
		defer func() { _ = merged.FreeCountSketch() }()
		b.ResetTimer()

		var sink float64
		for i := 0; i < b.N; i++ {
			sink += merged.EstimateString(f.keys[i%len(f.keys)])
		}
		benchSink = sink
	})
}

// BenchmarkQueryPhaseIndependentSum is the evaluation plan's "Independent
// queries" baseline, per key and with no merge at all: ask every window for
// its OWN already-row-reduced estimate and sum those. Cost is O(windows) per
// key, so it scales with the window count where the merged estimate does not.
//
// Accuracy note, since these benchmarks only measure speed: summing per-window
// minima gives sum_w min_r cell, while a merge gives min_r sum_w cell. Sum of
// minima never exceeds the minimum of sums, so this baseline's estimate is
// actually the TIGHTER of the two (both are upper bounds on the truth). What it
// gives up is amortisation: nothing is reusable across keys.
func BenchmarkQueryPhaseIndependentSum(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		var sink float64
		for i := 0; i < b.N; i++ {
			key := f.keys[i%len(f.keys)]
			var sum float64
			for j := range f.sketches {
				sum += f.sketches[j].EstimateString(key)
			}
			sink += sum
		}
		benchSink = sink
	})
}

// BenchmarkQueryPhaseRangeEstimate is RangeEstimate, self-mending's third
// no-merge scoring path and NOT one of the plan's four named baselines. It
// sums each window's raw per-row cells and takes the min across rows once at
// the end, so it returns exactly the merged estimate (min_r sum_w cell) while
// paying only O(windows*row) per key. Included here because it is the real
// competitor to a merge in the heavy-hitters regime -- window_merge.go's topK
// already chooses between it and Merge at rangeEstimateBreakEven(maxCol) =
// maxCol/4 keys.
func BenchmarkQueryPhaseRangeEstimate(b *testing.B) {
	forEachQueryPhaseShape(b, func(b *testing.B, f *queryPhaseFixture) {
		var sink float64
		for i := 0; i < b.N; i++ {
			sink += RangeEstimate(f.keys[i%len(f.keys)], f.sketches)
		}
		benchSink = sink
	})
}
