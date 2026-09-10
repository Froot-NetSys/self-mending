package self_mending

import (
	"errors"
	"math"
)

const (
	cms1 = 0
	cms2 = 1

	EWMAUnseenAlpha    = 0.01
	splitMixMultiplier = 0xD6E8FEB86659FD93
)

// ProbePolicy selects which non-owning sub-sketch supplies an unseen-error
// observation for an inserted key.
type ProbePolicy uint8

const (
	// ProbeCyclicNext probes (source+1) modulo the number of sub-sketches.
	// It preserves the original deterministic cycle behavior.
	ProbeCyclicNext ProbePolicy = iota
	// ProbeRandomOther is an opt-in experimental comparison policy.
	// It pseudo-randomly selects any sub-sketch except source; cyclic-next
	// remains the default for existing constructors and window controllers.
	ProbeRandomOther
)

// updateEWMA applies the EWMA definition shared by all self-mending sketches.
// observationCount includes observation; the first observation initializes the
// average instead of being blended with an artificial zero history.
func updateEWMA(previous, observation float64, observationCount uint64) float64 {
	if observationCount <= 1 {
		return observation
	}
	return EWMAUnseenAlpha*observation + (1-EWMAUnseenAlpha)*previous
}

type SelfMendingCountMinSketch struct {
	row           int
	subCol        int
	splitSeed     uint32
	probePolicy   ProbePolicy
	probeSeed     uint64
	probeSequence uint64

	cm []CountMinSketch

	unseenSum              []float64
	unseenSamples          []uint64
	EWMAUnseenAvg          []float64
	EWMARelativeUnseenAvg  []float64
	ewmaRelativeUnseenZero []float64
	insertedElements       []uint64
	relativeUnseenSum      []float64
	totalInsertedElements  uint64
	totalInsertedMass      float64
	totalEWMAUnseenAvg     float64
}

func NewSelfMeasuringCountMinSketch(
	row int,
	col int,
	seed uint64,
	splitSeed uint32,
	global_min_cms_col int) (SelfMendingCountMinSketch, error) {
	return NewSelfMeasuringCountMinSketchWithSubSketches(row, col, 2, seed, splitSeed, global_min_cms_col)
}

func NewSelfMeasuringCountMinSketchWithSubSketches(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	global_min_cms_col int) (SelfMendingCountMinSketch, error) {
	return NewSelfMeasuringCountMinSketchWithProbePolicy(
		row, col, numSubSketches, seed, splitSeed, global_min_cms_col,
		ProbeCyclicNext, 0,
	)
}

// NewSelfMeasuringCountMinSketchWithProbePolicy constructs a self-measuring
// sketch with an explicit cross-sub-sketch probing policy. probeSeed controls
// the reproducible ProbeRandomOther sequence and is ignored by cyclic-next.
func NewSelfMeasuringCountMinSketchWithProbePolicy(
	row int,
	col int,
	numSubSketches int,
	seed uint64,
	splitSeed uint32,
	global_min_cms_col int,
	probePolicy ProbePolicy,
	probeSeed uint64,
) (SelfMendingCountMinSketch, error) {
	if row <= 0 || col <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: row and col should be positive")
	}
	if numSubSketches <= 0 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: numSubSketches should be positive")
	}
	if probePolicy != ProbeCyclicNext && probePolicy != ProbeRandomOther {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: invalid probe policy")
	}
	if probePolicy == ProbeRandomOther && numSubSketches < 2 {
		return SelfMendingCountMinSketch{}, errors.New("SelfMendingCountMinSketch New: random-other probing requires at least two sub-sketches")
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

	cms := make([]CountMinSketch, numSubSketches)
	for i := 0; i < numSubSketches; i++ {
		cm, err := NewCountMinSketch(row, subCol, seed, global_min_cms_col/numSubSketches)
		if err != nil {
			for j := 0; j < i; j++ {
				_ = cms[j].FreeCountSketch()
			}
			return SelfMendingCountMinSketch{}, err
		}
		cms[i] = cm
	}

	if probePolicy == ProbeCyclicNext {
		probeSeed = 0
	}

	return SelfMendingCountMinSketch{
		probePolicy:            probePolicy,
		probeSeed:              probeSeed,
		row:                    cms[0].Row(),
		subCol:                 cms[0].Col(),
		splitSeed:              splitSeed,
		cm:                     cms,
		unseenSum:              make([]float64, numSubSketches),
		unseenSamples:          make([]uint64, numSubSketches),
		EWMAUnseenAvg:          make([]float64, numSubSketches),
		EWMARelativeUnseenAvg:  make([]float64, numSubSketches),
		ewmaRelativeUnseenZero: make([]float64, numSubSketches),
		insertedElements:       make([]uint64, numSubSketches),
		relativeUnseenSum:      make([]float64, numSubSketches),
		totalInsertedElements:  0,
		totalInsertedMass:      0,
		totalEWMAUnseenAvg:     0,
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
	m := (h ^ (uint64(s.splitSeed) * goldenRatio64)) * splitMixMultiplier
	return int((m >> 32) % uint64(len(s.cm)))
}

func (s SelfMendingCountMinSketch) splitIndex(key string) int {
	return s.splitFromHash(s.cm[0].baseHash(key))
}

func (s SelfMendingCountMinSketch) nextSketchIndex(idx int) int {
	return (idx + 1) % len(s.cm)
}

func randomOtherSketchIndex(h, seed, sequence uint64, source, count int) int {
	// SplitMix64-style finalization gives each observation a reproducible,
	// well-distributed choice, including repeated observations of the same key.
	z := h ^ seed ^ ((sequence + 1) * goldenRatio64)
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	z ^= z >> 31

	target := int(z % uint64(count-1))
	if target >= source {
		target++
	}
	return target
}

func (s *SelfMendingCountMinSketch) probeSketchIndex(h uint64, source int) int {
	if s.probePolicy == ProbeRandomOther {
		target := randomOtherSketchIndex(
			h, s.probeSeed, s.probeSequence, source, len(s.cm),
		)
		s.probeSequence++
		return target
	}
	return s.nextSketchIndex(source)
}

func (s *SelfMendingCountMinSketch) SelfMendingCMProcessing(key string, delta float64) {
	// Hash the key exactly once; derive the split and every row column from it.
	h := s.cm[0].baseHash(key)
	idx := s.splitFromHash(h)
	probeIdx := s.probeSketchIndex(h, idx)

	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	// All sub-sketches share the seed and width, so these columns are valid for
	// both cm[idx] (where we insert) and cm[probeIdx] (which we probe for the unseen
	// error) without rehashing.
	s.cm[idx].positionFromBase(h, pos)
	s.cm[idx].cmProcessingAtPositions(pos, delta)
	s.insertedElements[idx]++
	s.totalInsertedElements++
	// CMS's additive error envelope is measured against ||a||_1. For the usual
	// non-negative stream this is simply sum(delta); using the magnitude keeps
	// the normalization meaningful for callers that nevertheless pass signed
	// updates (although the classic one-sided CMS guarantee no longer applies).
	s.totalInsertedMass += AbsFloat64(delta)

	// Probe the sibling sub-sketch (which has not seen this key) for the phantom
	// mass at these positions: the self-measured unseen error. It is expressed in
	// whatever unit this sketch accumulates, which is exactly the unit of the
	// eps*||a||_1 error envelope -- insertion counts for a frequency sketch, value
	// mass for a sum sketch.
	unseenError := s.cm[probeIdx].estimate(pos)

	// General unseen error.
	s.unseenSum[probeIdx] += unseenError
	s.unseenSamples[probeIdx]++

	s.EWMAUnseenAvg[probeIdx] =
		updateEWMA(s.EWMAUnseenAvg[probeIdx], unseenError, s.unseenSamples[probeIdx])

	// Keep the chronological EWMA on the same first-sample-initialized
	// definition as every per-sketch EWMA.
	s.totalEWMAUnseenAvg =
		updateEWMA(s.totalEWMAUnseenAvg, unseenError, s.totalInsertedElements)

	// Relative unseen error, normalized by the L1 mass inserted into the entire
	// self-mending structure so far. For a frequency sketch delta=1, so this is
	// identical to normalization by the insertion count; for a sum sketch it is
	// unit-invariant across workloads with different value scales.
	relativeUnseenError := 0.0
	if s.totalInsertedMass > 0 {
		relativeUnseenError = AbsFloat64(unseenError) / s.totalInsertedMass
	}

	s.relativeUnseenSum[probeIdx] += relativeUnseenError
	if s.unseenSamples[probeIdx] == 1 {
		s.EWMARelativeUnseenAvg[probeIdx] = relativeUnseenError
	} else {
		s.EWMARelativeUnseenAvg[probeIdx] =
			EWMAUnseenAlpha*relativeUnseenError +
				(1-EWMAUnseenAlpha)*s.EWMARelativeUnseenAvg[probeIdx]
	}
	s.ewmaRelativeUnseenZero[probeIdx] =
		EWMAUnseenAlpha*relativeUnseenError +
			(1-EWMAUnseenAlpha)*s.ewmaRelativeUnseenZero[probeIdx]
}

// RangeEstimate scores key across sketches without merging them.
//
// Merge widens every sketch to the widest and adds the cells; Expand *copies* a
// key's cell into its widened position, so a key's cell value survives widening.
// The sketches also share a seed, split seed and row count, so key routes to the
// same sub-sketch in each. Therefore the merged cell at key's positions is
// exactly the per-window sum, and
//
//	Estimate_merged(key) = min_r  sum_w  cell_w[r][pos_w(key, r)]
//
// which this computes directly: the key is hashed once, and each sketch only
// recomputes its own columns (a few multiplies per row). No clone, no Expand, no
// allocation, and nothing to free.
//
// Cost is O(len(sketches) * row) per key, against Merge's O(len(sketches) * row *
// col) regardless of how many keys are scored. Prefer this while the number of
// keys is well below col -- which is the heavy-hitters case, since the same keys
// dominate every window and their union barely grows with the window count.
//
// It returns 0 for an empty slice. All sketches must be mergeable with each other
// (same row, seed, split seed and sub-sketch count); RangeEstimate does not check,
// because its callers hold sketches from one series, which always are.
func RangeEstimate(key string, sketches []SelfMendingCountMinSketch) float64 {
	if len(sketches) == 0 {
		return 0
	}
	row := sketches[0].row
	h := sketches[0].cm[0].baseHash(key)
	idx := sketches[0].splitFromHash(h)

	var accBuf [CM_ROW_NO]float64
	var posBuf [CM_ROW_NO]int
	acc, pos := accBuf[:row], posBuf[:row]

	for i := range sketches {
		sub := sketches[i].cm[idx]
		sub.positionFromBase(h, pos)
		sub.addRowCells(pos, acc)
	}

	// The same min-magnitude, signed estimator CountMinSketch.estimate uses.
	res := math.MaxFloat64
	best := 0
	for r := 0; r < row; r++ {
		if a := AbsFloat64(acc[r]); a < res {
			res, best = a, r
		}
	}
	return acc[best]
}

// EstimateString returns key's estimate under whatever this sketch accumulates.
func (s SelfMendingCountMinSketch) EstimateString(key string) float64 {
	// Same single-hash path as insert: one base hash drives both split and columns.
	h := s.cm[0].baseHash(key)
	idx := s.splitFromHash(h)
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.cm[idx].positionFromBase(h, pos)
	return s.cm[idx].estimate(pos)
}

func (s SelfMendingCountMinSketch) EstimateStringWithUnseenError(key string) (estimate float64, avgUnseenError float64) {
	idx := s.splitIndex(key)
	return s.cm[idx].EstimateString(key), s.AvgUnseenError(idx)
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

func (s SelfMendingCountMinSketch) AvgRelativeUnseenError(sketchIndex int) float64 {
	if !s.validSketchIndex(sketchIndex) || s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.relativeUnseenSum[sketchIndex] / float64(s.unseenSamples[sketchIndex])
}

func (s SelfMendingCountMinSketch) EWMARelativeUnseenError(sketchIndex int) float64 {
	if !s.validSketchIndex(sketchIndex) || s.unseenSamples[sketchIndex] == 0 {
		return 0
	}
	return s.EWMARelativeUnseenAvg[sketchIndex]
}

func (s SelfMendingCountMinSketch) WeightedAvgUnseenError() float64 {
	var totalSamples uint64
	var unseenTotalSum float64

	for i := range s.cm {
		samples := s.unseenSamples[i]
		if samples == 0 {
			continue
		}
		totalSamples += samples
		unseenTotalSum += s.unseenSum[i]
	}
	if totalSamples == 0 {
		return 0
	}
	return unseenTotalSum / float64(totalSamples)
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

func (s SelfMendingCountMinSketch) TotalEWMAUnseenError() float64 {
	if s.totalInsertedElements == 0 {
		return 0
	}
	return s.totalEWMAUnseenAvg
}

func (s SelfMendingCountMinSketch) WeightedAvgRelativeUnseenError() float64 {
	var totalRelativeError float64
	var totalSamples uint64

	for i := range s.cm {
		totalRelativeError += s.relativeUnseenSum[i]
		totalSamples += s.unseenSamples[i]
	}

	if totalSamples == 0 {
		return 0
	}
	return totalRelativeError / float64(totalSamples)
}

func (s SelfMendingCountMinSketch) WeightedAvgEWMARelativeUnseenError() float64 {
	var weightedSum float64
	var totalSamples uint64

	for i := range s.cm {
		samples := s.unseenSamples[i]
		if samples == 0 {
			continue
		}
		weightedSum += s.EWMARelativeUnseenError(i) * float64(samples)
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
		len(s.EWMAUnseenAvg) != len(s.cm) ||
		len(s.EWMARelativeUnseenAvg) != len(s.cm) ||
		len(s.ewmaRelativeUnseenZero) != len(s.cm) ||
		len(s.insertedElements) != len(s.cm) ||
		len(s.relativeUnseenSum) != len(s.cm) {
		return SelfMendingCountMinSketch{},
			errors.New("self_mending: cannot clone malformed SelfMendingCountMinSketch")
	}

	globalMinCMSCol := s.cm[0].global_min_col * len(s.cm)
	totalCol := s.subCol * len(s.cm)

	// TODO - This invocation induces an unnecessary allocation (of the underlying sub-sketches)!!!
	clone, err := NewSelfMeasuringCountMinSketchWithProbePolicy(
		s.row,
		totalCol,
		len(s.cm),
		s.cm[0].seed,
		s.splitSeed,
		globalMinCMSCol,
		s.probePolicy,
		s.probeSeed,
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
		clone.EWMARelativeUnseenAvg[i] = s.EWMARelativeUnseenAvg[i]
		clone.ewmaRelativeUnseenZero[i] = s.ewmaRelativeUnseenZero[i]
		clone.insertedElements[i] = s.insertedElements[i]
		clone.relativeUnseenSum[i] = s.relativeUnseenSum[i]
	}
	clone.totalInsertedElements = s.totalInsertedElements
	clone.totalInsertedMass = s.totalInsertedMass
	clone.totalEWMAUnseenAvg = s.totalEWMAUnseenAvg
	clone.probeSequence = s.probeSequence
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
