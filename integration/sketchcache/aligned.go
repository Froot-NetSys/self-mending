package sketchcache

import (
	"fmt"
	"math"

	sm "github.com/froot-netsys/self-mending"
)

// alignedController is self-mending's aligned width controller
// (alignedEWMAErrController in its tumbling_window.go, which the shared
// layer cannot call: it builds its own windows). It picks the next window's
// aligned layout step from the closed window's ScaledAvgEWMA, the
// insertion-weighted EWMA of the unseen error (the mass a key gets from
// collisions), in sample units, against the target. A step is one more row
// doubled in every sub-sketch;
//
// at step s each sub-sketch has row widths (minCol/subSketches) << (s/row),
// the first s%row rows twice that.
//
//   - Above target: grow to the first step with at least error/target times
//     the counters, in one window, capped at row * maxCol counters.
//   - Below 0.8 * target: shrink toward error/(0.8 * target) times the
//     counters, removing at most 40% of them (50% below 0.25 * target), and
//     only one step while the error is at least half the target.
//   - Otherwise: hold.
//
// Two opt-in damping options (both off by default, which keeps the rules
// above unchanged):
//   - shrinkHold H > 1: shrink only once H consecutive closed windows were
//     below 0.8 * target; until then hold. A window at or above 0.8 *
//     target restarts the count.
//   - growCap G > 1: grow to at most G times the counters per window.
//
// One more opt-in option (off by default):
//   - jump J > 1 (fast catch-up): an error above J * target ignores growCap
//     and grows in one window to the first step with at least
//     (error/target)^jumpExp times the counters (jumpExp defaults to 1; an
//     overloaded sketch's error grows faster than its load, so jumpExp < 1
//     trims the overshoot). Below J * target growth stays capped. A load
//     step far beyond the width is then met in one window, while the
//     smaller swings growCap damps keep their bound; J only matters when it
//     is above growCap.
type alignedController struct {
	target    float64
	row       int
	minCol    int // combined global minimum width (GlobalMinCMSCol)
	maxCol    int
	subSketch int
	// floorCols is the smallest total width (combined columns) a next
	// window may get; 0 for none (Config.TopKControllerMinCols).
	floorCols int
	// shrinkHold is how many consecutive windows below 0.8 * target a
	// shrink needs (Config.TopKControllerShrinkHold); 0 or 1 shrinks at
	// the first.
	shrinkHold int
	// growCap bounds one window's growth to growCap times the counters
	// (Config.TopKControllerGrowCap); 0 for no bound.
	growCap float64
	// jump is the error/target ratio above which growth ignores growCap
	// (Config.TopKControllerJump); 0 for never.
	jump float64
	// jumpExp raises error/target to this power for a jump
	// (Config.TopKControllerJumpExp); 0 means 1.
	jumpExp float64
	// policy replaces the rules of next with a plain budget policy
	// (Config.TopKControllerPolicy); "" keeps them.
	policy string
	// freeShrink drops the shrink's per-window limits
	// (Config.TopKControllerFreeShrink).
	freeShrink bool
}

// Budget policies for Config.TopKControllerPolicy. Both act when the error
// is above target or below the shrink band, with no hold and no per-window
// limit, and round the requested counters up to the next layout:
//   - PolicyProportional requests error/target times the counters;
//   - PolicyConstant requests twice the counters above target and half
//     below the shrink band.
const (
	PolicyProportional = "prop"
	PolicyConstant     = "const"
)

// policyNext is next for a set policy.
func (c alignedController) policyNext(step, cells int, observed float64) int {
	var budget float64
	switch {
	case observed > c.target && c.policy == PolicyConstant:
		budget = 2 * float64(cells)
	case observed > c.target:
		budget = float64(cells) * observed / c.target
	case !c.belowShrink(observed):
		return step
	case c.policy == PolicyConstant:
		budget = float64(cells) / 2
	default:
		budget = float64(cells) * observed / c.target
	}
	next := 0
	for next < c.maxStep() && float64(c.alignedCells(next)) < budget && c.alignedCells(next+1) <= c.row*c.maxCol {
		next++
	}
	return next
}

// shrinkBand is the fraction of target below which a window shrinks.
const shrinkBand = 0.8

// belowShrink reports whether observed is in the shrink band (below
// shrinkBand * target), the windows shrinkHold counts.
func (c alignedController) belowShrink(observed float64) bool {
	return observed < c.target*shrinkBand
}

// floorStep is the first step with at least row x floorCols counters (the
// widest valid step if none has), or 0 without a floor.
func (c alignedController) floorStep() int {
	if c.floorCols <= 0 {
		return 0
	}
	for step := 0; step <= c.maxStep(); step++ {
		if c.alignedCells(step) >= c.row*c.floorCols {
			return c.clampStep(step)
		}
	}
	return c.clampStep(c.maxStep())
}

// alignedCells is the combined counter count of step's layout.
func (c alignedController) alignedCells(step int) int {
	level, expanded := step/c.row, step%c.row
	return (c.row + expanded) * (c.minCol << level)
}

// maxStep is the last step whose sub-sketch rows fit the library's width cap.
func (c alignedController) maxStep() int {
	level := 0
	for width := c.minCol / c.subSketch; width <= sm.CM_COL_NO/2; width *= 2 {
		level++
	}
	return level * c.row
}

// stepForCol is the step of the uniform layout with combined width col,
// which must be minCol * 2^k.
func (c alignedController) stepForCol(col int) (int, error) {
	if col < c.minCol || col%c.minCol != 0 || (col/c.minCol)&(col/c.minCol-1) != 0 {
		return 0, fmt.Errorf("sketchcache/topk: aligned init_col (%d) must be min_col (%d) * 2^k", col, c.minCol)
	}
	level := 0
	for r := col / c.minCol; r > 1; r >>= 1 {
		level++
	}
	if step := level * c.row; step <= c.maxStep() {
		return step, nil
	}
	return 0, fmt.Errorf("sketchcache/topk: aligned init_col (%d) exceeds the widest aligned layout", col)
}

// next picks the step after a closing window at step with cells counters,
// samples insertions and measured error observed; belowRun is the number of
// consecutive closed windows, this one included, below the shrink band.
func (c alignedController) next(step, cells int, samples uint64, observed float64, belowRun int) int {
	if samples == 0 {
		return step
	}
	if c.policy != "" {
		return c.policyNext(step, cells, observed)
	}
	desired := float64(cells)
	switch {
	case observed > c.target:
		growth := observed / c.target
		switch {
		case c.jump > 0 && growth > c.jump:
			if c.jumpExp > 0 {
				growth = math.Pow(growth, c.jumpExp)
			}
		case c.growCap > 0:
			growth = math.Min(growth, c.growCap)
		}
		desired *= growth
		next := step
		for cand := step + 1; cand <= c.maxStep(); cand++ {
			n := c.alignedCells(cand)
			if n > c.row*c.maxCol {
				break
			}
			next = cand
			if float64(n) >= desired {
				break
			}
		}
		return next
	case c.belowShrink(observed):
		if belowRun < c.shrinkHold {
			return step
		}
		minFraction := 0.6
		if observed < c.target*0.25 {
			minFraction = 0.5
		}
		floor := desired * observed / (c.target * shrinkBand)
		if !c.freeShrink {
			floor = math.Max(desired*minFraction, floor)
		}
		next := step
		for cand := step - 1; cand >= 0; cand-- {
			if float64(c.alignedCells(cand)) < floor {
				break
			}
			next = cand
			if !c.freeShrink && observed >= c.target*0.5 {
				break
			}
		}
		return next
	default:
		return step
	}
}

// clampStep bounds a step to the valid layouts within row * maxCol
// counters.
func (c alignedController) clampStep(step int) int {
	step = max(0, min(step, c.maxStep()))
	for step > 0 && c.alignedCells(step) > c.row*c.maxCol {
		step--
	}
	return step
}

// observed is the closing window's measured error the controller reads:
// the insertion-weighted EWMA of the unseen error.
func (c alignedController) observed(w *topkWindow) float64 {
	return w.cms.ScaledAvgEWMA()
}
