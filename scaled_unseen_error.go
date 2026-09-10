package self_mending

import "errors"

// ScaledUnseenErrorCountMinSketch adds insertion-weighted aggregation while
// retaining the regular estimator and its raw per-sub-sketch observations.
// A probe measures the target sub-sketch, never the source of the insertion.
// No observation is multiplied by a source/target mass ratio.
//
// For target i with n_i insertions, m_i probes and probe sum S_i, the scaled
// average is sum_i(n_i * S_i/m_i) / sum_i(n_i). Thus the contribution of S_i
// is corrected by n_i/m_i, rather than letting frequently probed targets
// dominate. Weights count update calls, not delta magnitude or distinct keys.
// This reweights the measured errors; it does not establish that observations
// from other keys are representative of every target's own key distribution.
//
// The embedded regular methods retain their original sample-weighted behavior.
// The scaled methods return available=false if any populated target has no
// observations, rather than silently treating missing error as zero.
type ScaledUnseenErrorCountMinSketch struct {
	SelfMendingCountMinSketch
}

func NewScaledUnseenErrorCountMinSketch(row, col, numSubSketches int, seed uint64, splitSeed uint32, globalMinCMSCol int) (ScaledUnseenErrorCountMinSketch, error) {
	if numSubSketches < 2 {
		return ScaledUnseenErrorCountMinSketch{}, errors.New("scaled unseen error requires at least two sub-sketches")
	}
	s, err := NewSelfMeasuringCountMinSketchWithSubSketches(row, col, numSubSketches, seed, splitSeed, globalMinCMSCol)
	return ScaledUnseenErrorCountMinSketch{s}, err
}

// ScaledAvgUnseenError weights each target's regular mean by its insertions.
func (s ScaledUnseenErrorCountMinSketch) ScaledAvgUnseenError() (value float64, available bool) {
	return s.scaledUnseenError(false)
}

// ScaledEWMAUnseenError weights each target's existing EWMA by its insertions.
// It is an aggregate of per-target EWMAs, not a chronological global EWMA.
func (s ScaledUnseenErrorCountMinSketch) ScaledEWMAUnseenError() (value float64, available bool) {
	return s.scaledUnseenError(true)
}

func (s ScaledUnseenErrorCountMinSketch) scaledUnseenError(ewma bool) (float64, bool) {
	means := make([]float64, len(s.insertedElements))
	for i := range means {
		means[i] = s.AvgUnseenError(i)
		if ewma {
			means[i] = s.EWMAUnseenError(i)
		}
	}
	return insertionWeightedUnseenError(
		s.insertedElements, s.unseenSamples, means,
	)
}

// ScaledAvgUnseenError returns the insertion-count-weighted aggregate for any
// regular multi-sub-sketch probe policy, including cyclic-next and
// random-other.
func (s SelfMendingCountMinSketch) ScaledAvgUnseenError() (float64, bool) {
	means := make([]float64, len(s.insertedElements))
	for i := range means {
		means[i] = s.AvgUnseenError(i)
	}
	return insertionWeightedUnseenError(
		s.insertedElements, s.unseenSamples, means,
	)
}

// ScaledAvgUnseenError returns the insertion-count-weighted aggregate for the
// paired and interleaved multi-sub-sketch implementations.
func (s *groupedSelfMendingCountMinSketch) ScaledAvgUnseenError() (float64, bool) {
	means := make([]float64, len(s.insertedElements))
	for i := range means {
		if s.unseenSamples[i] != 0 {
			means[i] = s.unseenSum[i] / float64(s.unseenSamples[i])
		}
	}
	return insertionWeightedUnseenError(
		s.insertedElements, s.unseenSamples, means,
	)
}

func insertionWeightedUnseenError(insertions, samples []uint64, means []float64) (float64, bool) {
	var weightedSum float64
	var total uint64
	for i, count := range insertions {
		if count == 0 {
			continue
		}
		if samples[i] == 0 {
			return 0, false
		}
		weightedSum += float64(count) * means[i]
		total += count
	}
	if total == 0 {
		return 0, false
	}
	return weightedSum / float64(total), true
}

func (s ScaledUnseenErrorCountMinSketch) Clone() (ScaledUnseenErrorCountMinSketch, error) {
	clone, err := s.SelfMendingCountMinSketch.Clone()
	return ScaledUnseenErrorCountMinSketch{clone}, err
}

// MergeScaledUnseenError preserves the regular merge's observation summaries.
// As with regular Merge, EWMAs are combined by sample count, not replayed in
// chronological order. The scaled aggregate then uses merged insertion counts.
func MergeScaledUnseenError(sketches []ScaledUnseenErrorCountMinSketch) (ScaledUnseenErrorCountMinSketch, error) {
	base := make([]SelfMendingCountMinSketch, len(sketches))
	for i := range sketches {
		base[i] = sketches[i].SelfMendingCountMinSketch
	}
	merged, err := Merge(base)
	return ScaledUnseenErrorCountMinSketch{merged}, err
}
