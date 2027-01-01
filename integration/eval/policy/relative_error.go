package policy

import sm "github.com/froot-netsys/self-mending"

// RelativeErrorController adapts the next window's total width using the
// previous window's mean error normalized by its total sample count. This puts
// Self-MeNDing's native unseen-error signal and TrueErrorPolicy's oracle error
// signal on the same dimensionless target used by the Figure 1 sweep.
type RelativeErrorController struct {
	target    float64
	minFactor float64
	maxFactor float64
}

// NewRelativeErrorController constructs a proportional relative-error
// controller. target must be positive. Non-positive factors use 0.25 and 4.
func NewRelativeErrorController(target, minFactor, maxFactor float64) *RelativeErrorController {
	if target <= 0 {
		panic("relative-error target must be positive")
	}
	if minFactor <= 0 {
		minFactor = 0.25
	}
	if maxFactor <= 0 {
		maxFactor = 4
	}
	return &RelativeErrorController{target: target, minFactor: minFactor, maxFactor: maxFactor}
}

func (c *RelativeErrorController) NextCol(prev sm.WindowStats) int {
	if prev.Samples == 0 {
		return prev.Col
	}
	relativeError := prev.WeightedAvgEWMAUnseenError / float64(prev.Samples)
	factor := relativeError / c.target
	if factor < c.minFactor {
		factor = c.minFactor
	}
	if factor > c.maxFactor {
		factor = c.maxFactor
	}
	return int(float64(prev.Col) * factor)
}
