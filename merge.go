package self_mending

import (
	"errors"
	"math"
	"sort"
)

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

	for i := 0; i < a.n; i++ {
		a.pages[i>>pageShift][i&pageMask] += b.pages[i>>pageShift][i&pageMask]
	}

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
		a.relativeUnseenSum[i] += b.relativeUnseenSum[i]
		a.insertedElements[i] += b.insertedElements[i]
		a.EWMAUnseenAvg[i] = mergeEWMAUnseenAvg(
			a.EWMAUnseenAvg[i],
			a.unseenSamples[i],
			b.EWMAUnseenAvg[i],
			b.unseenSamples[i],
		)
		a.unseenSamples[i] += b.unseenSamples[i]
	}
	a.totalInsertedElements += b.totalInsertedElements
	return nil
}
func Merge(sketches []SelfMendingCountMinSketch) (SelfMendingCountMinSketch, error) {
	if len(sketches) == 0 {
		return SelfMendingCountMinSketch{}, errors.New("self_mending: Merge needs at least one sketch")
	}

	clones := make([]SelfMendingCountMinSketch, len(sketches))
	for i := range sketches {
		clone, err := sketches[i].Clone()
		if err != nil {
			freeSelfMendingSketchList(clones[:i])
			return SelfMendingCountMinSketch{}, err
		}
		clones[i] = clone
	}

	sort.Slice(clones, func(i, j int) bool {
		return clones[i].SubSketchCol() > clones[j].SubSketchCol()
	})

	targetSubCol := clones[0].SubSketchCol()
	for i := range clones {
		curSubCol := clones[i].SubSketchCol()
		if curSubCol < targetSubCol {
			if err := clones[i].Expand(targetSubCol - curSubCol); err != nil {
				freeSelfMendingSketchList(clones)
				return SelfMendingCountMinSketch{}, err
			}
		}
	}

	merged, err := newEmptySelfMendingCountMinSketchLike(clones[0])
	if err != nil {
		freeSelfMendingSketchList(clones)
		return SelfMendingCountMinSketch{}, err
	}

	// The accumulator starts empty; seed its per-sub-sketch time bounds with
	// sentinels so the min/max reconciliation in the combine below takes the
	// first input's real bounds. Left at the zero value, min_time == 0 would
	// wrongly win the min against any positive timestamp, pinning the merged
	// range's start to the epoch.
	for i := range merged.cm {
		merged.cm[i].min_time = math.MaxInt64
		merged.cm[i].max_time = math.MinInt64
	}

	for i := range clones {
		if err := mergeSelfMendingCountMinSketchesSameSize(&merged, clones[i]); err != nil {
			_ = merged.FreeCountSketch()
			freeSelfMendingSketchList(clones)
			return SelfMendingCountMinSketch{}, err
		}
	}

	freeSelfMendingSketchList(clones)
	return merged, nil
}

func newEmptySelfMendingCountMinSketchLike(src SelfMendingCountMinSketch) (SelfMendingCountMinSketch, error) {
	numSubSketches := src.NumSubSketches()
	totalCol := src.SubSketchCol() * numSubSketches
	globalMinCMSCol := src.cm[0].global_min_col * numSubSketches

	return NewSelfMeasuringCountMinSketchWithSubSketches(
		src.Row(),
		totalCol,
		numSubSketches,
		src.cm[0].seed,
		src.splitSeed,
		globalMinCMSCol,
	)
}

func freeSelfMendingSketchList(sketches []SelfMendingCountMinSketch) {
	for i := range sketches {
		_ = sketches[i].FreeCountSketch()
	}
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
		len(a.insertedElements) != len(a.cm) ||
		len(a.relativeUnseenSum) != len(a.cm) ||
		len(b.unseenSum) != len(b.cm) ||
		len(b.unseenSamples) != len(b.cm) ||
		len(b.EWMAUnseenAvg) != len(b.cm) ||
		len(b.insertedElements) != len(b.cm) ||
		len(b.relativeUnseenSum) != len(b.cm) {
		return errors.New(
			"self_mending: SelfMending merge got malformed unseen-error state",
		)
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
