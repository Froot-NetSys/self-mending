package self_mending

import (
	"errors"
	"math"
	"time"
)

func mergeCountMinSketches(a *CountMinSketch, b CountMinSketch) error {
	return mergeCountMinSketchesWithLatency(a, b, nil)
}

func mergeCountMinSketchesWithLatency(a *CountMinSketch, b CountMinSketch, timing *queryLatencyRecorder) error {
	if a == nil {
		return errors.New("self_mending: CountMinSketch merge got nil destination")
	}
	if !a.aligned && a.col < b.col {
		return errors.New("self_mending: CountMinSketch merge requires destination col >= source col")
	}
	if err := validateMergeableCountMinSketchesIgnoringCol(*a, b); err != nil {
		return err
	}
	if a.aligned {
		if a.alignedStep < b.alignedStep {
			return errors.New("self_mending: aligned merge requires destination step >= source step")
		}
		_ = measurePhase(timing, phaseCounterMerge, func() error {
			for row := 0; row < a.row; row++ {
				aBase, aWidth := a.rowLayout(row)
				bBase, bWidth := b.rowLayout(row)
				for col := 0; col < aWidth; col++ {
					aIdx := aBase + col
					bIdx := bBase + col%bWidth
					a.pages[aIdx>>pageShift][aIdx&pageMask] += b.pages[bIdx>>pageShift][bIdx&pageMask]
				}
			}
			return nil
		})
		if b.min_time < a.min_time {
			a.min_time = b.min_time
		}
		if b.max_time > a.max_time {
			a.max_time = b.max_time
		}
		return nil
	}

	var srcForDst []int
	err := measurePhase(timing, phaseVirtualExpand, func() error {
		var err error
		srcForDst, err = b.virtualExpandedColumnSources(a.col)
		return err
	})
	if err != nil {
		return err
	}

	_ = measurePhase(timing, phaseCounterMerge, func() error {
		for row := 0; row < a.row; row++ {
			aBase := row * a.col
			bBase := row * b.col
			for dstCol := 0; dstCol < a.col; dstCol++ {
				srcCol := srcForDst[dstCol]
				aIdx := aBase + dstCol
				bIdx := bBase + srcCol
				a.pages[aIdx>>pageShift][aIdx&pageMask] += b.pages[bIdx>>pageShift][bIdx&pageMask]
			}
		}
		return nil
	})

	if b.min_time < a.min_time {
		a.min_time = b.min_time
	}
	if b.max_time > a.max_time {
		a.max_time = b.max_time
	}

	return nil
}

func mergeSelfMendingCountMinSketches(
	a *SelfMendingCountMinSketch,
	b SelfMendingCountMinSketch,
) error {
	return mergeSelfMendingCountMinSketchesWithLatency(a, b, nil)
}

func mergeSelfMendingCountMinSketchesWithLatency(a *SelfMendingCountMinSketch, b SelfMendingCountMinSketch, timing *queryLatencyRecorder) error {
	if a == nil {
		return errors.New("self_mending: SelfMending merge got nil destination")
	}
	if err := validateMergeableSelfMendingSketchesIgnoringCol(*a, b); err != nil {
		return err
	}

	for i := range a.cm {
		if err := mergeCountMinSketchesWithLatency(&a.cm[i], b.cm[i], timing); err != nil {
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
		// Keep this after the EWMA merge because the calculation above
		// needs the original sample counts.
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

func EfficientMerge(sketches []SelfMendingCountMinSketch) (SelfMendingCountMinSketch, error) {
	return efficientMergeWithLatency(sketches, nil)
}

// EfficientMergeWithLatency runs the virtual-expansion merge with optional
// timing. Phase mode separates virtual mapping from counter addition.
func EfficientMergeWithLatency(sketches []SelfMendingCountMinSketch, mode QueryLatencyMode) (SelfMendingCountMinSketch, QueryLatency, error) {
	r := newQueryLatencyRecorder(mode)
	var started time.Time
	if r != nil {
		started = time.Now()
	}
	merged, err := efficientMergeWithLatency(sketches, r)
	return merged, finishQueryLatency(r, started), err
}

func efficientMergeWithLatency(sketches []SelfMendingCountMinSketch, timing *queryLatencyRecorder) (SelfMendingCountMinSketch, error) {
	if len(sketches) == 0 {
		return SelfMendingCountMinSketch{}, errors.New("self_mending: Merge needs at least one sketch")
	}
	for i := 1; i < len(sketches); i++ {
		if err := validateMergeableSelfMendingSketchesIgnoringCol(sketches[0], sketches[i]); err != nil {
			return SelfMendingCountMinSketch{}, err
		}
	}

	widest := sketches[0]
	for _, s := range sketches[1:] {
		if step, aligned := s.alignedStep(); aligned {
			widestStep, _ := widest.alignedStep()
			if step > widestStep {
				widest = s
			}
		} else if s.SubSketchCol() > widest.SubSketchCol() {
			widest = s
		}
	}

	var merged SelfMendingCountMinSketch
	err := measurePhase(timing, phaseAccumulator, func() error {
		var err error
		merged, err = newEmptySelfMendingCountMinSketchLike(widest)
		return err
	})
	if err != nil {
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

	for _, s := range sketches {
		if err := mergeSelfMendingCountMinSketchesWithLatency(&merged, s, timing); err != nil {
			_ = merged.FreeCountSketch()
			return SelfMendingCountMinSketch{}, err
		}
	}

	return merged, nil
}

func validateMergeableSelfMendingSketchesIgnoringCol(a, b SelfMendingCountMinSketch) error {
	if a.row != b.row {
		return errors.New("self_mending: SelfMending merge requires matching row count")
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
		if err := validateMergeableCountMinSketchesIgnoringCol(a.cm[i], b.cm[i]); err != nil {
			return err
		}
	}

	return nil
}

func validateMergeableCountMinSketchesIgnoringCol(a, b CountMinSketch) error {
	if a.aligned != b.aligned {
		return errors.New("self_mending: CountMinSketch merge requires matching hashing scheme")
	}
	if a.row != b.row {
		return errors.New("self_mending: CountMinSketch merge requires matching row")
	}
	if a.seed != b.seed {
		return errors.New("self_mending: CountMinSketch merge requires matching seed")
	}
	if a.global_min_col != b.global_min_col {
		return errors.New("self_mending: CountMinSketch merge requires matching global_min_col")
	}
	if a.routing_depth != b.routing_depth {
		return errors.New("self_mending: CountMinSketch merge requires matching routing_depth")
	}
	return nil
}
