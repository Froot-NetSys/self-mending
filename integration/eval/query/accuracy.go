package query

import (
	sm "github.com/froot-netsys/self-mending"
)

// Accuracy is Figure 2's own verification side-report for one sweep point: did
// the queries this figure times actually return correct-ish answers, on the
// workload this figure already uses?
//
// # This is NOT Figure 1, and must never be read as if it were
//
// Figure 1 owns the accuracy-memory tradeoff. It is a real headline result: four
// sizing policies (self-mending's AdaptPolicy, a fixed-sized CMS, a true-error
// controller, SCREAM-inspired sizing), swept across many memory budgets on a
// realistic multi-series trace, scored with FreqError, TopKError, top-k
// precision and top-k recall. That is the measurement that answers "how accurate
// is a sketch of this size".
//
// This is a much narrower, verification-flavoured thing, and it exists for one
// reason: a reader looking at Figure 2's latency numbers should be able to
// confirm that the queries being timed were not returning nonsense. It rides on
// Figure 2's OWN synthetic workload (one Zipf stream per window, 512-column
// sketches, keys taken from the head of the distribution) at Figure 2's own
// single configuration. It sweeps no budget, compares no policy, and reports no
// error metric Figure 1 reports. Its numbers are not comparable to Figure 1's --
// different config, different trace, different question -- and nothing here
// should ever be quoted as an accuracy result.
//
// It is also off by default. See Config.AccuracyCheck for why that matters.
//
// # The two things it reports
//
// TrueTotal / SketchChecksum are the query-accuracy half: the exact ground-truth
// count of the queried keys, replayed from the identical deterministic draws the
// sketches were filled from, against what the sketch actually answered. A
// Count-Min sketch never undershoots, so a baseline's checksum must always land
// at or above TrueTotal; a negative overestimate is a bug, not noise.
//
// UnseenError / UnseenErrorEWMA are self-mending's own self-measured
// collision-noise diagnostic, and involve no ground truth at all. Every
// SelfMendingCMProcessing insert probes the SIBLING sub-sketch -- the one that
// has not seen this key -- at this key's own row positions, and accumulates
// whatever mass is sitting there. That phantom mass is the sketch's live
// estimate of its own noise floor, in the unit of the eps*||a||_1 error
// envelope. Every window sketch a workload builds accumulates it as a side
// effect of being filled, whether or not anything ever reads it.
type Accuracy struct {
	Point

	// TrueTotal is the EXACT number of times the queried keys were drawn across
	// the point's windows, from replaying the same deterministic stream
	// BuildWorkload inserted. It is ground truth, not an estimate.
	TrueTotal float64

	// SketchChecksum is what a merge would answer for the same key set:
	// min_r sum_w cell summed over the queried keys, computed through
	// sm.RangeEstimate, which by construction returns exactly the merged
	// estimate (see runRangeEstimate). It equals the Checksum of
	// virtual-expansion, physical-expansion and range-estimate at this point.
	SketchChecksum float64

	// UnseenError is the mean across the point's windows of each window
	// sketch's WeightedAvgUnseenError() -- the sample-weighted average, over
	// both sub-sketches, of the phantom mass every insert found in its sibling.
	// The mean is taken over exactly the windows the query spans, which is
	// exactly the set of sketches the latency number at this point covers.
	//
	// At a spread width_diff the windows have different widths, so this mixes
	// them deliberately: it is the noise of the range as queried, not of one
	// sketch shape.
	UnseenError float64
	// UnseenErrorEWMA is the same reduction over
	// WeightedAvgEWMAUnseenError(): the exponentially-weighted version, which
	// tracks the recent noise rather than the whole window's average. It is
	// reported alongside because self-mending's own sizing policy reacts to the
	// EWMA, so the two moving apart is informative.
	UnseenErrorEWMA float64
}

// OverestimatePct is how much an estimate exceeds the truth, in percent. A
// Count-Min sketch never undershoots, so this is >= 0 for every baseline at
// every point; anything negative is a real bug to chase, not measurement noise.
//
// It returns 0 for a zero truth rather than dividing by it. That case means no
// queried key was ever drawn, which BuildWorkload's key selection (the head of
// the Zipf distribution) makes impossible in practice, and which the sweep's own
// degenerate-checksum checks would catch first.
func OverestimatePct(estimate, trueTotal float64) float64 {
	if trueTotal == 0 {
		return 0
	}
	return 100 * (estimate - trueTotal) / trueTotal
}

// TrueCounts replays a range's draws and tallies the exact per-key totals,
// without asking a sketch anything.
//
// It goes through WindowValues, the same single generator BuildWorkload fills
// its sketches from and eval/query/backend writes into Prometheus and
// VictoriaMetrics, so "the truth" here is the truth about the very same stream
// both halves of Figure 2 measured -- not an independently regenerated one that
// merely ought to match.
//
// This is only ever called when the accuracy check is enabled; nothing on the
// default path builds it.
func TrueCounts(cfg WorkloadConfig, windows int) map[string]float64 {
	counts := make(map[string]float64, cfg.Domain)
	for _, window := range WindowValues(cfg, windows) {
		for _, v := range window {
			counts[FormatKey(v)]++
		}
	}
	return counts
}

// MeasureAccuracy reports the accuracy side-check for a workload that has
// already been built.
//
// It is a separate pass, deliberately: sweep.go calls it once per point,
// right after BuildWorkload and BEFORE any baseline is timed against the
// workload, and it mutates nothing -- so no part of it can land inside a
// measurement, whichever side of the timed section it runs on. The reads it
// does are also free of the sketches' own bookkeeping -- WeightedAvgUnseenError
// just divides two counters SelfMendingCMProcessing already maintained on
// every insert, flag or no flag. What the flag actually gates is the
// ground-truth replay (a second pass over every draw plus a map) and the
// reporting.
func MeasureAccuracy(cfg WorkloadConfig, p Point, w *Workload) Accuracy {
	a := Accuracy{Point: p}
	if len(w.Sketches) == 0 {
		return a
	}

	truth := TrueCounts(cfg, p.Windows)
	for _, key := range w.Keys {
		a.TrueTotal += truth[key]
		a.SketchChecksum += sm.RangeEstimate(key, w.Sketches)
	}

	for i := range w.Sketches {
		a.UnseenError += w.Sketches[i].WeightedAvgUnseenError()
		a.UnseenErrorEWMA += w.Sketches[i].WeightedAvgEWMAUnseenError()
	}
	n := float64(len(w.Sketches))
	a.UnseenError /= n
	a.UnseenErrorEWMA /= n
	return a
}

// AccuracyFor builds a workload for p, measures it, and releases it again.
//
// This is the entry point for callers with no workload already in hand --
// specifically eval/query/backend, which has no sketches of its own (Prometheus
// and VictoriaMetrics do not run one) and needs the corresponding in-process
// sketch's numbers for the same draws. It is never used by the sweep itself,
// which already holds the workload it is timing.
func AccuracyFor(cfg WorkloadConfig, p Point) (Accuracy, error) {
	w, err := BuildWorkload(cfg, p)
	if err != nil {
		return Accuracy{}, err
	}
	a := MeasureAccuracy(cfg, p, w)
	if err := w.Close(); err != nil {
		return Accuracy{}, err
	}
	return a, nil
}
