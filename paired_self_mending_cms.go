package self_mending

import "errors"

// PairedSelfMendingCountMinSketch groups its logical sub-sketches into pairs:
//
//	(0,1), (2,3), (4,5), ...
//
// When a key routes to sub-sketch i, it is inserted into i and its unseen error
// is measured from i^1.
type PairedSelfMendingCountMinSketch struct {
	row            int
	subCol         int
	numSubSketches int
	splitSeed      uint32

	pairs []*PairedCountMinSketch

	unseenSum         []float64
	unseenSamples     []uint64
	ewmaUnseenAvg     []float64
	insertedElements  []uint64
	relativeUnseenSum []float64

	totalInsertedElements uint64
	totalEWMAUnseenAvg    float64
}

func NewPairedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*PairedSelfMendingCountMinSketch, error) {
	if row <= 0 || col <= 0 {
		return nil, errors.New(
			"paired self-mending CMS: row and col must be positive",
		)
	}
	if numSubSketches < 2 {
		return nil, errors.New(
			"paired self-mending CMS: at least two sub-sketches are required",
		)
	}
	if numSubSketches%2 != 0 {
		return nil, errors.New(
			"paired self-mending CMS: number of sub-sketches must be even",
		)
	}
	if col%numSubSketches != 0 {
		return nil, errors.New(
			"paired self-mending CMS: col must be divisible by the number of sub-sketches",
		)
	}
	if globalMinCMSCol <= 0 {
		return nil, errors.New(
			"paired self-mending CMS: globalMinCMSCol must be positive",
		)
	}
	if globalMinCMSCol%numSubSketches != 0 {
		return nil, errors.New(
			"paired self-mending CMS: globalMinCMSCol must be divisible by the number of sub-sketches",
		)
	}

	subCol := col / numSubSketches
	subGlobalMinCol :=
		globalMinCMSCol / numSubSketches

	numberOfPairs := numSubSketches / 2
	pairs := make([]*PairedCountMinSketch, numberOfPairs)

	for pairIndex := range pairs {
		pair, err := NewPairedCountMinSketch(
			row,
			subCol,
			seed,
			subGlobalMinCol,
		)
		if err != nil {
			for previous := 0; previous < pairIndex; previous++ {
				_ = pairs[previous].FreeCountSketch()
			}
			return nil, err
		}

		pairs[pairIndex] = pair
	}

	return &PairedSelfMendingCountMinSketch{
		row:            pairs[0].Row(),
		subCol:         pairs[0].Col(),
		numSubSketches: numSubSketches,
		splitSeed:      splitSeed,
		pairs:          pairs,

		unseenSum:         make([]float64, numSubSketches),
		unseenSamples:     make([]uint64, numSubSketches),
		ewmaUnseenAvg:     make([]float64, numSubSketches),
		insertedElements:  make([]uint64, numSubSketches),
		relativeUnseenSum: make([]float64, numSubSketches),
	}, nil
}

func (s *PairedSelfMendingCountMinSketch) Row() int {
	return s.row
}

func (s *PairedSelfMendingCountMinSketch) SubSketchCol() int {
	return s.subCol
}

func (s *PairedSelfMendingCountMinSketch) NumSubSketches() int {
	return s.numSubSketches
}

func (s *PairedSelfMendingCountMinSketch) validSketchIndex(
	sketchIndex int,
) bool {
	return sketchIndex >= 0 &&
		sketchIndex < s.numSubSketches
}

// splitFromHash uses the same split routing as the regular self-mending CMS.
func (s *PairedSelfMendingCountMinSketch) splitFromHash(
	hash uint64,
) int {
	mixed :=
		(hash ^
			(uint64(s.splitSeed) * goldenRatio64)) *
			0xD6E8FEB86659FD93

	return int(
		(mixed >> 32) %
			uint64(s.numSubSketches),
	)
}

func (s *PairedSelfMendingCountMinSketch) splitIndex(
	key string,
) int {
	hash := s.pairs[0].baseHash(key)
	return s.splitFromHash(hash)
}

func pairAndLane(sketchIndex int) (
	pairIndex int,
	lane int,
) {
	return sketchIndex >> 1, sketchIndex & 1
}

func pairedSketchPartner(sketchIndex int) int {
	return sketchIndex ^ 1
}

// SelfMendingCMProcessing inserts delta into the selected sub-sketch and probes
// its paired sub-sketch at the same row positions.
//
// The key is hashed once, and each row performs one lookup of the paired cell.
func (s *PairedSelfMendingCountMinSketch) SelfMendingCMProcessing(
	key string,
	delta float64,
) {
	hash := s.pairs[0].baseHash(key)
	sketchIndex := s.splitFromHash(hash)

	pairIndex, lane :=
		pairAndLane(sketchIndex)
	partnerIndex :=
		pairedSketchPartner(sketchIndex)

	pair := s.pairs[pairIndex]

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]
	pair.positionFromBase(hash, positions)

	unseenError :=
		pair.updateAndEstimateOtherAtPositions(
			positions,
			lane,
			delta,
		)

	s.insertedElements[sketchIndex]++
	s.totalInsertedElements++

	s.recordUnseenError(
		partnerIndex,
		unseenError,
	)
}

func (s *PairedSelfMendingCountMinSketch) recordUnseenError(
	partnerIndex int,
	unseenError float64,
) {
	s.unseenSum[partnerIndex] += unseenError
	s.unseenSamples[partnerIndex]++

	if s.unseenSamples[partnerIndex] == 1 {
		s.ewmaUnseenAvg[partnerIndex] =
			unseenError
	} else {
		s.ewmaUnseenAvg[partnerIndex] =
			EWMAUnseenAlpha*unseenError +
				(1-EWMAUnseenAlpha)*
					s.ewmaUnseenAvg[partnerIndex]
	}

	s.totalEWMAUnseenAvg =
		EWMAUnseenAlpha*unseenError +
			(1-EWMAUnseenAlpha)*
				s.totalEWMAUnseenAvg

	relativeUnseenError := 0.0
	if s.totalInsertedElements > 0 {
		relativeUnseenError =
			unseenError /
				float64(s.totalInsertedElements)
	}

	s.relativeUnseenSum[partnerIndex] +=
		relativeUnseenError
}

// EstimateString estimates the key in the sub-sketch to which it routes.
func (s *PairedSelfMendingCountMinSketch) EstimateString(
	key string,
) float64 {
	hash := s.pairs[0].baseHash(key)
	sketchIndex := s.splitFromHash(hash)

	pairIndex, lane :=
		pairAndLane(sketchIndex)
	pair := s.pairs[pairIndex]

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]
	pair.positionFromBase(hash, positions)

	return pair.estimateAtPositions(
		positions,
		lane,
	)
}

func (s *PairedSelfMendingCountMinSketch) EstimateStringWithUnseenError(
	key string,
) (
	estimate float64,
	averageUnseenError float64,
) {
	hash := s.pairs[0].baseHash(key)
	sketchIndex := s.splitFromHash(hash)

	pairIndex, lane :=
		pairAndLane(sketchIndex)
	pair := s.pairs[pairIndex]

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]
	pair.positionFromBase(hash, positions)

	return pair.estimateAtPositions(positions, lane),
		s.AvgUnseenError(sketchIndex)
}

func (s *PairedSelfMendingCountMinSketch) AvgUnseenError(
	sketchIndex int,
) float64 {
	if !s.validSketchIndex(sketchIndex) ||
		s.unseenSamples[sketchIndex] == 0 {
		return 0
	}

	return s.unseenSum[sketchIndex] /
		float64(s.unseenSamples[sketchIndex])
}

func (s *PairedSelfMendingCountMinSketch) EWMAUnseenError(
	sketchIndex int,
) float64 {
	if !s.validSketchIndex(sketchIndex) ||
		s.unseenSamples[sketchIndex] == 0 {
		return 0
	}

	return s.ewmaUnseenAvg[sketchIndex]
}

func (s *PairedSelfMendingCountMinSketch) AvgRelativeUnseenError(
	sketchIndex int,
) float64 {
	if !s.validSketchIndex(sketchIndex) ||
		s.unseenSamples[sketchIndex] == 0 {
		return 0
	}

	return s.relativeUnseenSum[sketchIndex] /
		float64(s.unseenSamples[sketchIndex])
}

func (s *PairedSelfMendingCountMinSketch) UnseenSamples(
	sketchIndex int,
) uint64 {
	if !s.validSketchIndex(sketchIndex) {
		return 0
	}

	return s.unseenSamples[sketchIndex]
}

func (s *PairedSelfMendingCountMinSketch) InsertedElements(
	sketchIndex int,
) uint64 {
	if !s.validSketchIndex(sketchIndex) {
		return 0
	}

	return s.insertedElements[sketchIndex]
}

func (s *PairedSelfMendingCountMinSketch) TotalInsertedElements() uint64 {
	return s.totalInsertedElements
}

func (s *PairedSelfMendingCountMinSketch) WeightedAvgUnseenError() float64 {
	var totalSum float64
	var totalSamples uint64

	for sketchIndex := 0; sketchIndex < s.numSubSketches; sketchIndex++ {
		totalSum += s.unseenSum[sketchIndex]
		totalSamples +=
			s.unseenSamples[sketchIndex]
	}

	if totalSamples == 0 {
		return 0
	}

	return totalSum / float64(totalSamples)
}

func (s *PairedSelfMendingCountMinSketch) WeightedAvgEWMAUnseenError() float64 {
	var weightedSum float64
	var totalSamples uint64

	for sketchIndex := 0; sketchIndex < s.numSubSketches; sketchIndex++ {
		samples :=
			s.unseenSamples[sketchIndex]
		if samples == 0 {
			continue
		}

		weightedSum +=
			s.ewmaUnseenAvg[sketchIndex] *
				float64(samples)
		totalSamples += samples
	}

	if totalSamples == 0 {
		return 0
	}

	return weightedSum / float64(totalSamples)
}

func (s *PairedSelfMendingCountMinSketch) WeightedAvgRelativeUnseenError() float64 {
	var totalSum float64
	var totalSamples uint64

	for sketchIndex := 0; sketchIndex < s.numSubSketches; sketchIndex++ {
		totalSum +=
			s.relativeUnseenSum[sketchIndex]
		totalSamples +=
			s.unseenSamples[sketchIndex]
	}

	if totalSamples == 0 {
		return 0
	}

	return totalSum / float64(totalSamples)
}

func (s *PairedSelfMendingCountMinSketch) TotalEWMAUnseenError() float64 {
	if s.totalInsertedElements == 0 {
		return 0
	}

	return s.totalEWMAUnseenAvg
}

func (s *PairedSelfMendingCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}

	var firstError error

	for pairIndex := range s.pairs {
		if s.pairs[pairIndex] == nil {
			continue
		}

		if err := s.pairs[pairIndex].FreeCountSketch(); err != nil && firstError == nil {
			firstError = err
		}

		s.pairs[pairIndex] = nil
	}

	s.pairs = nil
	return firstError
}
