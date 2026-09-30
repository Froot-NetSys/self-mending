package self_mending

import (
	"errors"
	"math"
	"sort"
	"time"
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
	if a.n != b.n {
		return errors.New("self_mending: CountMinSketch merge requires matching cell count")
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
	a.totalEWMAUnseenAvg = mergeEWMAUnseenAvg(
		a.totalEWMAUnseenAvg,
		a.totalInsertedElements,
		b.totalEWMAUnseenAvg,
		b.totalInsertedElements,
	)
	a.totalInsertedElements += b.totalInsertedElements

	return nil
}
func Merge(sketches []SelfMendingCountMinSketch) (SelfMendingCountMinSketch, error) {
	return mergeWithLatency(sketches, nil)
}

// MergeWithLatency runs the physical merge with optional end-to-end or
// phase-level timing. Disabled preserves Merge's no-clock-read fast path.
func MergeWithLatency(sketches []SelfMendingCountMinSketch, mode QueryLatencyMode) (SelfMendingCountMinSketch, QueryLatency, error) {
	r := newQueryLatencyRecorder(mode)
	var started time.Time
	if r != nil {
		started = time.Now()
	}
	merged, err := mergeWithLatency(sketches, r)
	return merged, finishQueryLatency(r, started), err
}

func mergeWithLatency(sketches []SelfMendingCountMinSketch, timing *queryLatencyRecorder) (SelfMendingCountMinSketch, error) {
	if len(sketches) == 0 {
		return SelfMendingCountMinSketch{}, errors.New("self_mending: Merge needs at least one sketch")
	}
	for i := 1; i < len(sketches); i++ {
		if err := validateMergeableSelfMendingSketchesIgnoringCol(sketches[0], sketches[i]); err != nil {
			return SelfMendingCountMinSketch{}, err
		}
	}

	clones := make([]SelfMendingCountMinSketch, len(sketches))
	for i := range sketches {
		var clone SelfMendingCountMinSketch
		err := measurePhase(timing, phaseClone, func() error {
			var err error
			clone, err = sketches[i].Clone()
			return err
		})
		if err != nil {
			freeSelfMendingSketchList(clones[:i])
			return SelfMendingCountMinSketch{}, err
		}
		clones[i] = clone
	}

	sort.Slice(clones, func(i, j int) bool {
		if step, aligned := clones[i].alignedStep(); aligned {
			other, _ := clones[j].alignedStep()
			return step > other
		}
		return clones[i].SubSketchCol() > clones[j].SubSketchCol()
	})

	targetSubCol := clones[0].SubSketchCol()
	targetStep, aligned := clones[0].alignedStep()
	for i := range clones {
		if aligned {
			if err := measurePhase(timing, phasePhysicalExpand, func() error {
				return clones[i].expandAlignedToStep(targetStep)
			}); err != nil {
				freeSelfMendingSketchList(clones)
				return SelfMendingCountMinSketch{}, err
			}
			continue
		}
		curSubCol := clones[i].SubSketchCol()
		if curSubCol < targetSubCol {
			if err := measurePhase(timing, phasePhysicalExpand, func() error {
				return clones[i].Expand(targetSubCol - curSubCol)
			}); err != nil {
				freeSelfMendingSketchList(clones)
				return SelfMendingCountMinSketch{}, err
			}
		}
	}

	var merged SelfMendingCountMinSketch
	err := measurePhase(timing, phaseAccumulator, func() error {
		var err error
		merged, err = newEmptySelfMendingCountMinSketchLike(clones[0])
		return err
	})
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
		if err := measurePhase(timing, phaseCounterMerge, func() error {
			return mergeSelfMendingCountMinSketchesSameSize(&merged, clones[i])
		}); err != nil {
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

	step, aligned := src.alignedStep()
	return newSelfMeasuringCountMinSketch(
		src.Row(),
		totalCol,
		numSubSketches,
		src.cm[0].seed,
		src.splitSeed,
		globalMinCMSCol,
		aligned,
		step,
	)
}

func freeSelfMendingSketchList(sketches []SelfMendingCountMinSketch) {
	for i := range sketches {
		_ = sketches[i].FreeCountSketch()
	}
}

func validateMergeableCountMinSketches(a, b CountMinSketch) error {
	if a.aligned != b.aligned || (a.aligned && a.alignedStep != b.alignedStep) {
		return errors.New("self_mending: CountMinSketch merge requires matching hashing scheme and layout")
	}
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

func mergeEWMAUnseenAvg(aAvg float64, aSamples uint64, bAvg float64, bSamples uint64) float64 {
	total := aSamples + bSamples
	if total == 0 {
		return 0
	}
	return (aAvg*float64(aSamples) + bAvg*float64(bSamples)) / float64(total)
}
