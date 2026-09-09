package self_mending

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

// FreeCountSketch releases the paired sketch's pooled storage. It is safe to
// call on a nil sketch or more than once.
func (s *PairedSelfMendingCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}
	return s.groupedSelfMendingCountMinSketch.FreeCountSketch()
}

// FreeCountSketch releases the cyclic sketch's pooled storage. It is safe to
// call on a nil sketch or more than once.
func (s *CyclicInterleavedSelfMendingCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}
	return s.groupedSelfMendingCountMinSketch.FreeCountSketch()
}

// FreeCountSketch releases the round-robin sketch's pooled storage. It is safe
// to call on a nil sketch or more than once.
func (s *RoundRobinInterleavedSelfMendingCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}
	return s.groupedSelfMendingCountMinSketch.FreeCountSketch()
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
