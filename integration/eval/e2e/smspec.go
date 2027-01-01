package e2e

import (
	"fmt"
	"strconv"
	"strings"
)

// ReplayOnce replays the trace once into the fixed widths cols and the
// self-mending runs sms, scoring every window (no search).
func ReplayOnce(c CalibrationConfig, cols []int, sms []SMSpec) (Calibration, error) {
	cal, oracle, ends, err := prepareCalibration(c)
	if err != nil {
		return cal, err
	}
	return cal, cal.replay(c, oracle, ends, cols, sms)
}

// ParseSMSpec parses "controller@target_error".
func ParseSMSpec(s string) (SMSpec, error) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '@' {
			var v float64
			if _, err := fmt.Sscan(s[i+1:], &v); err != nil || v <= 0 {
				return SMSpec{}, fmt.Errorf("bad target_error in %q", s)
			}
			c := s[:i]
			if c == "default" {
				c = ""
			}
			return SMSpec{Controller: c, TargetError: v}, nil
		}
	}
	return SMSpec{}, fmt.Errorf("self-mending run %q is not controller@target_error", s)
}

// ControllerOptions are a self-mending run's aligned-controller options,
// written in an SMSpec as ":name=value" suffixes of the controller, in any
// order: "aligned_ewma:min=2048:hold=6:grow=2@4e5" is aligned_ewma at
// target_error 4e5 with
//   - min: topk.controller_min_cols (a width floor, columns);
//   - hold: topk.controller_shrink_hold (consecutive windows below the
//     shrink band before a shrink);
//   - grow: topk.controller_grow_cap (largest growth factor per window);
//   - jump: topk.controller_jump (error/target ratio above which growth
//     ignores the grow cap);
//   - jumpexp: topk.controller_jump_exp (exponent on error/target for
//     that growth);
//   - policy=prop|const: topk.controller_policy (a plain budget policy
//     instead of the rules above);
//   - freeshrink=1: topk.controller_free_shrink (no per-window shrink
//     limits).
//
// Zero leaves an option off.
type ControllerOptions struct {
	MinCols    int
	ShrinkHold int
	GrowCap    float64
	Jump       float64
	JumpExp    float64
	Policy     string // "" for none
	FreeShrink bool
}

// String is the options as SMSpec suffixes (the ones set).
func (o ControllerOptions) String() string {
	var b strings.Builder
	if o.MinCols > 0 {
		fmt.Fprintf(&b, ":min=%d", o.MinCols)
	}
	if o.ShrinkHold > 0 {
		fmt.Fprintf(&b, ":hold=%d", o.ShrinkHold)
	}
	if o.GrowCap > 0 {
		b.WriteString(":grow=" + strconv.FormatFloat(o.GrowCap, 'g', -1, 64))
	}
	for _, f := range []struct {
		name  string
		value float64
	}{{"jump", o.Jump}, {"jumpexp", o.JumpExp}} {
		if f.value > 0 {
			b.WriteString(":" + f.name + "=" + strconv.FormatFloat(f.value, 'g', -1, 64))
		}
	}
	if o.Policy != "" {
		b.WriteString(":policy=" + o.Policy)
	}
	if o.FreeShrink {
		b.WriteString(":freeshrink=1")
	}
	return b.String()
}

// ParseController splits "controller[:name=value...]" into the controller
// and its options (see ControllerOptions).
func ParseController(controller string) (base string, opts ControllerOptions, err error) {
	parts := strings.Split(controller, ":")
	for _, p := range parts[1:] {
		name, value, ok := strings.Cut(p, "=")
		if !ok {
			return "", ControllerOptions{}, fmt.Errorf("controller option %q in %q is not name=value", p, controller)
		}
		switch name {
		case "min", "hold":
			n, perr := strconv.Atoi(value)
			if perr != nil || n <= 0 {
				return "", ControllerOptions{}, fmt.Errorf("controller option %q in %q needs a positive integer", p, controller)
			}
			if name == "min" {
				opts.MinCols = n
			} else {
				opts.ShrinkHold = n
			}
		case "grow":
			g, perr := strconv.ParseFloat(value, 64)
			if perr != nil || g <= 1 {
				return "", ControllerOptions{}, fmt.Errorf("controller option %q in %q needs a factor > 1", p, controller)
			}
			opts.GrowCap = g
		case "jump", "jumpexp":
			v, perr := strconv.ParseFloat(value, 64)
			if perr != nil || v <= 0 {
				return "", ControllerOptions{}, fmt.Errorf("controller option %q in %q needs a positive number", p, controller)
			}
			if name == "jump" {
				opts.Jump = v
			} else {
				opts.JumpExp = v
			}
		case "policy":
			if value != "prop" && value != "const" {
				return "", ControllerOptions{}, fmt.Errorf("controller option %q in %q must be policy=prop or policy=const", p, controller)
			}
			opts.Policy = value
		case "freeshrink":
			if value != "1" {
				return "", ControllerOptions{}, fmt.Errorf("controller option %q in %q must be freeshrink=1", p, controller)
			}
			opts.FreeShrink = true
		default:
			return "", ControllerOptions{}, fmt.Errorf("unknown controller option %q in %q (min, hold, grow, jump, jumpexp, policy or freeshrink)", name, controller)
		}
	}
	return parts[0], opts, nil
}
