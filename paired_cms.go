package self_mending

import (
	"errors"
	"fmt"
	"math"

	"github.com/cespare/xxhash/v2"
)

var ErrPairedCMSNotImplementedMethod = errors.New("paired CMS method is not implemented")

// PairedCountMinSketch stores two Count-Min Sketches with identical geometry.
//
// Logical cell i occupies two adjacent float64 values:
//
//	pages[(2*i)>>pageShift][(2*i)&pageMask+0] // lane 0
//	pages[(2*i)>>pageShift][(2*i)&pageMask+1] // lane 1
//
// pageSizeFloats is even, and every pair starts at an even offset, so a pair
// never crosses a page boundary.
//
// PairedCountMinSketch is not safe for concurrent writes.
type PairedCountMinSketch struct {
	row   int
	col   int
	n     int // number of logical interleaved cells: row*col
	lanes int

	seed  uint64
	pages [][]float64

	min_time int64
	max_time int64

	global_min_col  int
	index_base_size int
	index_base_bits uint
	routing_depth   uint
}

// col is the number of columns in each lane.
func NewPairedCountMinSketch(
	row int,
	col int,
	seed uint64,
	globalMinCol int,
) (*PairedCountMinSketch, error) {
	return newInterleavedCountMinSketch(
		row, col, 2, seed, globalMinCol,
	)
}

// newInterleavedCountMinSketch constructs a CMS whose corresponding logical
// cells contain lanes adjacent counters. The exported paired constructor above
// remains the two-lane specialization.
func newInterleavedCountMinSketch(
	row int,
	col int,
	lanes int,
	seed uint64,
	globalMinCol int,
) (*PairedCountMinSketch, error) {
	if row <= 0 || col <= 0 {
		return nil, errors.New(
			"PairedCountMinSketch New: row and col must be positive",
		)
	}
	if lanes < 2 {
		return nil, errors.New(
			"PairedCountMinSketch New: lanes must be at least two",
		)
	}
	if globalMinCol <= 0 {
		return nil, errors.New(
			"PairedCountMinSketch New: globalMinCol must be positive",
		)
	}
	if globalMinCol > CM_COL_NO {
		return nil, errors.New(
			"PairedCountMinSketch New: globalMinCol exceeds maximum columns",
		)
	}

	if globalMinCol > col {
		col = globalMinCol
	}
	if row > CM_ROW_NO {
		row = CM_ROW_NO
	}
	if col > CM_COL_NO {
		col = CM_COL_NO
	}

	indexBaseSize, indexBaseBits :=
		indexLevel(col, globalMinCol)

	n := row * col
	physicalCells := lanes * n
	numberOfPages :=
		(physicalCells + pageSizeFloats - 1) >> pageShift

	pages := pageTablePool.Get()[:0]
	for range numberOfPages {
		page := pagePool.Get()
		clear(page)
		pages = append(pages, page)
	}

	return &PairedCountMinSketch{
		row:             row,
		col:             col,
		n:               n,
		lanes:           lanes,
		seed:            seed,
		pages:           pages,
		global_min_col:  globalMinCol,
		index_base_size: indexBaseSize,
		index_base_bits: indexBaseBits,
		routing_depth:   routingDepth(globalMinCol),
	}, nil
}

func (s *PairedCountMinSketch) Row() int {
	return s.row
}

func (s *PairedCountMinSketch) Col() int {
	return s.col
}

func (s *PairedCountMinSketch) MinTime() int64 {
	return s.min_time
}

func (s *PairedCountMinSketch) MaxTime() int64 {
	return s.max_time
}

func (s *PairedCountMinSketch) SetTimeRange(
	minTime int64,
	maxTime int64,
) {
	s.min_time = minTime
	s.max_time = maxTime
}

func (s *PairedCountMinSketch) validateLane(lane int) {
	if lane < 0 || lane >= s.lanes {
		panic("PairedCountMinSketch: lane is outside the interleaved group")
	}
}

func (s *PairedCountMinSketch) baseHash(key string) uint64 {
	return xxhash.Sum64String(key) ^ s.seed
}

func (s *PairedCountMinSketch) columnFromHash(
	hash uint64,
) int {
	offset := int(hash % uint64(s.global_min_col))

	baseSegment := int(routingSegment(
		hash,
		s.index_base_bits,
		s.routing_depth,
	))
	baseIndex :=
		baseSegment*s.global_min_col + offset

	if s.col == s.index_base_size {
		return baseIndex
	}

	expandedSegment := int(routingSegment(
		hash,
		s.index_base_bits+1,
		s.routing_depth,
	))
	expandedIndex :=
		expandedSegment*s.global_min_col + offset

	if expandedIndex >= s.index_base_size &&
		expandedIndex < s.col {
		return expandedIndex
	}

	return baseIndex
}

func (s *PairedCountMinSketch) positionFromBase(
	hash uint64,
	positions []int,
) {
	for row := 0; row < s.row; row++ {
		rowHash :=
			(hash ^ rowMul[row]) * rowMul[row]

		positions[row] =
			s.columnFromHash(rowHash >> 32)
	}
}

func (s *PairedCountMinSketch) position(
	key string,
	positions []int,
) {
	s.positionFromBase(s.baseHash(key), positions)
}

// interleavedCell returns the page and offset for one lane of a logical cell.
func (s *PairedCountMinSketch) interleavedCell(
	logicalIndex int,
	lane int,
) ([]float64, int) {
	physicalIndex := logicalIndex*s.lanes + lane

	return s.pages[physicalIndex>>pageShift],
		physicalIndex & pageMask
}

func (s *PairedCountMinSketch) cmProcessingAtPositions(
	positions []int,
	lane int,
	delta float64,
) {
	s.validateLane(lane)

	rowBase := 0
	for row := 0; row < s.row; row++ {
		logicalIndex := rowBase + positions[row]
		page, offset :=
			s.interleavedCell(logicalIndex, lane)

		page[offset] += delta
		rowBase += s.col
	}
}

// updateAndEstimateOtherAtPositions is the optimized self-mending operation.
//
// Each row performs one page-table lookup, accesses both adjacent counters,
// updates the selected lane, and incorporates the partner lane into the
// minimum-magnitude estimate.
func (s *PairedCountMinSketch) updateAndEstimateOtherAtPositions(
	positions []int,
	lane int,
	delta float64,
) float64 {
	return s.updateAndEstimateAtPositions(
		positions, lane, lane^1, delta,
	)
}

// updateAndEstimateAtPositions updates one lane and estimates another lane at
// the corresponding row positions. When the complete lane group is contained
// in one page, each row needs only one page-table lookup.
func (s *PairedCountMinSketch) updateAndEstimateAtPositions(
	positions []int,
	updateLane int,
	estimateLane int,
	delta float64,
) float64 {
	/*s.validateLane(updateLane)
	s.validateLane(estimateLane)
	if updateLane == estimateLane {
		panic("PairedCountMinSketch: update and estimate lanes must differ")
	}*/

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.row; row++ {
		logicalIndex := rowBase + positions[row]
		groupBase := logicalIndex * s.lanes
		groupOffset := groupBase & pageMask

		var otherValue float64
		if groupOffset+s.lanes <= pageSizeFloats {
			page := s.pages[groupBase>>pageShift]
			otherValue = page[groupOffset+estimateLane]
			page[groupOffset+updateLane] += delta
		} else {
			// Arbitrary lane counts can straddle a page. Keep those uncommon
			// groups correct with independent counter resolution.
			updatePage, updateOffset :=
				s.interleavedCell(logicalIndex, updateLane)
			estimatePage, estimateOffset :=
				s.interleavedCell(logicalIndex, estimateLane)
			otherValue = estimatePage[estimateOffset]
			updatePage[updateOffset] += delta
		}

		if magnitude := AbsFloat64(otherValue); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = otherValue
		}

		rowBase += s.col
	}

	return best
}

func (s *PairedCountMinSketch) estimateAtPositions(
	positions []int,
	lane int,
) float64 {
	s.validateLane(lane)

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.row; row++ {
		logicalIndex := rowBase + positions[row]
		page, offset :=
			s.interleavedCell(logicalIndex, lane)

		value := page[offset]
		if magnitude := AbsFloat64(value); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = value
		}

		rowBase += s.col
	}

	return best
}

// CMProcessing adds delta to the selected lane.
func (s *PairedCountMinSketch) CMProcessing(
	key string,
	lane int,
	delta float64,
) {
	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]

	s.position(key, positions)
	s.cmProcessingAtPositions(positions, lane, delta)
}

// UpdateAndEstimateOther adds delta to lane and returns the estimate at the
// corresponding positions in the partner lane. The key is hashed only once.
func (s *PairedCountMinSketch) UpdateAndEstimateOther(
	key string,
	lane int,
	delta float64,
) float64 {
	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]

	s.position(key, positions)

	return s.updateAndEstimateOtherAtPositions(
		positions,
		lane,
		delta,
	)
}

func (s *PairedCountMinSketch) EstimateString(
	key string,
	lane int,
) float64 {
	var positionBuffer [CM_ROW_NO]int
	positions := positionBuffer[:s.row]

	s.position(key, positions)
	return s.estimateAtPositions(positions, lane)
}

func (s *PairedCountMinSketch) FreeCountSketch() error {
	if s == nil {
		return nil
	}

	for i := range s.pages {
		if s.pages[i] != nil {
			pagePool.Put(s.pages[i])
			s.pages[i] = nil
		}
	}

	if s.pages != nil {
		pageTablePool.Put(s.pages[:0])
		s.pages = nil
	}

	return nil
}

func (s *PairedCountMinSketch) Expand(
	additionalSize int,
) error {
	return fmt.Errorf("%w: Expand(%d)", ErrPairedCMSNotImplementedMethod, additionalSize)
}

func (s *PairedCountMinSketch) Clone() (
	PairedCountMinSketch,
	error,
) {
	return PairedCountMinSketch{}, fmt.Errorf("%w: Clone", ErrPairedCMSNotImplementedMethod)
}
