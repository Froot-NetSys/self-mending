package self_mending

import (
	"errors"
	"math/rand"
)

// RandomProbeSelfMendingCountMinSketch owns one CMS and estimates its unseen
// error by probing one independently random counter in every row.
type RandomProbeSelfMendingCountMinSketch struct {
	row int
	col int

	cm  CountMinSketch
	rng *rand.Rand

	unseenSum         float64
	unseenSamples     uint64
	ewmaUnseenAvg     float64
	relativeUnseenSum float64

	insertedElements  uint64
	totalInsertedMass float64
}

func NewRandomProbeSelfMendingCountMinSketch(
	row int,
	col int,
	seed uint64,
	randomSeed int64,
	globalMinCMSCol int,
) (*RandomProbeSelfMendingCountMinSketch, error) {
	cm, err := NewCountMinSketch(
		row,
		col,
		seed,
		globalMinCMSCol,
	)
	if err != nil {
		return nil, err
	}

	// At least two columns are required because every random probe must
	// exclude the key's actual column.
	if cm.Col() < 2 {
		_ = cm.FreeCountSketch()
		return nil, errors.New(
			"random-probe self-mending CMS requires at least two columns",
		)
	}

	return &RandomProbeSelfMendingCountMinSketch{
		row: cm.Row(),
		col: cm.Col(),
		cm:  cm,
		rng: rand.New(rand.NewSource(randomSeed)),
	}, nil
}

func (s *RandomProbeSelfMendingCountMinSketch) randomProbePositions(
	actualPositions []int,
	probePositions []int,
) {
	for row := 0; row < s.row; row++ {
		// Draw uniformly from [0, col-1), then skip the actual column.
		probeCol := s.rng.Intn(s.col - 1)
		if probeCol >= actualPositions[row] {
			probeCol++
		}

		probePositions[row] = probeCol
	}
}

func (s *RandomProbeSelfMendingCountMinSketch) SelfMendingCMProcessing(
	key string,
	delta float64,
) {
	// Derive the key's real insertion columns.
	h := s.cm.baseHash(key)

	var actualBuf [CM_ROW_NO]int
	actualPositions := actualBuf[:s.row]
	s.cm.positionFromBase(h, actualPositions)

	// Generate one independent random probe for each row.
	var probeBuf [CM_ROW_NO]int
	probePositions := probeBuf[:s.row]
	s.randomProbePositions(actualPositions, probePositions)

	// Match the regular self-mending timing: apply the arriving update and
	// advance the total before recording this arrival's unseen-error sample.
	// Every probe column differs from the key's actual column in the same row,
	// so this insertion cannot change the sampled counters.
	s.cm.cmProcessingAtPositions(actualPositions, delta)
	s.insertedElements++
	s.totalInsertedMass += AbsFloat64(delta)

	// For nonnegative CMS counters, estimate() returns the minimum counter
	// among the supplied row positions.
	unseenError := s.cm.estimate(probePositions)

	// Normalize against the total after including the arriving element, matching
	// the regular self-mending implementation.
	relativeUnseenError := 0.0
	if s.totalInsertedMass > 0 {
		relativeUnseenError = AbsFloat64(unseenError) / s.totalInsertedMass
	}

	s.unseenSum += unseenError
	s.relativeUnseenSum += relativeUnseenError
	s.unseenSamples++

	if s.unseenSamples == 1 {
		s.ewmaUnseenAvg = unseenError
	} else {
		s.ewmaUnseenAvg =
			EWMAUnseenAlpha*unseenError +
				(1-EWMAUnseenAlpha)*s.ewmaUnseenAvg
	}
}

func (s *RandomProbeSelfMendingCountMinSketch) EstimateString(
	key string,
) float64 {
	return s.cm.EstimateString(key)
}

func (s *RandomProbeSelfMendingCountMinSketch) AvgUnseenError() float64 {
	if s.unseenSamples == 0 {
		return 0
	}

	return s.unseenSum / float64(s.unseenSamples)
}

func (s *RandomProbeSelfMendingCountMinSketch) EWMAUnseenError() float64 {
	if s.unseenSamples == 0 {
		return 0
	}

	return s.ewmaUnseenAvg
}

func (s *RandomProbeSelfMendingCountMinSketch) AvgRelativeUnseenError() float64 {
	if s.unseenSamples == 0 {
		return 0
	}

	return s.relativeUnseenSum / float64(s.unseenSamples)
}

func (s *RandomProbeSelfMendingCountMinSketch) UnseenSamples() uint64 {
	return s.unseenSamples
}

func (s *RandomProbeSelfMendingCountMinSketch) InsertedElements() uint64 {
	return s.insertedElements
}

func (s *RandomProbeSelfMendingCountMinSketch) Row() int {
	return s.row
}

func (s *RandomProbeSelfMendingCountMinSketch) Col() int {
	return s.col
}

func (s *RandomProbeSelfMendingCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}

	return s.cm.FreeCountSketch()
}
