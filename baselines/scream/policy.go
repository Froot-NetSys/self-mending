package scream

// WindowPolicyConfig configures one series' independent next-window sizing
// policy. A separate WindowPolicy must be constructed for every series.
type WindowPolicyConfig struct {
	MinWidth     int
	MaxWidth     int
	AccuracyLow  float64
	AccuracyHigh float64
	InitialStep  int
}

// WindowPolicy adapts one series' sketch width from the SCREAM precision
// estimate of its just-closed window. It keeps no global capacity and never
// exchanges resources with another series.
type WindowPolicy struct {
	cfg WindowPolicyConfig

	increaseStep int
	decreaseStep int
	wasPoor      bool
	wasRich      bool
	initialized  bool
}

// NewWindowPolicy constructs the stateful policy for one series. Invalid
// configuration panics so configuration errors are caught at setup time.
func NewWindowPolicy(cfg WindowPolicyConfig) *WindowPolicy {
	if cfg.MinWidth <= 0 || cfg.MaxWidth < cfg.MinWidth {
		panic("scream: MinWidth must be positive and no greater than MaxWidth")
	}
	if cfg.AccuracyLow < 0 || cfg.AccuracyHigh > 1 || cfg.AccuracyLow > cfg.AccuracyHigh {
		panic("scream: accuracy thresholds must satisfy 0 <= low <= high <= 1")
	}
	if cfg.InitialStep <= 0 {
		cfg.InitialStep = cfg.MinWidth
	}
	return &WindowPolicy{
		cfg:          cfg,
		increaseStep: cfg.InitialStep,
		decreaseStep: cfg.InitialStep,
	}
}

// NextWidth returns the width for this series' next tumbling window. Repeated
// poor/rich windows grow the corresponding step multiplicatively; crossing
// to the other side halves that direction's step to damp oscillation. A
// middle-band observation holds both the width and controller state.
func (p *WindowPolicy) NextWidth(currentWidth int, estimatedAccuracy float64) int {
	currentWidth = clampWidth(currentWidth, p.cfg.MinWidth, p.cfg.MaxWidth)
	poor := estimatedAccuracy < p.cfg.AccuracyLow
	rich := estimatedAccuracy > p.cfg.AccuracyHigh

	if !poor && !rich {
		return currentWidth
	}
	if p.initialized {
		switch {
		case poor && p.wasPoor:
			p.increaseStep = saturatingDouble(p.increaseStep, p.cfg.MaxWidth)
		case rich && p.wasRich:
			p.decreaseStep = saturatingDouble(p.decreaseStep, p.cfg.MaxWidth)
		case poor:
			p.increaseStep = max(1, p.increaseStep/2)
		case rich:
			p.decreaseStep = max(1, p.decreaseStep/2)
		}
	}
	p.initialized = true
	p.wasPoor, p.wasRich = poor, rich

	if poor {
		return clampWidth(currentWidth+p.increaseStep, p.cfg.MinWidth, p.cfg.MaxWidth)
	}
	return clampWidth(currentWidth-p.decreaseStep, p.cfg.MinWidth, p.cfg.MaxWidth)
}

func clampWidth(width, minWidth, maxWidth int) int {
	if width < minWidth {
		return minWidth
	}
	if width > maxWidth {
		return maxWidth
	}
	return width
}

func saturatingDouble(value, limit int) int {
	if value >= limit-value {
		return limit
	}
	return value * 2
}
