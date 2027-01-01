// Package query is the evaluation harness for the evaluation plan's
// "Section 2 / Figure 2: Multi-Window Query Performance": what it costs to
// answer a query that spans several tumbling windows whose sketches have
// DIFFERENT widths, measured end to end through self-mending's public API.
//
// The plan names four baselines. Three of them are separate code paths and
// live in baselines.go:
//
//   - Virtual expansion (the proposed mechanism) -- sm.EfficientMerge, which
//     never clones or resizes an input: it adds each window straight into a
//     fresh widest-shaped accumulator through an index remap.
//   - Physical expansion -- sm.Merge, which Clones every input, Expands the
//     narrow ones into real wider counter arrays, then adds equal-width
//     sketches. This is what the production query path
//     (TumblingWindowManager.MergeRange) actually calls today.
//   - Independent queries -- no merge at all: ask each window for its OWN
//     estimate and sum those, per key.
//
// The fourth, "Uniform CMS merge," is NOT a fourth code path, and there is no
// fifth merge function to go looking for. It is the CONDITION where every
// window already has the same width, so sm.Merge never calls Expand and
// sm.EfficientMerge's remap is the identity. This package realises it as the
// WidthDiff == 0 sweep point (Point.Uniform), applied to both merge baselines
// -- see Point's own doc.
//
// A fifth data point, RangeEstimate, is reported alongside them and is
// explicitly NOT one of the plan's four baselines. It is included because it
// is the mechanism self-mending's own query path actually competes a merge
// against (window_merge.go's topK switches to it below
// rangeEstimateBreakEven(maxCol) keys), and because ignoring it would make the
// "independent queries" baseline look like self-mending's best no-merge option
// when it isn't. See BaselineRangeEstimate's doc for how the two differ.
//
// # What this package measures, and what it doesn't
//
// This package supports caller-selected E2E and phase-level measurement. In
// phase mode it consumes self-mending's public latency instrumentation and
// reports clone, physical/virtual expansion, accumulator, counter merge, and
// final computation alongside the outer total. The library's standalone
// benchmarks remain useful for microbenchmarking, but are not required to
// produce this harness's CSV.
//
// It also does not measure accuracy, and Figure 1 is where accuracy lives. What
// it can OPTIONALLY do, off by default and never on a timed path, is verify
// that the queries it timed returned correct-ish answers on its own workload,
// and surface self-mending's own unseen-error diagnostic for the sketches it
// built. See Config.AccuracyCheck and Accuracy, both of which spell out at
// length why that is a debug signal and not a second Figure 1.
//
// # Why this package generates its own trace
//
// eval/trace (Figure 1's Zipf trace generator) is the natural source of
// skewed synthetic data, and this package deliberately does not use it: it
// lives on the unmerged Figure 1 branch, and Figure 2 is kept independent of
// that PR rather than stacked on it. The self-contained generator in this file
// is a fair substitute here because query cost is independent of what the
// counters hold -- estimating a key touches the same cells whatever their
// values -- so the trace's only real job is to make the queried keys genuine
// heavy hitters, which one Zipf draw per window does. Once Figure 1 lands,
// swapping in trace.Generate is a change to BuildWorkload's per-window insert
// loop alone -- nothing else in this package looks at where the values came
// from.
package query

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"

	sm "github.com/froot-netsys/self-mending"
)

// Point is one point of the plan's sweep: "Number of queried windows / Number
// of queried keys / Difference between the widths of the queried CMSs."
type Point struct {
	Windows int // how many consecutive tumbling windows the query range spans
	Keys    int // how many keys the query scores over that range
	// WidthDiff is the total-column difference between the narrowest and the
	// widest window sketch in the range. 0 is the plan's "Uniform CMS merge"
	// baseline: every window is already the same width, so physical expansion
	// never calls Expand and virtual expansion's remap is the identity.
	WidthDiff int
}

// Uniform reports whether this point is the plan's "Uniform CMS merge"
// condition. It is a property of the sweep, not of a baseline -- both merge
// baselines are measured at uniform and non-uniform points alike.
func (p Point) Uniform() bool { return p.WidthDiff == 0 }

func (p Point) String() string {
	return fmt.Sprintf("windows=%d/keys=%d/widthdiff=%d", p.Windows, p.Keys, p.WidthDiff)
}

// SketchConfig is the shape every window sketch in a workload shares. Every
// field except the width has to match across windows or neither merge
// mechanism will accept them (self-mending validates row, seed, split seed,
// sub-sketch count and global_min_col on every merge), which is exactly why
// width is the only thing this evaluation varies.
type SketchConfig struct {
	Row            int
	NumSubSketches int
	// NarrowestCol is the TOTAL width (across sub-sketches) of the narrowest
	// window in a range; the widest is NarrowestCol + Point.WidthDiff.
	NarrowestCol int
	// GlobalMinCol is the expandable-index segment size, also a total across
	// sub-sketches. It must divide evenly by NumSubSketches and must not
	// exceed NarrowestCol (self-mending silently widens any sketch narrower
	// than its own global_min_col, which would quietly collapse a width
	// spread this evaluation is trying to control).
	GlobalMinCol int
	Seed         uint64
	SplitSeed    uint32
}

// DefaultSketchConfig mirrors the shape eval/harness gives Figure 1's
// policies: a modest row count, two sub-sketches (self-mending's own default),
// and fixed seeds so every sweep point hashes identically -- differences
// between baselines then come from the mechanism, never from hash-collision
// luck.
func DefaultSketchConfig() SketchConfig {
	return SketchConfig{
		Row:            4,
		NumSubSketches: 2,
		NarrowestCol:   512,
		GlobalMinCol:   64,
		Seed:           0x9e3779b185ebca77,
		SplitSeed:      0xa0761d65,
	}
}

// WorkloadConfig describes the synthetic data behind one sweep point.
type WorkloadConfig struct {
	Sketch SketchConfig

	// Domain is the number of distinct values a window can draw. It must be at
	// least the largest Point.Keys in the sweep: the queried keys are taken
	// from this domain (see Workload.Keys).
	Domain int
	// InsertsPerWindow is how many samples land in each window's sketch.
	InsertsPerWindow int
	// Skew is the Zipf exponent: 0 is uniform, larger concentrates mass on the
	// low-numbered values. Only its effect on WHICH keys are heavy matters
	// here -- see this package's doc on why query cost is value-independent.
	Skew float64
	Seed int64
}

// DefaultWorkloadConfig is a skewed workload wide enough to serve the largest
// key counts the CLI sweeps by default.
func DefaultWorkloadConfig() WorkloadConfig {
	return WorkloadConfig{
		Sketch:           DefaultSketchConfig(),
		Domain:           4096,
		InsertsPerWindow: 4000,
		Skew:             1.1,
		Seed:             1,
	}
}

// Workload is one query range, materialised: the per-window sketches a
// multi-window query would find, and the keys it would score against them.
//
// Every baseline is measured against the SAME Workload value, so a difference
// in measured latency can only come from the mechanism. That is safe because
// no baseline mutates it: sm.Merge clones before it expands, sm.EfficientMerge
// accumulates into a fresh sketch, and the two no-merge paths only read.
type Workload struct {
	Sketches []sm.SelfMendingCountMinSketch
	Keys     []string

	NarrowestCol int
	WidestCol    int
}

// Close releases the pooled counter pages behind every window sketch. Callers
// must call it; self-mending's sketches are pool-backed, not GC-backed.
func (w *Workload) Close() error {
	var firstErr error
	for i := range w.Sketches {
		if err := w.Sketches[i].FreeCountSketch(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	w.Sketches = nil
	return firstErr
}

// WindowWidths spreads a range's window widths linearly from cfg.NarrowestCol
// to cfg.NarrowestCol+widthDiff, rounding each to a multiple of
// cfg.NumSubSketches so every sub-sketch keeps a whole number of columns.
//
// The widths increase monotonically across the range, standing in for a series
// whose traffic grew while the query range was accumulating. The order does not
// actually matter to either merge mechanism (sm.Merge sorts by width;
// sm.EfficientMerge sizes its accumulator from the widest), so this only
// controls the SPREAD, which is what the plan asks to vary.
//
// A single-window range has no spread to express and simply gets the narrowest
// width; widthDiff is meaningless there, and Point{Windows: 1} exists in a
// sweep only as the trivial baseline every merge cost is compared against.
func WindowWidths(cfg SketchConfig, windows, widthDiff int) []int {
	widths := make([]int, windows)
	for w := range widths {
		col := cfg.NarrowestCol
		if windows > 1 {
			col = cfg.NarrowestCol + widthDiff*w/(windows-1)
		}
		if rem := col % cfg.NumSubSketches; rem != 0 {
			col += cfg.NumSubSketches - rem
		}
		widths[w] = col
	}
	return widths
}

// WindowValues draws the raw synthetic samples one query range is made of:
// windows slices of cfg.InsertsPerWindow values each, every value an index into
// cfg.Domain drawn from the same Zipf distribution.
//
// This is the single source of a workload's data. BuildWorkload feeds it
// straight into per-window sketches; eval/query/backend feeds the same draws,
// unchanged, into a real Prometheus and a real VictoriaMetrics over
// remote_write, so the two paths a deployment picks between (answer from the
// sketch cache, or evaluate exactly over raw samples) are measured against
// byte-identical data rather than two independently generated traces.
//
// One RNG stream per window, so the same values are heavy in every window (what
// a real series looks like, and what makes a range query over the same key set
// meaningful) without every window holding a byte-identical distribution.
func WindowValues(cfg WorkloadConfig, windows int) [][]float64 {
	dist := newZipf(cfg.Domain, cfg.Skew)
	out := make([][]float64, windows)
	for idx := range out {
		rng := newRNG(cfg.Seed + int64(idx))
		vals := make([]float64, cfg.InsertsPerWindow)
		for i := range vals {
			vals[i] = float64(dist.sample(rng))
		}
		out[idx] = vals
	}
	return out
}

// BuildWorkload materialises one sweep point: p.Windows sketches of controlled,
// spreading widths, each filled with its own Zipf draw, plus the p.Keys keys
// the query will score.
func BuildWorkload(cfg WorkloadConfig, p Point) (*Workload, error) {
	if err := validate(cfg, p); err != nil {
		return nil, err
	}

	widths := WindowWidths(cfg.Sketch, p.Windows, p.WidthDiff)
	w := &Workload{
		Sketches:     make([]sm.SelfMendingCountMinSketch, 0, p.Windows),
		NarrowestCol: widths[0],
		WidestCol:    widths[0],
	}

	values := WindowValues(cfg, p.Windows)
	for idx, col := range widths {
		s, err := sm.NewSelfMeasuringCountMinSketchWithSubSketches(
			cfg.Sketch.Row, col, cfg.Sketch.NumSubSketches,
			cfg.Sketch.Seed, cfg.Sketch.SplitSeed, cfg.Sketch.GlobalMinCol,
		)
		if err != nil {
			_ = w.Close()
			return nil, fmt.Errorf("window %d (col=%d): %w", idx, col, err)
		}
		for _, v := range values[idx] {
			s.SelfMendingCMProcessing(FormatKey(v), 1)
		}
		w.Sketches = append(w.Sketches, s)
		if col < w.NarrowestCol {
			w.NarrowestCol = col
		}
		if col > w.WidestCol {
			w.WidestCol = col
		}
	}

	// The Zipf draw concentrates mass on the low-numbered values, so values
	// 0..Keys-1 are the range's heavy hitters -- the keys a top-k query would
	// actually ask about, and the regime self-mending's own
	// rangeEstimateBreakEven heuristic is written for. Taking them from the
	// head of the distribution rather than at random also keeps the key set
	// nested as Point.Keys grows, so a larger key count is strictly a superset
	// of a smaller one.
	w.Keys = make([]string, p.Keys)
	for i := range w.Keys {
		w.Keys[i] = FormatKey(float64(i))
	}
	return w, nil
}

func validate(cfg WorkloadConfig, p Point) error {
	sk := cfg.Sketch
	switch {
	case p.Windows < 1:
		return errors.New("query: Point.Windows must be at least 1")
	case p.Keys < 1:
		return errors.New("query: Point.Keys must be at least 1")
	case p.WidthDiff < 0:
		return errors.New("query: Point.WidthDiff must be non-negative")
	case sk.Row < 1:
		return errors.New("query: SketchConfig.Row must be at least 1")
	case sk.NumSubSketches < 1:
		return errors.New("query: SketchConfig.NumSubSketches must be at least 1")
	case sk.GlobalMinCol < 1 || sk.GlobalMinCol%sk.NumSubSketches != 0:
		return fmt.Errorf("query: SketchConfig.GlobalMinCol (%d) must be positive and divisible by NumSubSketches (%d)",
			sk.GlobalMinCol, sk.NumSubSketches)
	case sk.NarrowestCol < sk.GlobalMinCol:
		// self-mending widens any sketch narrower than its own global_min_col
		// without complaining, which would silently shrink the width spread
		// this sweep point is supposed to be measuring.
		return fmt.Errorf("query: SketchConfig.NarrowestCol (%d) must be at least GlobalMinCol (%d)",
			sk.NarrowestCol, sk.GlobalMinCol)
	case p.Keys > cfg.Domain:
		return fmt.Errorf("query: Point.Keys (%d) exceeds WorkloadConfig.Domain (%d): "+
			"there are not that many distinct keys to score", p.Keys, cfg.Domain)
	case cfg.InsertsPerWindow < 1:
		return errors.New("query: WorkloadConfig.InsertsPerWindow must be at least 1")
	}

	// self-mending caps each SUB-sketch at CM_COL_NO columns and silently
	// truncates past it -- which, like the global_min_col floor above, would
	// quietly collapse the width spread instead of failing.
	maxTotal := sm.CM_COL_NO * sk.NumSubSketches
	if widest := sk.NarrowestCol + p.WidthDiff; widest > maxTotal {
		return fmt.Errorf("query: widest window (%d columns) exceeds self-mending's cap of %d "+
			"(CM_COL_NO=%d per sub-sketch x %d sub-sketches)",
			widest, maxTotal, sm.CM_COL_NO, sk.NumSubSketches)
	}
	return nil
}

// FormatKey matches self-mending's own defaultKeyFunc exactly
// (strconv.FormatFloat(v, 'g', -1, 64)), the same convention eval/policy uses,
// so a value inserted here maps to the same cell whichever side formats it.
func FormatKey(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// newRNG builds one window's deterministic value stream. Every draw in this
// package goes through it, so a test can replay a window's exact inserts by
// seeding the same way (see query_test.go's countPerKey).
func newRNG(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }

// zipf is a precomputed discrete Zipf-like distribution over {0,...,n-1}:
// P(i) proportional to 1/(i+1)^s. s=0 is uniform, larger s concentrates mass on
// the low-numbered values. This mirrors eval/trace's own zipfDist rather than
// using math/rand.Zipf, which cannot express s <= 1 at all -- see this
// package's doc for why the generator is local instead of imported.
type zipf struct {
	cdf []float64
}

func newZipf(n int, s float64) *zipf {
	weights := make([]float64, n)
	var sum float64
	for i := range weights {
		w := 1.0 / math.Pow(float64(i+1), s)
		weights[i] = w
		sum += w
	}
	cdf := make([]float64, n)
	var acc float64
	for i, w := range weights {
		acc += w / sum
		cdf[i] = acc
	}
	return &zipf{cdf: cdf}
}

func (z *zipf) sample(rng *rand.Rand) int {
	u := rng.Float64()
	i := sort.Search(len(z.cdf), func(i int) bool { return z.cdf[i] >= u })
	if i >= len(z.cdf) {
		i = len(z.cdf) - 1
	}
	return i
}
