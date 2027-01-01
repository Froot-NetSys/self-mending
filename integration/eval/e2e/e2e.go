// Package e2e runs the end-to-end comparison: the same trace
// samples replayed into one patched-Prometheus process per arm (exact,
// fixed-width Count-Min, self-mending), the threshold heavy-hitter query
// against each, and the answers scored against the in-process oracle.
package e2e

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

// Arm names one patched-Prometheus configuration.
type Arm string

const (
	// ArmExact runs without a sketch cache: the ingest-throughput baseline
	// (by default it runs the preload only; accuracy is scored against the
	// oracle).
	ArmExact Arm = "exact"

	// The evaluated sketch arms answer the threshold heavy-hitter query
	// (P6, `sum by (src_ip) (sum_over_time(m[W])) > theta_W`) from
	// threshold-admitted candidate sets (topk.threshold_min). The fixed-width
	// Count-Min arms differ only in width:
	//   - cms_safe_thr: the smallest width from which every larger
	//     evaluated width meets the error target T (meeting T is not
	//     monotone in the width);
	//   - cms_start_thr: sized to meet T on the trace's first part only,
	//     as an operator would from initial traffic.
	// The self-mending arm runs the aligned_ewma width controller.
	ArmCMSSafeThr  Arm = "cms_safe_thr"
	ArmCMSStartThr Arm = "cms_start_thr"
	ArmSMEWMAThr   Arm = "self_mending_ewma_thr"

	// The top-k heap and registry configurations are not evaluated arms;
	// the offline calibration builds them for top-k queries.
	ArmCMSSafeHeap     Arm = "cms_safe_heap"
	ArmSelfMendingHeap Arm = "self_mending_heap"
	ArmCMS             Arm = "cms"
	ArmSelfMending     Arm = "self_mending"
)

// allArms are the arms e2e runs.
var allArms = []Arm{ArmExact, ArmCMSSafeThr, ArmCMSStartThr, ArmSMEWMAThr}

// FixedCMS reports whether the arm's sketch is the fixed-width Count-Min.
func (a Arm) FixedCMS() bool {
	switch a {
	case ArmCMS, ArmCMSSafeHeap, ArmCMSSafeThr, ArmCMSStartThr:
		return true
	}
	return false
}

// Heap reports whether the arm answers top-k from per-window heaps.
func (a Arm) Heap() bool { return a == ArmCMSSafeHeap || a == ArmSelfMendingHeap }

// Threshold reports whether the arm answers from threshold-admitted
// candidate sets.
func (a Arm) Threshold() bool { return a != ArmExact && strings.HasSuffix(string(a), "_thr") }

// Controller is the self-mending arm's aligned width controller.
func (a Arm) Controller() string {
	if a == ArmSMEWMAThr {
		return "aligned_ewma"
	}
	return ""
}

// ParseArms parses a comma-separated arm list.
func ParseArms(s string) ([]Arm, error) {
	var out []Arm
	seen := map[Arm]bool{}
	for _, f := range strings.Split(s, ",") {
		a := Arm(strings.TrimSpace(f))
		if !slices.Contains(allArms, a) {
			return nil, fmt.Errorf("unknown arm %q (want one of %v)", a, allArms)
		}
		if seen[a] {
			return nil, fmt.Errorf("arm %q listed twice", a)
		}
		seen[a] = true
		out = append(out, a)
	}
	return out, nil
}

// SketchCacheConfig is what the harness varies in a sketch arm's YAML.
type SketchCacheConfig struct {
	Metric      string
	GroupBy     []string
	Window      time.Duration
	Retain      int
	InitCol     int
	TargetError float64
	// HeavyHitters is topk.heavy_hitters, written only for the heap arms,
	// which also get topk.heavy_hitters_ranges so their heaps answer
	// multi-window ranges.
	HeavyHitters int
	// Controller is topk.controller for the self-mending arms (empty leaves
	// the engine default).
	Controller string
	// ControllerMinCols is topk.controller_min_cols for the self-mending
	// arms: a floor on the aligned controller's total width (0: none).
	ControllerMinCols int
	// ControllerShrinkHold and ControllerGrowCap are
	// topk.controller_shrink_hold and topk.controller_grow_cap for the
	// self-mending arms (0: off; see ControllerOptions).
	ControllerShrinkHold int
	ControllerGrowCap    float64
	// ControllerJump and ControllerJumpExp are topk.controller_jump and
	// controller_jump_exp (0: off; see ControllerOptions).
	ControllerJump, ControllerJumpExp float64
	// ControllerPolicy and ControllerFreeShrink are topk.controller_policy and
	// controller_free_shrink (see ControllerOptions).
	ControllerPolicy     string
	ControllerFreeShrink bool
	// SubSketches is topk.sub_sketches for the self-mending arms (0 leaves
	// the engine default).
	SubSketches int
	// Threshold is topk.threshold_min, written for the threshold arms: the
	// per-window admission threshold of the candidate sets.
	Threshold float64
	// MaxCol is topk.max_col for the self-mending arms: their total-width
	// cap (0 leaves the engine default, twice the fixed CMS width cap). Set
	// it to the fixed cap to give both sketches the same largest width.
	MaxCol int
}

// SetController sets Controller and the controller options from a
// self-mending run's controller, "controller[:name=value...]" (see
// ControllerOptions).
func (c *SketchCacheConfig) SetController(controller string) error {
	base, opts, err := ParseController(controller)
	if err != nil {
		return err
	}
	c.Controller, c.ControllerMinCols, c.ControllerShrinkHold, c.ControllerGrowCap = base, opts.MinCols, opts.ShrinkHold, opts.GrowCap
	c.ControllerJump, c.ControllerJumpExp = opts.Jump, opts.JumpExp
	c.ControllerPolicy, c.ControllerFreeShrink = opts.Policy, opts.FreeShrink
	return nil
}

// SketchCacheYAML returns the sketch-cache config for arm, enabling only the
// shared per-group (topk) layer; with no topk_over_time block the per-series
// layer is off. The exact arm has no config: it runs without
// --sketch-cache.config-file.
//
// The cms arm writes `sketch: cms`. The self_mending arm leaves `sketch:` out:
// self-mending is the default sketch, and a binary that predates fixed-CMS
// mode rejects the key (strict YAML), so this keeps exact,self_mending runnable
// on such a binary.
func SketchCacheYAML(arm Arm, c SketchCacheConfig) (string, error) {
	if arm == ArmExact {
		return "", fmt.Errorf("the exact arm has no sketch-cache config")
	}
	if c.Window <= 0 || c.Retain <= 0 || c.InitCol <= 0 || c.Metric == "" || len(c.GroupBy) == 0 {
		return "", fmt.Errorf("sketch-cache config needs a metric, group_by labels and positive window, retain and init_col")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "window: %s\n", c.Window)
	fmt.Fprintf(&b, "retain: %d\n", c.Retain)
	if c.TargetError > 0 {
		fmt.Fprintf(&b, "target_error: %s\n", strconv.FormatFloat(c.TargetError, 'g', -1, 64))
	}
	b.WriteString("topk:\n")
	b.WriteString("  rollup: sum_over_time\n")
	fmt.Fprintf(&b, "  init_col: %d\n", c.InitCol)
	if arm.FixedCMS() {
		b.WriteString("  sketch: cms\n")
	} else if c.Controller != "" {
		fmt.Fprintf(&b, "  controller: %s\n", c.Controller)
		if c.ControllerMinCols > 0 {
			fmt.Fprintf(&b, "  controller_min_cols: %d\n", c.ControllerMinCols)
		}
		if c.ControllerShrinkHold > 0 {
			fmt.Fprintf(&b, "  controller_shrink_hold: %d\n", c.ControllerShrinkHold)
		}
		if c.ControllerGrowCap > 0 {
			fmt.Fprintf(&b, "  controller_grow_cap: %s\n", strconv.FormatFloat(c.ControllerGrowCap, 'g', -1, 64))
		}
		for _, o := range []struct {
			key   string
			value float64
		}{{"controller_jump", c.ControllerJump}, {"controller_jump_exp", c.ControllerJumpExp}} {
			if o.value > 0 {
				fmt.Fprintf(&b, "  %s: %s\n", o.key, strconv.FormatFloat(o.value, 'g', -1, 64))
			}
		}
		if c.ControllerPolicy != "" {
			fmt.Fprintf(&b, "  controller_policy: %s\n", c.ControllerPolicy)
		}
		if c.ControllerFreeShrink {
			b.WriteString("  controller_free_shrink: true\n")
		}
	}
	if !arm.FixedCMS() && c.SubSketches > 0 {
		fmt.Fprintf(&b, "  sub_sketches: %d\n", c.SubSketches)
	}
	if !arm.FixedCMS() && c.MaxCol > 0 {
		fmt.Fprintf(&b, "  max_col: %d\n", c.MaxCol)
	}
	if arm.Threshold() {
		if c.Threshold <= 0 {
			return "", fmt.Errorf("arm %s needs a positive threshold", arm)
		}
		fmt.Fprintf(&b, "  threshold_min: %s\n", strconv.FormatFloat(c.Threshold, 'g', -1, 64))
	}
	if arm.Heap() {
		if c.HeavyHitters <= 0 {
			return "", fmt.Errorf("arm %s needs a positive heavy_hitters", arm)
		}
		fmt.Fprintf(&b, "  heavy_hitters: %d\n", c.HeavyHitters)
		b.WriteString("  heavy_hitters_ranges: true\n")
	}
	b.WriteString("  group_by:\n")
	fmt.Fprintf(&b, "    %s: [%s]\n", c.Metric, strings.Join(c.GroupBy, ", "))
	return b.String(), nil
}

// CacheInfo is the sketch-cache annotation the patched engine adds to a
// response answered from the cache. Present is false when no response info
// matched: the exact arm, an engine fallback, or a binary that does not
// report it yet.
type CacheInfo struct {
	Present            bool
	Layer              string
	UnseenError        string
	Epsilon            string
	ErrorEnvelope      string
	LateSamplesDropped string
}

var cacheInfoRE = regexp.MustCompile(`answered from (?:the )?sketch cache \(([^)]*)\)`)

// ParseCacheInfo finds the sketch-cache annotation among a response's infos,
// e.g. "PromQL info: answered from sketch cache (layer=topk
// unseen_error=0.01 epsilon=0.002 error_envelope=12 late_samples_dropped=0)".
// Values are kept as reported; unknown keys are ignored.
func ParseCacheInfo(infos []string) CacheInfo {
	for _, s := range infos {
		m := cacheInfoRE.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		info := CacheInfo{Present: true}
		for _, f := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ' ' || r == ',' }) {
			k, v, ok := strings.Cut(f, "=")
			if !ok {
				continue
			}
			switch k {
			case "layer":
				info.Layer = v
			case "unseen_error":
				info.UnseenError = v
			case "epsilon":
				info.Epsilon = v
			case "error_envelope":
				info.ErrorEnvelope = v
			case "late_samples_dropped":
				info.LateSamplesDropped = v
			}
		}
		return info
	}
	return CacheInfo{}
}

// Score compares one returned top-k against a reference top-k. Value errors
// are per returned key, against the reference value of that key; a key whose
// reference value is unknown (not in an exact arm's top-k) is not value-scored.
type Score struct {
	Precision, Recall                   float64
	MeanAbsError, MaxAbsError           float64
	MeanRelativeError, MaxRelativeError float64
	// MeanSignedError is the mean of (returned - reference) over the scored
	// keys: the additive overestimate, the quantity the self-mending sketch's
	// unseen error and target_error measure (a Count-Min estimate never
	// undershoots, so it is >= 0 for the sketch arms up to boundary effects).
	MeanSignedError float64
	ScoredKeys      int
}

// ScoreAnswer scores got against the reference set ref. value returns the
// reference value of any key, or false when it is unknown.
func ScoreAnswer(got, ref []pcapanomaly.PrometheusTopK, value func(string) (float64, bool)) Score {
	var s Score
	refSet := make(map[string]bool, len(ref))
	for _, r := range ref {
		refSet[r.SourceIP] = true
	}
	matched := 0
	var abs, rel, signed float64
	relKeys := 0
	for _, g := range got {
		if refSet[g.SourceIP] {
			matched++
		}
		v, ok := value(g.SourceIP)
		if !ok {
			continue
		}
		d := math.Abs(g.Bytes - v)
		s.ScoredKeys++
		abs += d
		signed += g.Bytes - v
		s.MaxAbsError = math.Max(s.MaxAbsError, d)
		if v > 0 {
			r := d / v
			rel += r
			relKeys++
			s.MaxRelativeError = math.Max(s.MaxRelativeError, r)
		}
	}
	if len(got) > 0 {
		s.Precision = float64(matched) / float64(len(got))
	}
	if len(ref) > 0 {
		s.Recall = float64(matched) / float64(len(ref))
	} else if len(got) == 0 {
		s.Precision, s.Recall = 1, 1
	}
	if s.ScoredKeys > 0 {
		s.MeanAbsError = abs / float64(s.ScoredKeys)
		s.MeanSignedError = signed / float64(s.ScoredKeys)
	}
	if relKeys > 0 {
		s.MeanRelativeError = rel / float64(relKeys)
	}
	return s
}

// Percentile returns the nearest-rank q-quantile (0 < q <= 1) of ds.
func Percentile(ds []time.Duration, q float64) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	i := int(math.Ceil(q*float64(len(s)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(s) {
		i = len(s) - 1
	}
	return s[i]
}
