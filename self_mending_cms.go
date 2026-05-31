package self_mending

import (
	"errors"

	"github.com/twmb/murmur3"
)

const (
	cms1 = 0
	cms2 = 1
)

type SelfMendingCountMinSketch struct {
	row       int
	subCol    int
	splitSeed uint32

	cm [2]CountMinSketch

	unseenSum     [2]float64
	unseenSamples [2]uint64

	weightedUnseenAvg [2]float64
}

func NewSelfMeasuringCountMinSketch(
	row int,
	col int,
	seed1 []uint32,
	splitSeed uint32,
) (SelfMendingCountMinSketch, error) {
	if row <= 0 || col <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: row and col should be positive")
	}

	if col%2 != 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: col should be even so it can be split between two sketches")
	}

	subCol := col / 2
	if subCol <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: col/2 should be positive")
	}

	effectiveRow := row
	if effectiveRow > CM_ROW_NO {
		effectiveRow = CM_ROW_NO
	}
	if len(seed1) < effectiveRow {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: not enough row hash seeds")
	}

	cm1, err := NewCountMinSketch(row, subCol, seed1)
	if err != nil {
		return SelfMendingCountMinSketch{}, err
	}

	cm2, err := NewCountMinSketch(row, subCol, seed1)
	if err != nil {
		_ = cm1.FreeCountSketch()
		return SelfMendingCountMinSketch{}, err
	}

	s := SelfMendingCountMinSketch{
		row:       cm1.Row(),
		subCol:    cm1.Col(),
		splitSeed: splitSeed,
		cm:        [2]CountMinSketch{cm1, cm2},
	}

	return s, nil
}

func (s SelfMendingCountMinSketch) Row() int { return s.row }

func (s SelfMendingCountMinSketch) SubSketchCol() int { return s.subCol }

func (s SelfMendingCountMinSketch) splitIndex(key string) int {
	// p(x)= 0  means CMS_1, represented internally by index 0.
	if murmur3.SeedStringSum32(s.splitSeed, key)%2 == 0 {
		return cms1
	}
	return cms2
}

func (s *SelfMendingCountMinSketch) SelfMendingCMProcessing(key string, value float64) {
	idx := s.splitIndex(key)
	other := 1 - idx

	// s.cm[idx].CMProcessing(key, value)
	pos := s.cm[idx].CMProcessingWithHashResults(key, value)
	unseenError := s.cm[other].EstimateStringCountWithHashResults(key, pos)
	s.unseenSum[other] += unseenError
	s.unseenSamples[other]++

	const alpha = 0.01
	if s.unseenSamples[other] == 1 {
		s.weightedUnseenAvg[other] = unseenError
	} else {
		s.weightedUnseenAvg[other] =
			alpha*unseenError + (1-alpha)*s.weightedUnseenAvg[other]
	}
}

func (s SelfMendingCountMinSketch) EstimateStringCount(key string) float64 {
	idx := s.splitIndex(key)
	return s.cm[idx].EstimateStringCount(key)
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

func (s SelfMendingCountMinSketch) AvgUnseenError(sketchIndex int) float64 {
	if sketchIndex != cms1 && sketchIndex != cms2 {
		return 0
	}
	if s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.unseenSum[sketchIndex] / float64(s.unseenSamples[sketchIndex])
}

func (s SelfMendingCountMinSketch) WeightedMovingAvgUnseenError(sketchIndex int) float64 {
	if sketchIndex != cms1 && sketchIndex != cms2 {
		return 0
	}
	if s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.weightedUnseenAvg[sketchIndex]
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

func (s SelfMendingCountMinSketch) FreeCountSketch() error {
	err1 := s.cm[cms1].FreeCountSketch()
	err2 := s.cm[cms2].FreeCountSketch()

	if err1 != nil {
		return err1
	}
	return err2
}
