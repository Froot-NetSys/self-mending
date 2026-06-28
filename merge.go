package self_mending

import "errors"

// ErrMergeNotImplemented is returned by Merge while the cell-combine step is
// still a stub. The forthcoming merge PR replaces the stub body with the real
// implementation; callers should treat this error as "no merged sketch
// available yet" and degrade gracefully (e.g. fall back to per-window
// aggregation for count/sum answers, which do not need a merged sketch).
var ErrMergeNotImplemented = errors.New("self_mending: SelfMendingCountMinSketch merge not implemented")

// mergeCountMinSketchesSameSize adds b into a in place.
//
// Preconditions:
//   - a and b have already been cloned if immutability is required.
//   - a and b have the same shape and routing configuration.
//   - a and b have the same col.
func mergeCountMinSketchesSameSize(a *CountMinSketch, b CountMinSketch) error {
	if a == nil {
		return errors.New("self_mending: CountMinSketch merge got nil destination")
	}
	if err := validateMergeableCountMinSketches(*a, b); err != nil {
		return err
	}
	if a.col != b.col {
		return errors.New("self_mending: CountMinSketch merge requires matching col")
	}

	for i := 0; i < 3*a.n; i++ {
		a.pages[i>>pageShift][i&pageMask] += b.pages[i>>pageShift][i&pageMask]
	}

	recomputeCountMinSketchNorms(a)

	if b.min_time < a.min_time {
		a.min_time = b.min_time
	}
	if b.max_time > a.max_time {
		a.max_time = b.max_time
	}

	return nil
}

// mergeSelfMendingCountMinSketchesSameSize adds b into a in place.
//
// Preconditions:
//   - a and b have already been cloned if immutability is required.
//   - a and b have the same row count.
//   - a and b have the same sub-sketch count.
//   - matching sub-sketches have the same width and routing configuration.
func mergeSelfMendingCountMinSketchesSameSize(
	a *SelfMendingCountMinSketch,
	b SelfMendingCountMinSketch,
) error {
	if a == nil {
		return errors.New("self_mending: SelfMending merge got nil destination")
	}
	if err := validateMergeableSelfMendingSketches(*a, b); err != nil {
		return err
	}

	for i := range a.cm {
		if err := mergeCountMinSketchesSameSize(&a.cm[i], b.cm[i]); err != nil {
			return err
		}

		a.unseenSum[i] += b.unseenSum[i]
		a.EWMAUnseenAvg[i] = mergeEWMAUnseenAvg(
			a.EWMAUnseenAvg[i],
			a.unseenSamples[i],
			b.EWMAUnseenAvg[i],
			b.unseenSamples[i],
		)
		a.unseenSamples[i] += b.unseenSamples[i]
	}

	return nil
}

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

func validateMergeableCountMinSketches(a, b CountMinSketch) error {
	if a.row != b.row {
		return errors.New("self_mending: CountMinSketch merge requires matching row count")
	}
	if a.col != b.col {
		return errors.New("self_mending: CountMinSketch merge requires matching col count")
	}
	if a.seed != b.seed {
		return errors.New("self_mending: CountMinSketch merge requires matching hash seed")
	}
	if a.global_min_col != b.global_min_col {
		return errors.New("self_mending: CountMinSketch merge requires matching global_min_col")
	}
	if a.routing_depth != b.routing_depth {
		return errors.New("self_mending: CountMinSketch merge requires matching routing_depth")
	}
	return nil
}

func validateMergeableSelfMendingSketches(a, b SelfMendingCountMinSketch) error {
	if a.row != b.row {
		return errors.New("self_mending: SelfMending merge requires matching row count")
	}
	if a.subCol != b.subCol {
		return errors.New("self_mending: SelfMending merge requires matching sub-sketch col")
	}
	if a.splitSeed != b.splitSeed {
		return errors.New("self_mending: SelfMending merge requires matching split seed")
	}
	if len(a.cm) != len(b.cm) {
		return errors.New("self_mending: SelfMending merge requires matching sub-sketch count")
	}
	if len(a.unseenSum) != len(a.cm) ||
		len(a.unseenSamples) != len(a.cm) ||
		len(a.EWMAUnseenAvg) != len(a.cm) ||
		len(b.unseenSum) != len(b.cm) ||
		len(b.unseenSamples) != len(b.cm) ||
		len(b.EWMAUnseenAvg) != len(b.cm) {
		return errors.New("self_mending: SelfMending merge got malformed unseen-error state")
	}

	for i := range a.cm {
		if err := validateMergeableCountMinSketches(a.cm[i], b.cm[i]); err != nil {
			return err
		}
	}

	return nil
}

func recomputeCountMinSketchNorms(s *CountMinSketch) {
	l1Off := 3 * s.n
	l2Off := l1Off + s.row

	for r := 0; r < s.row; r++ {
		rowBase := r * s.col

		var l1 float64
		var l2 float64
		for c := 0; c < s.col; c++ {
			v := s.pages[(rowBase+c)>>pageShift][(rowBase+c)&pageMask]
			l1 += v
			l2 += v * v
		}

		s.pages[(l1Off+r)>>pageShift][(l1Off+r)&pageMask] = l1
		s.pages[(l2Off+r)>>pageShift][(l2Off+r)&pageMask] = l2
	}
}

func mergeEWMAUnseenAvg(aAvg float64, aSamples uint64, bAvg float64, bSamples uint64) float64 {
	total := aSamples + bSamples
	if total == 0 {
		return 0
	}
	return (aAvg*float64(aSamples) + bAvg*float64(bSamples)) / float64(total)
}
