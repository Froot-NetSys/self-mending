package policy

import (
	sm "github.com/froot-netsys/self-mending"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// TrueErrorPolicy is the "true-error controller" baseline (eval plan Figure
// 1): it replaces self-mending's self-measured unseen-error estimate with
// the ACTUAL error of the window that just closed (computed against the
// trace's ground truth, a capability no real online system has), then
// hands that to the SAME controller Self-MeNDing itself uses to pick the
// next window's width -- isolating exactly one question: how much of Self-
// MeNDing's behavior comes from the controller's own sizing logic, versus
// from how well its self-measured error estimate tracks the true one.
//
// AdaptPolicy.NextCol(prev WindowStats) only receives a stats snapshot, not
// the window (or the manager) it came from, so there is no way for a plain
// AdaptPolicy implementation to reach the just-closed window's own sketch
// to compare it against ground truth. TrueErrorPolicy works around this
// with a two-step construction: build it, then Bind it to the very
// *sm.TumblingWindowManager it will be installed into (RunSelfMending does
// this automatically -- see its own doc). Because Bind happens before any
// Insert call, and NextCol always fires synchronously from inside an
// Insert call on that same manager, the manager is guaranteed non-nil by
// the time NextCol needs it, and querying it back re-enters no lock (this
// package deliberately drives TumblingWindowManager, not the concurrent,
// per-series-mutexed SelfMendingSketches, exactly to keep this safe -- see
// selfmending.go's doc for that choice).
type TrueErrorPolicy struct {
	inner    sm.AdaptPolicy
	series   string
	tr       *trace.Trace
	windowMS int64
	manager  *sm.TumblingWindowManager
}

// NewTrueErrorPolicy returns a TrueErrorPolicy for one series. inner should
// be the same AdaptPolicy (same type, same parameters) used for the plain
// Self-MeNDing baseline in the same evaluation run, so the two are
// comparable head-to-head. It must be Bind'ed before use; RunSelfMending
// does this automatically when it sees a *TrueErrorPolicy in
// SelfMendingConfig.Adapt.
func NewTrueErrorPolicy(inner sm.AdaptPolicy, series string, tr *trace.Trace, windowMS int64) *TrueErrorPolicy {
	return &TrueErrorPolicy{inner: inner, series: series, tr: tr, windowMS: windowMS}
}

// Bind attaches the manager this policy is installed into. See the type's
// own doc for why this two-step construction exists.
func (p *TrueErrorPolicy) Bind(mgr *sm.TumblingWindowManager) { p.manager = mgr }

func (p *TrueErrorPolicy) NextCol(prev sm.WindowStats) int {
	if p.manager == nil || prev.Samples == 0 {
		// No manager bound yet, or an empty window carried no signal
		// either way -- fall through to the inner controller's own
		// "hold width" behavior for that case.
		return p.inner.NextCol(prev)
	}
	start, end := trace.WindowRange(prev.Index, p.windowMS)
	truth := p.tr.TrueCounts(p.series, start, end)
	if len(truth) == 0 {
		return p.inner.NextCol(prev)
	}

	// Actual error: how much the sketch over-estimated each value that
	// truly occurred in this window, averaged -- the ground-truth analog
	// of what WeightedAvgUnseenError only ever estimates. Count-Min never
	// undershoots, so estimate-truth is never negative for a value the
	// window actually saw; clamp anyway rather than trust that invariant
	// blindly across a boundary this package doesn't fully control.
	var sumErr float64
	for v, trueCount := range truth {
		est, ok := p.manager.EstimateAt(p.series, formatValue(v), start)
		if !ok {
			continue
		}
		if diff := est - float64(trueCount); diff > 0 {
			sumErr += diff
		}
	}
	fake := prev
	fake.WeightedAvgUnseenError = sumErr / float64(len(truth))
	fake.WeightedAvgEWMAUnseenError = fake.WeightedAvgUnseenError
	return p.inner.NextCol(fake)
}
