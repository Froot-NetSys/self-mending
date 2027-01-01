package sketchcache

import (
	"fmt"
	"os"
	"time"

	yaml "go.yaml.in/yaml/v2"
)

// FileConfig is Config's on-disk YAML shape, matching self-mending's
// TumblingConfig field for field. A patched engine binary loads one of these
// at startup to build its Cache; see cmd/prometheus/main.go's
// --sketch-cache.config-file
// flag.
type FileConfig struct {
	Window      time.Duration `yaml:"window"`
	Retain      int           `yaml:"retain"`
	Row         int           `yaml:"row"`
	InitCol     int           `yaml:"init_col"`
	MinCol      int           `yaml:"min_col"`
	MaxCol      int           `yaml:"max_col"`
	TargetError float64       `yaml:"target_error"`
	Adapt       string        `yaml:"adapt"`

	// TopK configures the shared per-metric sketches backing
	// topk(k, sum by (...) (...)).
	TopK TopKFileConfig `yaml:"topk"`
	// TopKOverTime configures the per-series sketches backing
	// topk_over_time(k, m[W]); they are built only when HeavyHitters > 0.
	// The top-level row/init_col/min_col/max_col/target_error/adapt size them.
	TopKOverTime TopKOverTimeFileConfig `yaml:"topk_over_time"`
}

// TopKFileConfig is TopKQuery-answering config's on-disk YAML shape.
type TopKFileConfig struct {
	Disabled     bool                `yaml:"disabled"`
	InitCol      int                 `yaml:"init_col"`
	MinCol       int                 `yaml:"min_col"`
	MaxCol       int                 `yaml:"max_col"`
	Rollup       string              `yaml:"rollup"`
	GroupBy      map[string][]string `yaml:"group_by"`
	HeavyHitters int                 `yaml:"heavy_hitters"`
	// HeavyHittersRanges lets the heaps answer multi-window ranges (see
	// Config.TopKHeavyHittersRanges).
	HeavyHittersRanges bool `yaml:"heavy_hitters_ranges"`
	// Sketch is "self_mending" (default) or "cms": a plain Count-Min sketch
	// fixed at init_col; min_col/max_col/target_error/adapt are then ignored.
	Sketch string `yaml:"sketch"`
	// Controller picks the self-mending width controller: "default" (or
	// empty) or "aligned_ewma" (see Config.TopKController).
	Controller string `yaml:"controller"`
	// ControllerMinCols floors the aligned controller's total width (see
	// Config.TopKControllerMinCols).
	ControllerMinCols int `yaml:"controller_min_cols"`
	// ControllerShrinkHold and ControllerGrowCap damp the aligned
	// controller (see Config.TopKControllerShrinkHold and
	// Config.TopKControllerGrowCap).
	ControllerShrinkHold int     `yaml:"controller_shrink_hold"`
	ControllerGrowCap    float64 `yaml:"controller_grow_cap"`
	// ControllerJump and ControllerJumpExp: see Config.TopKControllerJump
	// and TopKControllerJumpExp.
	ControllerJump    float64 `yaml:"controller_jump"`
	ControllerJumpExp float64 `yaml:"controller_jump_exp"`
	// ControllerPolicy and ControllerFreeShrink: see Config.TopKControllerPolicy
	// and TopKControllerFreeShrink.
	ControllerPolicy     string `yaml:"controller_policy"`
	ControllerFreeShrink bool   `yaml:"controller_free_shrink"`
	// SubSketches and ThresholdMin: see Config.TopKSubSketches and
	// Config.TopKThreshold.
	SubSketches  int     `yaml:"sub_sketches"`
	ThresholdMin float64 `yaml:"threshold_min"`
}

// TopKOverTimeFileConfig is TopKOverTime-answering config's on-disk YAML shape.
type TopKOverTimeFileConfig struct {
	HeavyHitters int `yaml:"heavy_hitters"`
	// Sketch is "self_mending" (default) or "cms": a plain Count-Min sketch
	// fixed at the top-level init_col; min_col/max_col/target_error/adapt
	// are then ignored.
	Sketch string `yaml:"sketch"`
}

// Config converts fc to the Config New expects.
func (fc FileConfig) Config() Config {
	return Config{
		WindowMS:    fc.Window.Milliseconds(),
		Retain:      fc.Retain,
		Row:         fc.Row,
		InitCol:     fc.InitCol,
		MinCol:      fc.MinCol,
		MaxCol:      fc.MaxCol,
		TargetError: fc.TargetError,
		Adapt:       fc.Adapt,

		TopKDisabled:             fc.TopK.Disabled,
		TopKInitCol:              fc.TopK.InitCol,
		TopKMinCol:               fc.TopK.MinCol,
		TopKMaxCol:               fc.TopK.MaxCol,
		TopKRollup:               fc.TopK.Rollup,
		TopKGroupBy:              fc.TopK.GroupBy,
		TopKHeavyHitters:         fc.TopK.HeavyHitters,
		TopKHeavyHittersRanges:   fc.TopK.HeavyHittersRanges,
		TopKSketch:               fc.TopK.Sketch,
		TopKControllerMinCols:    fc.TopK.ControllerMinCols,
		TopKControllerShrinkHold: fc.TopK.ControllerShrinkHold,
		TopKControllerGrowCap:    fc.TopK.ControllerGrowCap,
		TopKControllerJump:       fc.TopK.ControllerJump,
		TopKControllerJumpExp:    fc.TopK.ControllerJumpExp,
		TopKControllerPolicy:     fc.TopK.ControllerPolicy,
		TopKControllerFreeShrink: fc.TopK.ControllerFreeShrink,
		TopKSubSketches:          fc.TopK.SubSketches,
		TopKThreshold:            fc.TopK.ThresholdMin,
		TopKController:           fc.TopK.Controller,

		TopKOverTimeHeavyHitters: fc.TopKOverTime.HeavyHitters,
		TopKOverTimeSketch:       fc.TopKOverTime.Sketch,
	}
}

// LoadYAML reads a Config from a YAML file at path.
func LoadYAML(path string) (Config, error) {
	var fc FileConfig
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("sketchcache: read %s: %w", path, err)
	}
	if err := yaml.UnmarshalStrict(b, &fc); err != nil {
		return Config{}, fmt.Errorf("sketchcache: parse %s: %w", path, err)
	}
	cfg := fc.Config()
	if cfg.WindowMS <= 0 {
		return Config{}, fmt.Errorf("sketchcache: window must be positive")
	}
	return cfg, nil
}
