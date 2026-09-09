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
	lanesPerGroup  int
	probeMode      selfMendingProbeMode

	groups []*PairedCountMinSketch

	unseenSum         []float64
	unseenSamples     []uint64
	ewmaUnseenAvg     []float64
	insertedElements  []uint64
	relativeUnseenSum []float64

	totalInsertedElements uint64
	totalInsertedMass     float64
	totalEWMAUnseenAvg    float64
}

type selfMendingProbeMode uint8

const (
	probePairedPartner selfMendingProbeMode = iota
	probeCyclicNext
	probeRoundRobin
)

// CyclicInterleavedSelfMendingCountMinSketch stores every logical sub-sketch
// lane in one interleaved counter group and probes (i+1)%N. Embedding the common
// implementation keeps its reporting and query API identical to the original
// paired design while the constructors remain explicit benchmark choices.
type CyclicInterleavedSelfMendingCountMinSketch struct {
	*PairedSelfMendingCountMinSketch
}

// RoundRobinInterleavedSelfMendingCountMinSketch stores every logical
// sub-sketch lane in one interleaved counter group. For each source sub-sketch,
// successive insertions probe every other sub-sketch in cyclic order.
type RoundRobinInterleavedSelfMendingCountMinSketch struct {
	*PairedSelfMendingCountMinSketch
}

func NewPairedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*PairedSelfMendingCountMinSketch, error) {
	return newGroupedSelfMendingCountMinSketch(
		row,
		col,
		numSubSketches,
		2,
		probePairedPartner,
		seed,
		splitSeed,
		globalMinCMSCol,
	)
}

func NewCyclicInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*CyclicInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(
		row,
		col,
		numSubSketches,
		numSubSketches,
		probeCyclicNext,
		seed,
		splitSeed,
		globalMinCMSCol,
	)
	if err != nil {
		return nil, err
	}
	return &CyclicInterleavedSelfMendingCountMinSketch{
		PairedSelfMendingCountMinSketch: common,
	}, nil
}

func NewRoundRobinInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*RoundRobinInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(
		row,
		col,
		numSubSketches,
		numSubSketches,
		probeRoundRobin,
		seed,
		splitSeed,
		globalMinCMSCol,
	)
	if err != nil {
		return nil, err
	}
	return &RoundRobinInterleavedSelfMendingCountMinSketch{
		PairedSelfMendingCountMinSketch: common,
	}, nil
}

func newGroupedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	lanesPerGroup int,
	probeMode selfMendingProbeMode,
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
	if probeMode == probePairedPartner && numSubSketches%2 != 0 {
		return nil, errors.New(
			"paired self-mending CMS: number of sub-sketches must be even",
		)
	}
	if lanesPerGroup < 2 || numSubSketches%lanesPerGroup != 0 {
		return nil, errors.New(
			"paired self-mending CMS: lanes per group must divide the number of sub-sketches",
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

	numberOfGroups := numSubSketches / lanesPerGroup
	groups := make([]*PairedCountMinSketch, numberOfGroups)

	for groupIndex := range groups {
		group, err := newInterleavedCountMinSketch(
			row,
			subCol,
			lanesPerGroup,
			seed,
			subGlobalMinCol,
		)
		if err != nil {
			for previous := 0; previous < groupIndex; previous++ {
				_ = groups[previous].FreeCountSketch()
			}
			return nil, err
		}

		groups[groupIndex] = group
	}

	return &PairedSelfMendingCountMinSketch{
		row:            groups[0].Row(),
		subCol:         groups[0].Col(),
		numSubSketches: numSubSketches,
		splitSeed:      splitSeed,
		lanesPerGroup:  lanesPerGroup,
		probeMode:      probeMode,
		groups:         groups,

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
	hash := s.groups[0].baseHash(key)
	return s.splitFromHash(hash)
}

func groupAndLane(sketchIndex int, lanesPerGroup int) (
	groupIndex int,
	lane int,
) {
	return sketchIndex / lanesPerGroup,
		sketchIndex % lanesPerGroup
}

func (s *PairedSelfMendingCountMinSketch) probeIndex(
	sketchIndex int,
) int {
	switch s.probeMode {
	case probeCyclicNext:
		return (sketchIndex + 1) % s.numSubSketches
	case probeRoundRobin:
		// This is evaluated before insertedElements[sketchIndex] is
		// incremented. The first insertion therefore probes the immediate
		// cyclic neighbor, then later insertions visit every other sketch.
		probeOffset := 1 + int(
			s.insertedElements[sketchIndex]%
				uint64(s.numSubSketches-1),
		)
		return (sketchIndex + probeOffset) %
			s.numSubSketches
	default:
		return sketchIndex ^ 1
	}
}

// SelfMendingCMProcessing inserts delta into the selected sub-sketch and probes
// the neighbor selected by this instance's explicit pairwise or cyclic mode.
//
// The key is hashed once, and interleaved source/probe lanes normally require
// one page-table lookup per row.
func (s *PairedSelfMendingCountMinSketch) SelfMendingCMProcessing(
	key string,
	delta float64,
) {
	hash := s.groups[0].baseHash(key)
	sketchIndex := s.splitFromHash(hash)
	probeIndex := s.probeIndex(sketchIndex)

	updateGroupIndex, updateLane :=
		groupAndLane(sketchIndex, s.lanesPerGroup)
	probeGroupIndex, probeLane :=
		groupAndLane(probeIndex, s.lanesPerGroup)
	updateGroup := s.groups[updateGroupIndex]

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]
	updateGroup.positionFromBase(hash, positions)

	var unseenError float64
	if updateGroupIndex == probeGroupIndex {
		unseenError = updateGroup.updateAndEstimateAtPositions(
			positions,
			updateLane,
			probeLane,
			delta,
		)
	} else {
		// This is available for future grouped cyclic layouts. The current
		// constructors use either two-lane pairwise groups or one full cyclic
		// group, so their update and probe always share a group.
		updateGroup.cmProcessingAtPositions(positions, updateLane, delta)
		unseenError = s.groups[probeGroupIndex].estimateAtPositions(
			positions, probeLane,
		)
	}

	s.insertedElements[sketchIndex]++
	s.totalInsertedElements++
	s.totalInsertedMass += AbsFloat64(delta)

	s.recordUnseenError(
		probeIndex,
		unseenError,
	)
}

func (s *PairedSelfMendingCountMinSketch) recordUnseenError(
	probeIndex int,
	unseenError float64,
) {
	s.unseenSum[probeIndex] += unseenError
	s.unseenSamples[probeIndex]++

	if s.unseenSamples[probeIndex] == 1 {
		s.ewmaUnseenAvg[probeIndex] = unseenError
	} else {
		s.ewmaUnseenAvg[probeIndex] =
			EWMAUnseenAlpha*unseenError +
				(1-EWMAUnseenAlpha)*s.ewmaUnseenAvg[probeIndex]
	}

	s.totalEWMAUnseenAvg =
		EWMAUnseenAlpha*unseenError +
			(1-EWMAUnseenAlpha)*
				s.totalEWMAUnseenAvg

	relativeUnseenError := 0.0
	if s.totalInsertedMass > 0 {
		relativeUnseenError =
			AbsFloat64(unseenError) / s.totalInsertedMass
	}

	s.relativeUnseenSum[probeIndex] +=
		relativeUnseenError
}

// EstimateString estimates the key in the sub-sketch to which it routes.
func (s *PairedSelfMendingCountMinSketch) EstimateString(
	key string,
) float64 {
	hash := s.groups[0].baseHash(key)
	sketchIndex := s.splitFromHash(hash)

	groupIndex, lane :=
		groupAndLane(sketchIndex, s.lanesPerGroup)
	group := s.groups[groupIndex]

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]
	group.positionFromBase(hash, positions)

	return group.estimateAtPositions(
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
	hash := s.groups[0].baseHash(key)
	sketchIndex := s.splitFromHash(hash)

	groupIndex, lane :=
		groupAndLane(sketchIndex, s.lanesPerGroup)
	group := s.groups[groupIndex]

	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]
	group.positionFromBase(hash, positions)

	return group.estimateAtPositions(positions, lane),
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

	for groupIndex := range s.groups {
		if s.groups[groupIndex] == nil {
			continue
		}

		if err := s.groups[groupIndex].FreeCountSketch(); err != nil && firstError == nil {
			firstError = err
		}

		s.groups[groupIndex] = nil
	}

	s.groups = nil
	return firstError
}
