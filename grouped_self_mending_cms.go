package self_mending

import (
	"errors"
	"fmt"
)

// PairedSelfMendingCountMinSketch groups its logical sub-sketches into pairs:
//
//	(0,1), (2,3), (4,5), ...
//
// When a key routes to sub-sketch i, it is inserted into i and its unseen error
// is measured from i^1.
type PairedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// CyclicInterleavedSelfMendingCountMinSketch stores every logical sub-sketch
// lane in one interleaved counter group and probes (i+1)%N.
type CyclicInterleavedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// RoundRobinInterleavedSelfMendingCountMinSketch stores every logical
// sub-sketch lane in one interleaved counter group. For each source sub-sketch,
// successive insertions probe every other sub-sketch in cyclic order.
type RoundRobinInterleavedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// HashedInterleavedSelfMendingCountMinSketch stores every logical sub-sketch
// lane in one interleaved counter group. Its probe lane is selected by hashing
// the number of elements already inserted into the source sub-sketch.
type HashedInterleavedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// AdaptiveCyclicInterleavedSelfMendingCountMinSketch normally probes the next
// cyclic lane. When that lane has received more than its equal share of probe
// samples, one out of every four eligible probes is redirected to the
// reverse-cyclic neighbor.
type AdaptiveCyclicInterleavedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// MassDeficitInterleavedSelfMendingCountMinSketch stores every logical
// sub-sketch lane in one interleaved counter group. It probes the non-source
// lane with the largest insertion-count mass that has not yet been repaid by
// probes. Exact proportional allocation is possible only while no lane owns
// more than half of the insertions; otherwise its positive debt records the
// unavoidable shortfall caused by excluding the source lane.
type MassDeficitInterleavedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// AllProbeInterleavedSelfMendingCountMinSketch stores every logical
// sub-sketch lane in one interleaved counter group and probes every lane other
// than the lane receiving the insertion.
type AllProbeInterleavedSelfMendingCountMinSketch struct {
	*groupedSelfMendingCountMinSketch
}

// NewPairedSelfMendingCountMinSketch constructs a self-mending CMS whose
// sub-sketches are interleaved in two-lane pairs.
func NewPairedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*PairedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      2,
		probeMode:          probePairedPartner,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &PairedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// NewCyclicInterleavedSelfMendingCountMinSketch constructs a self-mending CMS
// that keeps all sub-sketch lanes together and probes the next cyclic lane.
func NewCyclicInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*CyclicInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      numSubSketches,
		probeMode:          probeCyclicNext,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &CyclicInterleavedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// NewRoundRobinInterleavedSelfMendingCountMinSketch constructs a self-mending
// CMS that keeps all sub-sketch lanes together and rotates each source lane's
// probe through every other lane.
func NewRoundRobinInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*RoundRobinInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      numSubSketches,
		probeMode:          probeRoundRobin,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &RoundRobinInterleavedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// NewHashedInterleavedSelfMendingCountMinSketch constructs a self-mending CMS
// that selects each probe by hashing the source lane's insertion count.
func NewHashedInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*HashedInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      numSubSketches,
		probeMode:          probeHashedInsertionCount,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &HashedInterleavedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// NewAdaptiveCyclicInterleavedSelfMendingCountMinSketch constructs an
// interleaved CMS that keeps cyclic probing on the balanced fast path and
// redirects only the probes whose cyclic target is persistently oversampled.
func NewAdaptiveCyclicInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*AdaptiveCyclicInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      numSubSketches,
		probeMode:          probeAdaptiveCyclic,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &AdaptiveCyclicInterleavedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// NewMassDeficitInterleavedSelfMendingCountMinSketch constructs a self-mending
// CMS that deterministically allocates probes in proportion to each
// sub-sketch's insertion count, subject to excluding the insertion's source.
func NewMassDeficitInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*MassDeficitInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      numSubSketches,
		probeMode:          probeMassDeficit,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &MassDeficitInterleavedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// NewAllProbeInterleavedSelfMendingCountMinSketch constructs a self-mending
// CMS that measures every non-source sub-sketch on each insertion.
func NewAllProbeInterleavedSelfMendingCountMinSketch(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	globalMinCMSCol int,
) (*AllProbeInterleavedSelfMendingCountMinSketch, error) {
	common, err := newGroupedSelfMendingCountMinSketch(groupedCMSConfig{
		rows:               row,
		totalColumns:       col,
		numSubSketches:     numSubSketches,
		lanesPerGroup:      numSubSketches,
		probeMode:          probeAllOthers,
		seed:               seed,
		splitSeed:          splitSeed,
		globalMinCMSColumn: globalMinCMSCol,
	})
	if err != nil {
		return nil, err
	}

	return &AllProbeInterleavedSelfMendingCountMinSketch{
		groupedSelfMendingCountMinSketch: common,
	}, nil
}

// groupedSelfMendingCountMinSketch is the common engine for the public grouped
// and interleaved probing variants.
type groupedSelfMendingCountMinSketch struct {
	rows                int
	columnsPerSubSketch int
	numSubSketches      int
	subSketchMask       uint64
	subSketchPowerOfTwo bool
	splitSeed           uint32
	lanesPerGroup       int
	probeMode           probeMode

	groups []*interleavedCountMinSketch

	unseenSum         []float64
	unseenSamples     []uint64
	ewmaUnseenAvg     []float64
	insertedElements  []uint64
	relativeUnseenSum []float64
	allProbeEstimates []float64
	probeDebt         []int64

	totalInsertedElements uint64
	totalUnseenSamples    uint64
	totalEWMAUnseenAvg    float64
}

type probeMode uint8

const (
	probePairedPartner probeMode = iota
	probeCyclicNext
	probeRoundRobin
	probeHashedInsertionCount
	probeAdaptiveCyclic
	probeMassDeficit
	probeAllOthers
)

const (
	adaptiveCyclicImbalanceSlack uint64 = 64
	adaptiveCyclicCorrectionMask uint64 = 3
)

type groupedCMSConfig struct {
	rows               int
	totalColumns       int
	numSubSketches     int
	lanesPerGroup      int
	probeMode          probeMode
	seed               uint64
	splitSeed          uint32
	globalMinCMSColumn int
}

func newGroupedSelfMendingCountMinSketch(
	config groupedCMSConfig,
) (*groupedSelfMendingCountMinSketch, error) {
	row := config.rows
	col := config.totalColumns
	numSubSketches := config.numSubSketches
	lanesPerGroup := config.lanesPerGroup
	selectedProbeMode := config.probeMode
	seed := config.seed
	splitSeed := config.splitSeed
	globalMinCMSCol := config.globalMinCMSColumn
	if row <= 0 || col <= 0 {
		return nil, errors.New(
			"grouped self-mending CMS: row and col must be positive",
		)
	}
	if numSubSketches < 2 {
		return nil, errors.New(
			"grouped self-mending CMS: at least two sub-sketches are required",
		)
	}
	if numSubSketches > CM_COL_NO {
		return nil, errors.New(
			"grouped self-mending CMS: too many sub-sketches",
		)
	}
	if selectedProbeMode > probeAllOthers {
		return nil, errors.New(
			"grouped self-mending CMS: invalid probe mode",
		)
	}
	if selectedProbeMode == probePairedPartner && numSubSketches%2 != 0 {
		return nil, errors.New(
			"paired self-mending CMS: number of sub-sketches must be even",
		)
	}
	if lanesPerGroup < 2 || numSubSketches%lanesPerGroup != 0 {
		return nil, errors.New(
			"grouped self-mending CMS: lanes per group must divide the number of sub-sketches",
		)
	}
	if selectedProbeMode == probeAllOthers && lanesPerGroup != numSubSketches {
		return nil, errors.New(
			"all-probe interleaved CMS: all sub-sketches must share one group",
		)
	}
	if col%numSubSketches != 0 {
		return nil, errors.New(
			"grouped self-mending CMS: col must be divisible by the number of sub-sketches",
		)
	}
	if globalMinCMSCol <= 0 {
		return nil, errors.New(
			"grouped self-mending CMS: globalMinCMSCol must be positive",
		)
	}
	if globalMinCMSCol%numSubSketches != 0 {
		return nil, errors.New(
			"grouped self-mending CMS: globalMinCMSCol must be divisible by the number of sub-sketches",
		)
	}

	subCol := col / numSubSketches
	subGlobalMinCol := globalMinCMSCol / numSubSketches

	numberOfGroups := numSubSketches / lanesPerGroup
	groups := make([]*interleavedCountMinSketch, numberOfGroups)

	for groupIndex := range groups {
		group, err := newInterleavedCountMinSketch(
			row,
			subCol,
			lanesPerGroup,
			seed,
			subGlobalMinCol,
		)
		if err != nil {
			releaseInterleavedGroups(groups[:groupIndex])
			return nil, fmt.Errorf(
				"grouped self-mending CMS: create group %d: %w",
				groupIndex,
				err,
			)
		}

		groups[groupIndex] = group
	}

	result := &groupedSelfMendingCountMinSketch{
		rows:                groups[0].rowCount(),
		columnsPerSubSketch: groups[0].columnCount(),
		numSubSketches:      numSubSketches,
		subSketchMask:       uint64(numSubSketches - 1),
		subSketchPowerOfTwo: numSubSketches&(numSubSketches-1) == 0,
		splitSeed:           splitSeed,
		lanesPerGroup:       lanesPerGroup,
		probeMode:           selectedProbeMode,
		groups:              groups,

		unseenSum:         make([]float64, numSubSketches),
		unseenSamples:     make([]uint64, numSubSketches),
		ewmaUnseenAvg:     make([]float64, numSubSketches),
		insertedElements:  make([]uint64, numSubSketches),
		relativeUnseenSum: make([]float64, numSubSketches),
	}
	if selectedProbeMode == probeAllOthers {
		result.allProbeEstimates = make([]float64, numSubSketches)
	}
	if selectedProbeMode == probeMassDeficit {
		result.probeDebt = make([]int64, numSubSketches)
	}
	return result, nil
}

func releaseInterleavedGroups(groups []*interleavedCountMinSketch) {
	for _, group := range groups {
		group.release()
	}
}

func (s *groupedSelfMendingCountMinSketch) Row() int {
	return s.rows
}

func (s *groupedSelfMendingCountMinSketch) SubSketchCol() int {
	return s.columnsPerSubSketch
}

func (s *groupedSelfMendingCountMinSketch) NumSubSketches() int {
	return s.numSubSketches
}

func (s *groupedSelfMendingCountMinSketch) validSketchIndex(
	sketchIndex int,
) bool {
	return sketchIndex >= 0 && sketchIndex < s.numSubSketches
}

// splitFromHash uses the same split routing as the regular self-mending CMS.
func (s *groupedSelfMendingCountMinSketch) splitFromHash(
	hash uint64,
) int {
	mixed := (hash ^ (uint64(s.splitSeed) * goldenRatio64)) * splitMixMultiplier
	routedHash := mixed >> 32
	if s.subSketchPowerOfTwo {
		return int(routedHash & s.subSketchMask)
	}
	return int(routedHash % uint64(s.numSubSketches))
}

func (s *groupedSelfMendingCountMinSketch) splitIndex(
	key string,
) int {
	hash := s.groups[0].baseHash(key)
	return s.splitFromHash(hash)
}

type subSketchLocation struct {
	sketchIndex int
	groupIndex  int
	lane        int
	group       *interleavedCountMinSketch
}

func (s *groupedSelfMendingCountMinSketch) locateSketch(
	sketchIndex int,
) subSketchLocation {
	groupIndex := sketchIndex / s.lanesPerGroup
	return subSketchLocation{
		sketchIndex: sketchIndex,
		groupIndex:  groupIndex,
		lane:        sketchIndex % s.lanesPerGroup,
		group:       s.groups[groupIndex],
	}
}

func (s *groupedSelfMendingCountMinSketch) locateHash(
	hash uint64,
) subSketchLocation {
	return s.locateSketch(s.splitFromHash(hash))
}

func (s *groupedSelfMendingCountMinSketch) probeIndex(
	sketchIndex int,
) int {
	switch s.probeMode {
	case probePairedPartner:
		return sketchIndex ^ 1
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
	case probeHashedInsertionCount:
		// Hash the zero-based insertion ordinal directly, without allocating or
		// converting it to a string. Map into N-1 slots, then skip the source.
		probe := int(hashInsertionCount(s.insertedElements[sketchIndex]) %
			uint64(s.numSubSketches-1))
		if probe >= sketchIndex {
			probe++
		}
		return probe
	case probeAdaptiveCyclic:
		cyclicProbe := (sketchIndex + 1) % s.numSubSketches
		if s.numSubSketches == 2 ||
			s.insertedElements[sketchIndex]&adaptiveCyclicCorrectionMask !=
				adaptiveCyclicCorrectionMask ||
			s.unseenSamples[cyclicProbe]*uint64(s.numSubSketches) <=
				s.totalUnseenSamples+
					adaptiveCyclicImbalanceSlack*uint64(s.numSubSketches) {
			return cyclicProbe
		}

		return (sketchIndex + s.numSubSketches - 1) % s.numSubSketches
	case probeMassDeficit:
		// probeDebt[j] is arrivals[j]-probes[j]. Keep it signed so a lane
		// selected before receiving traffic carries negative (over-probed)
		// credit that later insertions can repay.
		s.probeDebt[sketchIndex]++

		// Begin the scan at a deterministic, well-mixed offset so equal debts
		// do not consistently favor the lowest-numbered lane.
		start := int(hashInsertionCount(s.totalInsertedElements) %
			uint64(s.numSubSketches))
		best := -1
		for offset := 0; offset < s.numSubSketches; offset++ {
			candidate := (start + offset) % s.numSubSketches
			if candidate == sketchIndex {
				continue
			}
			if best == -1 || s.probeDebt[candidate] > s.probeDebt[best] {
				best = candidate
			}
		}

		s.probeDebt[best]--
		return best
	case probeAllOthers:
		panic("grouped self-mending CMS: all-probe mode has no single probe index")
	default:
		panic("grouped self-mending CMS: invalid probe mode")
	}
}

// hashInsertionCount is the SplitMix64 finalizer specialized for integer
// insertion counters. It is fast, deterministic, and allocation-free.
func hashInsertionCount(count uint64) uint64 {
	count += 0x9e3779b97f4a7c15
	count = (count ^ (count >> 30)) * 0xbf58476d1ce4e5b9
	count = (count ^ (count >> 27)) * 0x94d049bb133111eb
	return count ^ (count >> 31)
}

// SelfMendingCMProcessing inserts delta into the selected sub-sketch and probes
// the neighbor selected by this instance's probe mode.
//
// The key is hashed once, and interleaved source/probe lanes normally require
// one page-table lookup per row.
func (s *groupedSelfMendingCountMinSketch) SelfMendingCMProcessing(
	key string,
	delta float64,
) {
	hash := s.groups[0].baseHash(key)
	update := s.locateHash(hash)
	if s.probeMode == probeAllOthers {
		update.group.updateAndEstimateAllOtherFromHash(
			hash, update.lane, delta, s.allProbeEstimates,
		)
		s.insertedElements[update.sketchIndex]++
		s.totalInsertedElements++
		for probeIndex, unseenError := range s.allProbeEstimates {
			if probeIndex != update.sketchIndex {
				s.recordUnseenError(probeIndex, unseenError)
			}
		}
		return
	}
	probe := s.locateSketch(s.probeIndex(update.sketchIndex))

	var unseenError float64
	if s.probeMode == probeMassDeficit &&
		update.groupIndex == probe.groupIndex &&
		update.group.groupsStayWithinPages {
		unseenError = update.group.updateAndEstimateWithinPageFromHash(
			hash,
			update.lane,
			probe.lane,
			s.unseenSamples[probe.sketchIndex],
			delta,
		)
	} else if update.groupIndex == probe.groupIndex &&
		update.group.groupsStayWithinPages {
		unseenError = update.group.updateAndEstimateFromHash(
			hash,
			update.lane,
			probe.lane,
			delta,
		)
	} else {
		var positionBuffer [CM_ROW_NO]int
		positions := positionBuffer[:s.rows]
		update.group.positionFromBase(hash, positions)
		if update.groupIndex == probe.groupIndex {
			unseenError = update.group.updateAndEstimateAtPositions(
				positions, update.lane, probe.lane, delta,
			)
		} else {
			update.group.cmProcessingAtPositions(positions, update.lane, delta)
			unseenError = probe.group.estimateAtPositions(
				positions, probe.lane,
			)
		}
	}

	s.insertedElements[update.sketchIndex]++
	s.totalInsertedElements++

	s.recordUnseenError(probe.sketchIndex, unseenError)
}

func (s *groupedSelfMendingCountMinSketch) recordUnseenError(
	probeIndex int,
	unseenError float64,
) {
	s.unseenSum[probeIndex] += unseenError
	s.unseenSamples[probeIndex]++
	s.totalUnseenSamples++

	s.ewmaUnseenAvg[probeIndex] = updateEWMA(
		s.ewmaUnseenAvg[probeIndex],
		unseenError,
		s.unseenSamples[probeIndex],
	)

	s.totalEWMAUnseenAvg = updateEWMA(
		s.totalEWMAUnseenAvg,
		unseenError,
		s.totalUnseenSamples,
	)

	relativeUnseenError := 0.0
	if s.totalInsertedElements > 0 {
		relativeUnseenError =
			unseenError /
				float64(s.totalInsertedElements)
	}

	s.relativeUnseenSum[probeIndex] +=
		relativeUnseenError
}

// EstimateString estimates the key in the sub-sketch to which it routes.
func (s *groupedSelfMendingCountMinSketch) EstimateString(
	key string,
) float64 {
	hash := s.groups[0].baseHash(key)
	location := s.locateHash(hash)
	return location.group.estimateFromHash(hash, location.lane)
}

func (s *groupedSelfMendingCountMinSketch) EstimateStringWithUnseenError(
	key string,
) (
	estimate float64,
	averageUnseenError float64,
) {
	hash := s.groups[0].baseHash(key)
	location := s.locateHash(hash)
	return location.group.estimateFromHash(hash, location.lane),
		s.AvgUnseenError(location.sketchIndex)
}

func (s *groupedSelfMendingCountMinSketch) AvgUnseenError(
	sketchIndex int,
) float64 {
	if !s.validSketchIndex(sketchIndex) ||
		s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.unseenSum[sketchIndex] /
		float64(s.unseenSamples[sketchIndex])
}

func (s *groupedSelfMendingCountMinSketch) EWMAUnseenError(
	sketchIndex int,
) float64 {
	if !s.validSketchIndex(sketchIndex) ||
		s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.ewmaUnseenAvg[sketchIndex]
}

func (s *groupedSelfMendingCountMinSketch) AvgRelativeUnseenError(
	sketchIndex int,
) float64 {
	if !s.validSketchIndex(sketchIndex) ||
		s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.relativeUnseenSum[sketchIndex] /
		float64(s.unseenSamples[sketchIndex])
}

func (s *groupedSelfMendingCountMinSketch) UnseenSamples(
	sketchIndex int,
) uint64 {
	if !s.validSketchIndex(sketchIndex) {
		return 0
	}

	return s.unseenSamples[sketchIndex]
}

func (s *groupedSelfMendingCountMinSketch) InsertedElements(
	sketchIndex int,
) uint64 {
	if !s.validSketchIndex(sketchIndex) {
		return 0
	}

	return s.insertedElements[sketchIndex]
}

func (s *groupedSelfMendingCountMinSketch) TotalInsertedElements() uint64 {
	return s.totalInsertedElements
}

// ScaledAvg returns the average unseen error across grouped sub-sketches,
// weighting each sub-sketch by the number of elements inserted into it.
func (s *groupedSelfMendingCountMinSketch) ScaledAvg() float64 {
	var weightedSum float64
	var totalMass uint64

	for i := 0; i < s.numSubSketches; i++ {
		mass := s.insertedElements[i]
		weightedSum += s.AvgUnseenError(i) * float64(mass)
		totalMass += mass
	}

	if totalMass == 0 {
		return 0
	}
	return weightedSum / float64(totalMass)
}

// ScaledAvgRelative returns the average relative unseen error across grouped
// sub-sketches, weighting each sub-sketch by its insertion count.
func (s *groupedSelfMendingCountMinSketch) ScaledAvgRelative() float64 {
	var weightedSum float64
	var totalMass uint64

	for i := 0; i < s.numSubSketches; i++ {
		mass := s.insertedElements[i]
		weightedSum += s.AvgRelativeUnseenError(i) * float64(mass)
		totalMass += mass
	}

	if totalMass == 0 {
		return 0
	}
	return weightedSum / float64(totalMass)
}

// ScaledAvgEWMA returns the EWMA unseen error across grouped sub-sketches,
// weighting each sub-sketch by its insertion count.
func (s *groupedSelfMendingCountMinSketch) ScaledAvgEWMA() float64 {
	var weightedSum float64
	var totalMass uint64

	for i := 0; i < s.numSubSketches; i++ {
		mass := s.insertedElements[i]
		weightedSum += s.EWMAUnseenError(i) * float64(mass)
		totalMass += mass
	}

	if totalMass == 0 {
		return 0
	}
	return weightedSum / float64(totalMass)
}

func (s *groupedSelfMendingCountMinSketch) WeightedAvgUnseenError() float64 {
	var totalSum float64
	var totalSamples uint64

	for sketchIndex := 0; sketchIndex < s.numSubSketches; sketchIndex++ {
		totalSum += s.unseenSum[sketchIndex]
		totalSamples += s.unseenSamples[sketchIndex]
	}

	if totalSamples == 0 {
		return 0
	}

	return totalSum / float64(totalSamples)
}

func (s *groupedSelfMendingCountMinSketch) WeightedAvgEWMAUnseenError() float64 {
	var weightedSum float64
	var totalSamples uint64

	for sketchIndex := 0; sketchIndex < s.numSubSketches; sketchIndex++ {
		samples :=
			s.unseenSamples[sketchIndex]
		if samples == 0 {
			continue
		}

		weightedSum += s.ewmaUnseenAvg[sketchIndex] * float64(samples)
		totalSamples += samples
	}

	if totalSamples == 0 {
		return 0
	}

	return weightedSum / float64(totalSamples)
}

func (s *groupedSelfMendingCountMinSketch) WeightedAvgRelativeUnseenError() float64 {
	var totalSum float64
	var totalSamples uint64

	for sketchIndex := 0; sketchIndex < s.numSubSketches; sketchIndex++ {
		totalSum += s.relativeUnseenSum[sketchIndex]
		totalSamples += s.unseenSamples[sketchIndex]
	}

	if totalSamples == 0 {
		return 0
	}

	return totalSum / float64(totalSamples)
}

func (s *groupedSelfMendingCountMinSketch) TotalEWMAUnseenError() float64 {
	if s.totalUnseenSamples == 0 {
		return 0
	}

	return s.totalEWMAUnseenAvg
}

func (s *groupedSelfMendingCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}

	for groupIndex := range s.groups {
		if s.groups[groupIndex] == nil {
			continue
		}

		s.groups[groupIndex].release()
		s.groups[groupIndex] = nil
	}

	s.groups = nil
	return nil
}

// Update is an idiomatic alias for SelfMendingCMProcessing.
func (s *groupedSelfMendingCountMinSketch) Update(key string, delta float64) {
	s.SelfMendingCMProcessing(key, delta)
}

// Estimate is an idiomatic alias for EstimateString.
func (s *groupedSelfMendingCountMinSketch) Estimate(key string) float64 {
	return s.EstimateString(key)
}

// Close releases all pooled storage. It is an idiomatic alias for
// FreeCountSketch and is safe to call more than once.
func (s *groupedSelfMendingCountMinSketch) Close() error {
	return s.FreeCountSketch()
}
