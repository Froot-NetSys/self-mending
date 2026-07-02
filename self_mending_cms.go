package self_mending

import (
	"errors"
)

const (
	cms1 = 0
	cms2 = 1

	EWMAUnseenAlpha = 0.01
)

type SelfMendingCountMinSketch struct {
	row       int
	subCol    int
	splitSeed uint32

	cm []CountMinSketch

	unseenSum     []float64
	unseenSamples []uint64
	EWMAUnseenAvg []float64
}

func NewSelfMeasuringCountMinSketch(
	row int,
	col int,
	seed1 []uint32,
	splitSeed uint32,
	global_min_cms_col int) (SelfMendingCountMinSketch, error) {
	return NewSelfMeasuringCountMinSketchWithSubSketches(row, col, 2, seed1, splitSeed, global_min_cms_col)
}

func NewSelfMeasuringCountMinSketchWithSubSketches(
	row int,
	col int,
	numSubSketches int,
	seed1 []uint32,
	splitSeed uint32,
	global_min_cms_col int) (SelfMendingCountMinSketch, error) {
	if row <= 0 || col <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: row and col should be positive")
	}
	if numSubSketches <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: numSubSketches should be positive")
	}
	if col%numSubSketches != 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: col should be divisible by numSubSketches")
	}
	// Each sub-sketch gets global_min_cms_col/numSubSketches as its segment size, so
	// the value must be positive and divide evenly — otherwise integer truncation
	// would silently give the sub-sketches a different routing granularity (or zero,
	// which then panics inside NewCountMinSketch).
	if global_min_cms_col <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: global_min_cms_col should be positive")
	}
	if global_min_cms_col%numSubSketches != 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: global_min_cms_col should be divisible by numSubSketches")
	}

	subCol := col / numSubSketches
	if subCol <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: col/numSubSketches should be positive")
	}

	effectiveRow := row
	if effectiveRow > CM_ROW_NO {
		effectiveRow = CM_ROW_NO
	}
	if len(seed1) < effectiveRow {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: not enough row hash seeds")
	}

	cms := make([]CountMinSketch, numSubSketches)
	for i := 0; i < numSubSketches; i++ {
		cm, err := NewCountMinSketch(row, subCol, seed1, global_min_cms_col/numSubSketches)
		if err != nil {
			for j := 0; j < i; j++ {
				_ = cms[j].FreeCountSketch()
			}
			return SelfMendingCountMinSketch{}, err
		}
		cms[i] = cm
	}

	return SelfMendingCountMinSketch{
		row:           cms[0].Row(),
		subCol:        cms[0].Col(),
		splitSeed:     splitSeed,
		cm:            cms,
		unseenSum:     make([]float64, numSubSketches),
		unseenSamples: make([]uint64, numSubSketches),
		EWMAUnseenAvg: make([]float64, numSubSketches),
	}, nil
}

func (s SelfMendingCountMinSketch) Row() int { return s.row }

func (s SelfMendingCountMinSketch) SubSketchCol() int { return s.subCol }

func (s SelfMendingCountMinSketch) NumSubSketches() int {
	return len(s.cm)
}

// MinTime and MaxTime report the [MinTime, MaxTime) span this sketch covers,
// stamped via SetTimeRange (all sub-sketches share the same span). A sketch
// whose span was never stamped reports 0/0.
func (s SelfMendingCountMinSketch) MinTime() int64 {
	if len(s.cm) == 0 {
		return 0
	}
	return s.cm[0].MinTime()
}

func (s SelfMendingCountMinSketch) MaxTime() int64 {
	if len(s.cm) == 0 {
		return 0
	}
	return s.cm[0].MaxTime()
}

// SetTimeRange stamps the covering [minTime, maxTime) span onto every
// sub-sketch, so Merge can reconcile the span across a set of sketches.
func (s *SelfMendingCountMinSketch) SetTimeRange(minTime, maxTime int64) {
	for i := range s.cm {
		s.cm[i].SetTimeRange(minTime, maxTime)
	}
}

// splitFromHash routes a key to a sub-sketch from the same base hash used for
// the row columns. It remixes the hash (folding in splitSeed) so the routing is
// decorrelated from the column derivation (which uses the low/high 32 bits of
// the base hash directly), keeping the unseen-error cross-estimate unbiased.
func (s SelfMendingCountMinSketch) splitFromHash(h uint64) int {
	m := (h ^ (uint64(s.splitSeed) * goldenRatio64)) * 0xD6E8FEB86659FD93
	return int((m >> 32) % uint64(len(s.cm)))
}

func (s SelfMendingCountMinSketch) splitIndex(key string) int {
	return s.splitFromHash(s.cm[0].baseHash(key))
}

func (s SelfMendingCountMinSketch) nextSketchIndex(idx int) int {
	return (idx + 1) % len(s.cm)
}

func (s *SelfMendingCountMinSketch) SelfMendingCMProcessing(key string, value float64) {
	// Hash the key exactly once; derive the split and every row column from it.
	h := s.cm[0].baseHash(key)
	idx := s.splitFromHash(h)
	next := s.nextSketchIndex(idx)

	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	// All sub-sketches share the seed and width, so these columns are valid for
	// both cm[idx] (where we insert) and cm[next] (which we probe for the unseen
	// error) without rehashing.
	s.cm[idx].positionFromBase(h, pos)
	s.cm[idx].cmProcessingAtPositions(pos, value)

	// Probe the sibling sub-sketch (which has not seen this key) for the phantom
	// value mass at these positions: the self-measured unseen error, in value-mass
	// units (+value per insertion) to match the eps*||a||_1 error envelope. For a
	// pure count workload every value is 1, so this reduces to the collision count.
	unseenError := s.cm[next].estimateSum(pos)
	s.unseenSum[next] += unseenError
	s.unseenSamples[next]++

	if s.unseenSamples[next] == 1 {
		s.EWMAUnseenAvg[next] = unseenError
	} else {
		s.EWMAUnseenAvg[next] =
			EWMAUnseenAlpha*unseenError + (1-EWMAUnseenAlpha)*s.EWMAUnseenAvg[next]
	}
}

func (s SelfMendingCountMinSketch) EstimateStringCount(key string) float64 {
	// Same single-hash path as insert: one base hash drives both split and columns.
	h := s.cm[0].baseHash(key)
	idx := s.splitFromHash(h)
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.cm[idx].positionFromBase(h, pos)
	return s.cm[idx].estimateCount(pos)
}

func (s SelfMendingCountMinSketch) EstimateStringSum(key string) float64 {
	idx := s.splitIndex(key)
	return s.cm[idx].EstimateStringSum(key)
}

func (s SelfMendingCountMinSketch) EstimateStringSum2(key string) float64 {
	idx := s.splitIndex(key)
	return s.cm[idx].EstimateStringSum2(key)
}

func (s SelfMendingCountMinSketch) EstimateStringCountWithUnseenError(key string) (estimate float64, avgUnseenError float64) {
	idx := s.splitIndex(key)
	return s.cm[idx].EstimateStringCount(key), s.AvgUnseenError(idx)
}

func (s SelfMendingCountMinSketch) validSketchIndex(sketchIndex int) bool {
	return sketchIndex >= 0 && sketchIndex < len(s.cm)
}

func (s SelfMendingCountMinSketch) AvgUnseenError(sketchIndex int) float64 {
	if !s.validSketchIndex(sketchIndex) || s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.unseenSum[sketchIndex] / float64(s.unseenSamples[sketchIndex])
}

func (s SelfMendingCountMinSketch) EWMAUnseenError(sketchIndex int) float64 {
	if !s.validSketchIndex(sketchIndex) || s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.EWMAUnseenAvg[sketchIndex]
}

func (s SelfMendingCountMinSketch) WeightedAvgUnseenError() float64 {
	var weightedSum float64
	var totalSamples uint64

	for i := range s.cm {
		samples := s.unseenSamples[i]
		if samples == 0 {
			continue
		}

		weightedSum += s.AvgUnseenError(i) * float64(samples)
		totalSamples += samples
	}

	if totalSamples == 0 {
		return 0
	}
	return weightedSum / float64(totalSamples)
}

func (s SelfMendingCountMinSketch) WeightedAvgEWMAUnseenError() float64 {
	var weightedSum float64
	var totalSamples uint64

	for i := range s.cm {
		samples := s.unseenSamples[i]
		if samples == 0 {
			continue
		}

		weightedSum += s.EWMAUnseenError(i) * float64(samples)
		totalSamples += samples
	}

	if totalSamples == 0 {
		return 0
	}
	return weightedSum / float64(totalSamples)
}

func (s SelfMendingCountMinSketch) AvgUnseenErrorCMS1() float64 {
	return s.AvgUnseenError(cms1)
}

func (s SelfMendingCountMinSketch) AvgUnseenErrorCMS2() float64 {
	return s.AvgUnseenError(cms2)
}

func (s SelfMendingCountMinSketch) UnseenSamplesCMS1() uint64 {
	return s.unseenSamples[cms1]
}

func (s SelfMendingCountMinSketch) UnseenSamplesCMS2() uint64 {
	return s.unseenSamples[cms2]
}

func (s SelfMendingCountMinSketch) UnseenSamples(sketchIndex int) uint64 {
	if !s.validSketchIndex(sketchIndex) {
		return 0
	}
	return s.unseenSamples[sketchIndex]
}

func (s SelfMendingCountMinSketch) FreeCountSketch() error {
	var firstErr error
	for i := range s.cm {
		if err := s.cm[i].FreeCountSketch(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s SelfMendingCountMinSketch) Clone() (SelfMendingCountMinSketch, error) {
	if s.row <= 0 || s.subCol <= 0 || len(s.cm) == 0 {
		return SelfMendingCountMinSketch{}, errors.New("self_mending: cannot clone uninitialized SelfMendingCountMinSketch")
	}

	if len(s.unseenSum) != len(s.cm) ||
		len(s.unseenSamples) != len(s.cm) ||
		len(s.EWMAUnseenAvg) != len(s.cm) {
		return SelfMendingCountMinSketch{}, errors.New("self_mending: cannot clone malformed SelfMendingCountMinSketch")
	}

	seed1 := seedSliceFromFolded(s.cm[0].seed, s.row)
	globalMinCMSCol := s.cm[0].global_min_col * len(s.cm)
	totalCol := s.subCol * len(s.cm)

	// TODO - This invocation induces an unnecessary allocation (of the underlying sub-sketches)!!!
	clone, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		s.row,
		totalCol,
		len(s.cm),
		seed1,
		s.splitSeed,
		globalMinCMSCol,
	)
	if err != nil {
		return SelfMendingCountMinSketch{}, err
	}

	for i := range s.cm {
		cmClone, err := s.cm[i].Clone()
		if err != nil {
			_ = clone.FreeCountSketch()
			return SelfMendingCountMinSketch{}, err
		}

		_ = clone.cm[i].FreeCountSketch()
		clone.cm[i] = cmClone

		clone.unseenSum[i] = s.unseenSum[i]
		clone.unseenSamples[i] = s.unseenSamples[i]
		clone.EWMAUnseenAvg[i] = s.EWMAUnseenAvg[i]
	}

	return clone, nil
}

func (s *SelfMendingCountMinSketch) Expand(additionalSizeToSubSketch int) error {
	if additionalSizeToSubSketch < 0 {
		return errors.New("self_mending: Expand additionalSizeToSubSketch should be non-negative")
	}
	if additionalSizeToSubSketch == 0 {
		return nil
	}

	for i := range s.cm {
		if err := s.cm[i].Expand(additionalSizeToSubSketch); err != nil {
			return err
		}
	}

	s.subCol += additionalSizeToSubSketch
	return nil
}
