package self_mending

import "errors"

// ErrMergeNotImplemented is returned by Merge while the cell-combine step is
// still a stub. The forthcoming merge PR replaces the stub body with the real
// implementation; callers should treat this error as "no merged sketch
// available yet" and degrade gracefully (e.g. fall back to per-window
// aggregation for count/sum answers, which do not need a merged sketch).
var ErrMergeNotImplemented = errors.New("self_mending: SelfMendingCountMinSketch merge not implemented")

// Merge combines a set of self-mending sketches into a single sketch
// representing their union. The canonical use is merging the per-window
// sketches of one series whose windows fall into a query range, so a query
// wider than a single tumbling window can be answered from one sketch — but
// Merge is deliberately decoupled from the tumbling-window machinery: it
// operates purely on a set of CountMinSketches and can be reused anywhere
// sketches must be combined.
//
// Semantics the real implementation must provide (documented now so the
// call sites and tests can be wired ahead of the combine landing):
//
//   - The count, sum and sum2 regions add cell-wise; the l1/l2 row vectors add;
//     the per-sub-sketch unseen-error accumulators (unseenSum, unseenSamples,
//     EWMAUnseenAvg) recombine so the merged sketch reports a sample-weighted
//     unseen error across the inputs.
//   - All inputs must share the row count, sub-sketch count, seeds and split
//     seed. Widths (col) may differ — the adaptive width controller resizes per
//     window — which is the case the combine must reconcile (rehash the
//     narrower sketches up to the widest common width, or fold wider ones
//     down). That width reconciliation is exactly why the combine is non-trivial
//     and still stubbed.
//
// Until then Merge validates its inputs and handles the trivial cases:
//   - zero sketches      -> error
//   - one sketch         -> returned as-is (a single-window range needs no merge)
//   - incompatible shapes -> error
//   - two or more         -> ErrMergeNotImplemented
func Merge(sketches []SelfMendingCountMinSketch) (SelfMendingCountMinSketch, error) {
	if len(sketches) == 0 {
		return SelfMendingCountMinSketch{}, errors.New("self_mending: Merge needs at least one sketch")
	}

	first := sketches[0]
	for _, s := range sketches[1:] {
		if s.Row() != first.Row() || s.NumSubSketches() != first.NumSubSketches() {
			return SelfMendingCountMinSketch{}, errors.New(
				"self_mending: Merge requires every sketch to share row count and sub-sketch count")
		}
	}

	if len(sketches) == 1 {
		// A range covered by a single window merges trivially: nothing to combine.
		return first, nil
	}

	// TODO(merge PR): combine the count/sum/sum2/l1/l2 cell regions across all
	// sketches (reconciling differing widths) and recombine the unseen-error
	// accumulators, then return the merged sketch.
	return SelfMendingCountMinSketch{}, ErrMergeNotImplemented
}
