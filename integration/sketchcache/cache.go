// Package sketchcache is the reusable core of the warm tier's sketch
// mechanics: an in-process wrapper around the self-mending tumbling-window
// sketch index (github.com/froot-netsys/self-mending), with no dependency on
// HTTP, PromQL/MetricsQL parsing, or any particular query engine.
//
// It exists so the sketch-cache logic can be embedded directly inside a
// patched Prometheus query engine (a caching layer
// under existing rollup functions, evaluated in-process during normal query
// execution).
package sketchcache

import (
	"fmt"

	sm "github.com/froot-netsys/self-mending"
	"github.com/prometheus/prometheus/model/labels"
)

// Config configures a Cache's tumbling-window sketches. It mirrors
// self-mending's TumblingConfig, minus the fields self-mending derives internally
// (hash seeds) or that a caller has no reason to vary (Origin is always 0: every Cache
// aligns windows to the epoch).
type Config struct {
	WindowMS    int64   // tumbling-window length in milliseconds; must be > 0
	Retain      int     // closed windows kept queryable per series
	Row         int     // sketch hash rows (0 = library default)
	InitCol     int     // initial sketch width (0 = default 256)
	MinCol      int     // lower width clamp / expandable-index segment size (0 = library default)
	MaxCol      int     // upper width clamp (0 = library default)
	TargetError float64 // target weighted unseen error for the width controller
	Adapt       string  // "" / "target" (default) or "proportional"

	// TopKOverTimeHeavyHitters is the per-window heap capacity of the
	// *per-series* sketches backing TopKOverTime (Count-Min + heap over the
	// series' value distribution; the answer discloses its unseen error).
	// The per-series sketches are built only when it is > 0. 0 (default)
	// builds none: TopKOverTime and LookUp then always decline, and the
	// engine evaluates topk_over_time exactly from raw samples.
	TopKOverTimeHeavyHitters int

	// TopKDisabled turns off the shared per-metric sketches that back
	// TopK/TopKCanAnswer. Building them costs one extra sketch insertion per
	// sample, paid by every deployment whether or not it ever queries topk(...).
	TopKDisabled bool
	// TopKInitCol/TopKMinCol/TopKMaxCol size the shared sketches independently
	// of the per-series ones (0 selects the default).
	TopKInitCol int
	TopKMinCol  int
	TopKMaxCol  int
	// TopKRollup is the rollup the shared sketches accumulate for, and
	// therefore the only one TopK can answer: "sum_over_time" (default) or
	// "count_over_time". See hhMetric's doc for why one index can't serve both.
	TopKRollup string
	// TopKGroupBy maps a metric name to the labels its shared sketch is keyed
	// by. A metric absent from the map is keyed by full series identity: it
	// answers any grouping, but a group of m series then sums m estimates.
	TopKGroupBy map[string][]string
	// TopKHeavyHitters is the per-window heavy-hitters heap capacity. When >
	// 0, a metric that also has a TopKGroupBy entry keeps a bounded heap of
	// its top keys per window instead of a full key registry.
	TopKHeavyHitters int
	// TopKHeavyHittersRanges lets a heap-tracked metric answer a range of
	// several windows: the candidates are the union of the covered windows'
	// heaps, each estimated on the covered windows' sketches like a
	// registry's keys. It is an approximation: a key in the range's top-k
	// that ranked below every window's heap cutoff is in no heap and is
	// missed, so recall can fall below a registry's. Size the heaps for the
	// longest range (e.g. windows per range x k). Off, such ranges are
	// declined.
	TopKHeavyHittersRanges bool

	// TopKSketch and TopKOverTimeSketch pick the sketch of the shared
	// per-metric layer and of the per-series layer: "" / "self_mending"
	// (default) or "cms". "cms" is a plain Count-Min sketch whose width stays
	// at that layer's initial width (TopKInitCol / InitCol) in every window:
	// TargetError, Adapt and the layer's MinCol/MaxCol are ignored, and its
	// stats report no unseen error (Unseen = 0). Windows, retention, late
	// drops, candidates and the query paths are the same for both.
	TopKSketch string
	// TopKController picks the shared self-mending sketches' width
	// controller (ignored by a "cms" layer):
	//   - "default" or "": double the next window's width when the closed
	//     window's weighted EWMA unseen error is above target_error, halve it
	//     below half the target;
	//   - "aligned_ewma": self-mending's aligned EWMA controller. Windows use
	//     the aligned hashing scheme (row widths min_col/2 * 2^k, grown one
	//     row at a time), and the next window's layout is sized from the
	//     closed window's scaled EWMA unseen error: grown to about
	//     error/target times the counters in one step, held near the target,
	//     and shrunk only below 0.8 * target, by at most 40% of the counters
	//     (50% below a quarter of the target).
	//     init_col must be min_col * 2^k.
	TopKController string
	// TopKControllerMinCols is a floor on the aligned controller's total
	// width (combined columns of a window): the next window never gets a
	// layout with fewer than row x TopKControllerMinCols counters, whatever
	// the measured error. Growth is unchanged. Zero means no floor.
	TopKControllerMinCols int
	// TopKControllerShrinkHold, when > 1, lets the aligned controller
	// shrink only once that many consecutive closed windows measured an
	// error below 0.8 * target_error; until then it holds the width. It
	// keeps a load that alternates between light and heavy windows from
	// shrinking the sketch in every light window. 0 (or 1) shrinks at the
	// first such window.
	TopKControllerShrinkHold int
	// TopKControllerGrowCap, when > 0, caps the aligned controller's growth
	// at that many times the closed window's counters per window (it must
	// be > 1), however far its measured error is above target_error. 0
	// means no cap.
	TopKControllerGrowCap float64
	// TopKControllerJump, when > 1, lets the aligned controller ignore
	// TopKControllerGrowCap for a window whose measured error is above that
	// many times target_error: it grows in one window to the first layout
	// with at least (error/target_error)^TopKControllerJumpExp (0: 1) times
	// the counters. 0 means off.
	TopKControllerJump    float64
	TopKControllerJumpExp float64
	// TopKControllerPolicy, when set, replaces the aligned controller's grow
	// and shrink rules with a plain budget policy (PolicyProportional or
	// PolicyConstant). It excludes the hold, grow cap and jump options.
	TopKControllerPolicy string
	// TopKControllerFreeShrink drops the aligned controller's per-window
	// shrink limits (at most 40% fewer counters, 50% far below target, one
	// layout step near target); the hold still applies.
	TopKControllerFreeShrink bool
	// TopKSubSketches is how many sub-sketches a self-mending window of the
	// shared layer splits into (0: 2). Each key goes to one sub-sketch; the
	// others are probed for its unseen error. With an aligned controller
	// min_col must be a multiple of it.
	TopKSubSketches int
	// TopKThreshold, when > 0, replaces the heavy-hitter heaps of the
	// metrics in TopKGroupBy with threshold-admitted candidate sets: each
	// window keeps every key whose running estimate reached TopKThreshold
	// at one of its inserts (at most about L1 / TopKThreshold keys). They
	// answer AboveThreshold, not TopK. Exclusive with TopKHeavyHitters.
	TopKThreshold      float64
	TopKOverTimeSketch string
}

// Controller names accepted by Config.TopKController.
const (
	ControllerDefault     = "default"
	ControllerAlignedEWMA = "aligned_ewma"
)

// Sketch names accepted by Config.TopKSketch / Config.TopKOverTimeSketch,
// and reported back in TopKStats.Sketch / TopKOverTimeStats.Sketch.
const (
	SketchSelfMending = "self_mending"
	SketchCMS         = "cms"
)

// parseSketch reads a configured sketch name. "" selects self_mending.
func parseSketch(name string) (string, error) {
	switch name {
	case "", SketchSelfMending:
		return SketchSelfMending, nil
	case SketchCMS:
		return SketchCMS, nil
	default:
		return "", fmt.Errorf("sketchcache: sketch must be self_mending or cms, got %q", name)
	}
}

// fixedCol is the AdaptPolicy of a "cms" layer: every window gets the same width.
type fixedCol int

func (c fixedCol) NextCol(sm.WindowStats) int { return int(c) }

// A "cms" layer is the self-mending structure with ONE sub-sketch: there is
// no split, so its counters are exactly those of a plain Count-Min sketch of
// the full width. Its segment size equals that width, so a key's column is
// plain (row hash mod width). The library still probes the one sub-sketch
// after each insert as its "unseen error"; with no sibling that reads the
// key's own cells, so Cache never reports it.
const cmsSubSketches = 1

// selfMendingSubSketches is how many sub-sketches a self_mending window splits
// into: the library default, which the unseen-error probe compares.
const selfMendingSubSketches = 2

// Cache wraps up to two self-mending sketch layers, each built only when
// configured: the shared per-metric sketches backing TopK, and a
// SelfMendingSketches index -- one tumbling-window Count-Min sketch per
// series, keyed by labels.Labels -- backing TopKOverTime. Cache keeps no series registry of its own and does
// no label-matcher evaluation — a caller embedded in a query engine already knows exactly
// which series it is evaluating (from the engine's own series iteration), so
// there is nothing here to look up by matcher.
type Cache struct {
	sketches       *sm.SelfMendingSketches // per-series sketches backing TopKOverTime; nil when not configured
	topk           *topkIndex              // shared per-metric sketches backing TopK; nil when disabled
	heavyHitters   int                     // per-series heap capacity; TopKOverTimeCanAnswer's k check
	overTimeSketch string                  // per-series layer's sketch: SketchSelfMending or SketchCMS
	windowMS       int64                   // tumbling-window length; TopKOverTimeCanAnswer's range check
}

// New builds a Cache from cfg.
func New(cfg Config) (*Cache, error) {
	if cfg.WindowMS <= 0 {
		return nil, fmt.Errorf("sketchcache: WindowMS must be positive")
	}
	if cfg.Row <= 0 {
		cfg.Row = sm.CM_ROW_NO
	}
	if cfg.InitCol <= 0 {
		cfg.InitCol = 256
	}
	if cfg.Retain < 0 {
		cfg.Retain = 0
	}
	// self-mending retyped the per-row seed array as a single 64-bit seed: per-row
	// independence now comes from its internal rowMul constants, not from the seed.
	// Fixed, not configurable: there is no reason for two Cache instances to
	// hash differently.
	const seed uint64 = 0x9e3779b185ebca77
	const splitSeed uint32 = 0xa0761d65
	overTimeSketch, err := parseSketch(cfg.TopKOverTimeSketch)
	if err != nil {
		return nil, err
	}
	topkSketch, err := parseSketch(cfg.TopKSketch)
	if err != nil {
		return nil, err
	}
	c := &Cache{
		heavyHitters:   cfg.TopKOverTimeHeavyHitters,
		windowMS:       cfg.WindowMS,
		overTimeSketch: overTimeSketch,
	}
	if cfg.TopKOverTimeHeavyHitters > 0 {
		tc := sm.TumblingConfig{
			WindowSize:      cfg.WindowMS,
			Origin:          0,
			Row:             cfg.Row,
			Seed:            seed,
			SplitSeed:       splitSeed,
			InitCol:         cfg.InitCol,
			GlobalMinCMSCol: cfg.MinCol,
			MaxCol:          cfg.MaxCol,
			TargetError:     cfg.TargetError,
			Retain:          cfg.Retain,
			// The heap ranks by the sketch's estimate, which here is how often a
			// value occurred -- exactly the TopKOverTime ranking.
			HeavyHitters: cfg.TopKOverTimeHeavyHitters,
		}
		switch {
		case overTimeSketch == SketchCMS:
			if cfg.InitCol > sm.CM_COL_NO {
				return nil, fmt.Errorf("sketchcache: topk_over_time cms init_col (%d) exceeds %d", cfg.InitCol, sm.CM_COL_NO)
			}
			tc.NumSubSketches = cmsSubSketches
			tc.GlobalMinCMSCol = cfg.InitCol
			tc.MaxCol = cfg.InitCol
			tc.Adapt = fixedCol(cfg.InitCol)
		case cfg.Adapt == "proportional" && cfg.TargetError > 0:
			tc.Adapt = sm.NewProportionalErrController(cfg.TargetError, 0.7, 1.4)
		}
		s, err := sm.NewSelfMendingSketches(tc)
		if err != nil {
			return nil, fmt.Errorf("sketchcache: %w", err)
		}
		c.sketches = s
	}
	if !cfg.TopKDisabled {
		var aligned bool
		switch cfg.TopKController {
		case "", ControllerDefault:
		case ControllerAlignedEWMA:
			aligned = topkSketch != SketchCMS
		default:
			return nil, fmt.Errorf("sketchcache: topk controller must be %s or %s, got %q",
				ControllerDefault, ControllerAlignedEWMA, cfg.TopKController)
		}
		if cfg.TopKSubSketches < 0 || cfg.TopKSubSketches == 1 || cfg.TopKSubSketches > 64 {
			return nil, fmt.Errorf("sketchcache: topk sub_sketches (%d) must be 0 (default 2) or 2..64", cfg.TopKSubSketches)
		}
		if cfg.TopKThreshold < 0 || (cfg.TopKThreshold > 0 && cfg.TopKHeavyHitters > 0) {
			return nil, fmt.Errorf("sketchcache: topk threshold_min (%g) must be >= 0 and excludes heavy_hitters", cfg.TopKThreshold)
		}
		if cfg.TopKControllerMinCols < 0 || (cfg.TopKControllerMinCols > 0 && !aligned) {
			return nil, fmt.Errorf("sketchcache: topk controller_min_cols (%d) needs an aligned controller", cfg.TopKControllerMinCols)
		}
		if cfg.TopKControllerShrinkHold < 0 || (cfg.TopKControllerShrinkHold > 0 && !aligned) {
			return nil, fmt.Errorf("sketchcache: topk controller_shrink_hold (%d) needs an aligned controller", cfg.TopKControllerShrinkHold)
		}
		if g := cfg.TopKControllerGrowCap; g < 0 || (g > 0 && g <= 1) || (g > 0 && !aligned) {
			return nil, fmt.Errorf("sketchcache: topk controller_grow_cap (%g) must be 0 or > 1, with an aligned controller", g)
		}
		if j := cfg.TopKControllerJump; j < 0 || (j > 0 && j <= 1) || (j > 0 && !aligned) {
			return nil, fmt.Errorf("sketchcache: topk controller_jump (%g) must be 0 or > 1, with an aligned controller", j)
		}
		if e := cfg.TopKControllerJumpExp; e < 0 || e > 1 || (e > 0 && cfg.TopKControllerJump == 0) {
			return nil, fmt.Errorf("sketchcache: topk controller_jump_exp (%g) must be 0 or in (0, 1], with controller_jump", e)
		}
		if p := cfg.TopKControllerPolicy; p != "" && (!aligned || (p != PolicyProportional && p != PolicyConstant) ||
			cfg.TopKControllerShrinkHold > 1 || cfg.TopKControllerGrowCap > 0 || cfg.TopKControllerJump > 0) {
			return nil, fmt.Errorf("sketchcache: topk controller_policy %q must be %q or %q, with an aligned controller and no hold, grow cap or jump", p, PolicyProportional, PolicyConstant)
		}
		if cfg.TopKControllerFreeShrink && (!aligned || cfg.TopKControllerPolicy != "") {
			return nil, fmt.Errorf("sketchcache: topk controller_free_shrink needs an aligned controller and no controller_policy")
		}
		rollup, err := parseHHMetric(cfg.TopKRollup)
		if err != nil {
			return nil, err
		}
		c.topk, err = newTopkIndex(topkConfig{
			Rollup:             rollup,
			WindowMS:           cfg.WindowMS,
			Retain:             cfg.Retain,
			Row:                cfg.Row,
			InitCol:            cfg.TopKInitCol,
			MinCol:             cfg.TopKMinCol,
			MaxCol:             cfg.TopKMaxCol,
			TargetError:        cfg.TargetError,
			Adapt:              cfg.Adapt,
			Seed:               seed,
			SplitSeed:          splitSeed,
			GroupBy:            cfg.TopKGroupBy,
			HeavyHitters:       cfg.TopKHeavyHitters,
			HeavyHittersRanges: cfg.TopKHeavyHittersRanges,
			FixedCMS:           topkSketch == SketchCMS,
			AlignedEWMA:        aligned,
			SubSketches:        cfg.TopKSubSketches, Threshold: cfg.TopKThreshold,
			ControllerMinCols:    cfg.TopKControllerMinCols,
			ControllerShrinkHold: cfg.TopKControllerShrinkHold, ControllerGrowCap: cfg.TopKControllerGrowCap,
			ControllerJump: cfg.TopKControllerJump, ControllerJumpExp: cfg.TopKControllerJumpExp,
			ControllerPolicy: cfg.TopKControllerPolicy, ControllerFreeShrink: cfg.TopKControllerFreeShrink,
		})
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

// NumSeries reports how many series the per-series layer currently holds
// (0 when it is not configured).
func (c *Cache) NumSeries() uint64 {
	if c.sketches == nil {
		return 0
	}
	return c.sketches.NumSeries()
}

// InsertOrCreate writes one sample into each configured layer,
// auto-registering lset's series on first sight. Safe for concurrent calls,
// including concurrent calls for different series racing each other on first
// sight (self-mending's SelfMendingSketches double-checks under a per-stripe
// lock); concurrent calls for the *same* series serialize on that series' own
// lock.
//
// The two layers (topk, sketches) are independently locked structures, not
// one transaction, so a call can still fail partway through. topk goes
// first: its insert is the one more likely to fail (a misconfigured
// grouping, an adaptation error), and going first means that failure leaves
// the per-series sketch untouched -- a caller that drops the sample on
// error, or retries it, does not desync or double-count it. The residual
// gap: if SketchInsertOrCreate itself errors (rare -- see its own doc), topk
// has already recorded the sample while the sketch has not. The two layers
// answer different queries and each gates on its own window coverage, so
// that gap never mixes their state in one answer.
func (c *Cache) InsertOrCreate(lset labels.Labels, t int64, v float64) error {
	// Mirror the sample into the metric's shared sketch, keyed by the metric's
	// configured grouping, so TopK can rank groups without per-series
	// per-window state. Series without a metric name have no bucket to share.
	if c.topk != nil {
		if name := lset.Get(labels.MetricName); name != "" {
			if err := c.topk.insert(name, lset, t, v); err != nil {
				return err
			}
		}
	}
	if c.sketches == nil {
		return nil
	}
	if v == 0 {
		v = 0 // fold -0.0 onto +0.0: the sketch keys by formatted value, and PromQL treats them as one
	}
	return c.sketches.SketchInsertOrCreate(lset, cacheTime(t), v)
}

// Sample is one float sample of series Labels, for InsertBatch.
type Sample struct {
	Labels labels.Labels
	T      int64
	V      float64
}

// InsertBatch writes samples as InsertOrCreate would one by one, with the
// same per-sample ordering of the two layers (a sample the topk layer fails
// to insert is not inserted into the per-series layer), but takes each
// metric's shared-sketch lock once per run of consecutive samples of that
// metric instead of once per sample. A remote-write request is one batch.
//
// It inserts every sample it can, and returns how many failed and the first
// error.
func (c *Cache) InsertBatch(samples []Sample) (failed int, firstErr error) {
	fail := func(err error) {
		if failed == 0 {
			firstErr = err
		}
		failed++
	}
	var topkFailed []bool // indexed like samples; nil while none failed
	if c.topk != nil {
		c.topk.insertBatch(samples, func(idx int, err error) {
			if topkFailed == nil {
				topkFailed = make([]bool, len(samples))
			}
			topkFailed[idx] = true
			fail(err)
		})
	}
	if c.sketches == nil {
		return failed, firstErr
	}
	for idx, s := range samples {
		if topkFailed != nil && topkFailed[idx] {
			continue
		}
		v := s.V
		if v == 0 {
			v = 0 // fold -0.0 onto +0.0, as InsertOrCreate does
		}
		if err := c.sketches.SketchInsertOrCreate(s.Labels, cacheTime(s.T), v); err != nil {
			fail(err)
		}
	}
	return failed, firstErr
}

// LookUp reports whether lset's retained per-series windows fully cover
// [mint, maxt]; always false when the per-series layer is not configured.
// mint and maxt are in cache time (see cacheTime): for a PromQL/MetricsQL
// range vector (t-rangeMS, t], pass mint=t-rangeMS, maxt=t-1.
func (c *Cache) LookUp(lset labels.Labels, mint, maxt int64) bool {
	return c.sketches != nil && c.sketches.LookUp(lset, mint, maxt)
}
