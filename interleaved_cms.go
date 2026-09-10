package self_mending

import (
	"errors"
	"math"

	"github.com/cespare/xxhash/v2"
)

// interleavedCountMinSketch stores two or more Count-Min Sketch lanes with
// identical geometry. It is the storage engine behind the public paired and
// grouped self-mending sketches.
//
// The lanes for logical cell i occupy adjacent float64 values:
//
//	physicalIndex = i*lanes + lane
//
// Two-lane pairs never cross a page boundary. Wider groups may cross one, and
// the update path handles that case by resolving the counters independently.
// This type is not safe for concurrent writes.
type interleavedCountMinSketch struct {
	rows    int
	columns int
	lanes   int
	// When lanes divides the page size, every lane group ends before or at a
	// page boundary, so the hot path can skip its per-row boundary check.
	groupsStayWithinPages bool

	seed  uint64
	pages [][]float64

	globalMinColumn     int
	globalMinColumnMask uint64
	globalMinPowerOfTwo bool
	indexBaseSize       int
	indexBaseBits       uint
	routingDepth        uint
}

// newInterleavedCountMinSketch constructs a CMS whose corresponding logical
// cells contain adjacent lane counters.
func newInterleavedCountMinSketch(
	row int,
	col int,
	lanes int,
	seed uint64,
	globalMinCol int,
) (*interleavedCountMinSketch, error) {
	if row <= 0 || col <= 0 {
		return nil, errors.New(
			"interleaved CMS: row and col must be positive",
		)
	}
	if lanes < 2 {
		return nil, errors.New(
			"interleaved CMS: lanes must be at least two",
		)
	}
	if globalMinCol <= 0 {
		return nil, errors.New(
			"interleaved CMS: globalMinCol must be positive",
		)
	}
	if globalMinCol > CM_COL_NO {
		return nil, errors.New(
			"interleaved CMS: globalMinCol exceeds maximum columns",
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
	globalMinPowerOfTwo := globalMinCol&(globalMinCol-1) == 0

	n := row * col
	if lanes > math.MaxInt/n || lanes*n > math.MaxInt-(pageSizeFloats-1) {
		return nil, errors.New("interleaved CMS: dimensions exceed addressable memory")
	}
	physicalCells := lanes * n
	numberOfPages := (physicalCells + pageSizeFloats - 1) >> pageShift

	pages := pageTablePool.Get()[:0]
	for range numberOfPages {
		page := pagePool.Get()
		clear(page)
		pages = append(pages, page)
	}

	return &interleavedCountMinSketch{
		rows:                  row,
		columns:               col,
		lanes:                 lanes,
		groupsStayWithinPages: lanes <= pageSizeFloats && pageSizeFloats%lanes == 0,
		seed:                  seed,
		pages:                 pages,
		globalMinColumn:       globalMinCol,
		globalMinColumnMask:   uint64(globalMinCol - 1),
		globalMinPowerOfTwo:   globalMinPowerOfTwo,
		indexBaseSize:         indexBaseSize,
		indexBaseBits:         indexBaseBits,
		routingDepth:          routingDepth(globalMinCol),
	}, nil
}

func (s *interleavedCountMinSketch) rowCount() int {
	return s.rows
}

func (s *interleavedCountMinSketch) columnCount() int {
	return s.columns
}

func (s *interleavedCountMinSketch) validateLane(lane int) {
	if lane < 0 || lane >= s.lanes {
		panic("interleaved CMS: lane is outside the interleaved group")
	}
}

func (s *interleavedCountMinSketch) baseHash(key string) uint64 {
	return xxhash.Sum64String(key) ^ s.seed
}

func (s *interleavedCountMinSketch) columnOffset(hash uint64) int {
	if s.globalMinPowerOfTwo {
		return int(hash & s.globalMinColumnMask)
	}
	return int(hash % uint64(s.globalMinColumn))
}

func (s *interleavedCountMinSketch) columnFromHash(hash uint64) int {
	offset := s.columnOffset(hash)

	baseSegment := int(routingSegment(
		hash,
		s.indexBaseBits,
		s.routingDepth,
	))
	baseIndex := baseSegment*s.globalMinColumn + offset

	if s.columns == s.indexBaseSize {
		return baseIndex
	}

	expandedSegment := int(routingSegment(
		hash,
		s.indexBaseBits+1,
		s.routingDepth,
	))
	expandedIndex := expandedSegment*s.globalMinColumn + offset

	if expandedIndex >= s.indexBaseSize && expandedIndex < s.columns {
		return expandedIndex
	}

	return baseIndex
}

func (s *interleavedCountMinSketch) positionFromBase(
	hash uint64,
	positions []int,
) {
	for row := 0; row < s.rows; row++ {
		rowHash := (hash ^ rowMul[row]) * rowMul[row]

		positions[row] = s.columnFromHash(rowHash >> 32)
	}
}

// interleavedCell returns the page and offset for one lane of a logical cell.
func (s *interleavedCountMinSketch) interleavedCell(
	logicalIndex int,
	lane int,
) ([]float64, int) {
	physicalIndex := logicalIndex*s.lanes + lane

	return s.pages[physicalIndex>>pageShift], physicalIndex & pageMask
}

func (s *interleavedCountMinSketch) cmProcessingAtPositions(
	positions []int,
	lane int,
	delta float64,
) {
	s.validateLane(lane)

	rowBase := 0
	for row := 0; row < s.rows; row++ {
		logicalIndex := rowBase + positions[row]
		page, offset := s.interleavedCell(logicalIndex, lane)

		page[offset] += delta
		rowBase += s.columns
	}
}

// updateAndEstimateFromHash deliberately combines column derivation and
// counter access in one loop. Although keeping those phases separate can look
// cleaner, the positions are consumed exactly once on this hot path; fusing
// them avoids writing and rereading a temporary [CM_ROW_NO]int buffer.
func (s *interleavedCountMinSketch) updateAndEstimateFromHash(
	hash uint64,
	updateLane int,
	estimateLane int,
	delta float64,
) float64 {
	s.validateLane(updateLane)
	s.validateLane(estimateLane)
	if updateLane == estimateLane {
		panic("interleaved CMS: update and estimate lanes must differ")
	}
	if !s.groupsStayWithinPages {
		panic("interleaved CMS: page-straddling lane groups are not implemented")
	}

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.rows; row++ {
		rowHash := (hash ^ rowMul[row]) * rowMul[row]
		logicalIndex := rowBase + s.columnFromHash(rowHash>>32)
		groupBase := logicalIndex * s.lanes
		groupOffset := groupBase & pageMask
		page := s.pages[groupBase>>pageShift]

		probedValue := page[groupOffset+estimateLane]
		page[groupOffset+updateLane] += delta

		if magnitude := AbsFloat64(probedValue); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = probedValue
		}

		rowBase += s.columns
	}

	return best
}

// updateAndEstimateAtPositions updates one lane and estimates another lane at
// the corresponding row positions. When the complete lane group is contained
// in one page, each row needs only one page-table lookup.
func (s *interleavedCountMinSketch) updateAndEstimateAtPositions(
	positions []int,
	updateLane int,
	estimateLane int,
	delta float64,
) float64 {
	s.validateLane(updateLane)
	s.validateLane(estimateLane)
	if updateLane == estimateLane {
		panic("interleaved CMS: update and estimate lanes must differ")
	}

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.rows; row++ {
		logicalIndex := rowBase + positions[row]
		groupBase := logicalIndex * s.lanes
		groupOffset := groupBase & pageMask

		var probedValue float64
		if groupOffset+s.lanes <= pageSizeFloats {
			page := s.pages[groupBase>>pageShift]
			probedValue = page[groupOffset+estimateLane]
			page[groupOffset+updateLane] += delta
		} else {
			// Arbitrary lane counts can straddle a page. Keep those uncommon
			// groups correct with independent counter resolution.
			updatePage, updateOffset :=
				s.interleavedCell(logicalIndex, updateLane)
			estimatePage, estimateOffset :=
				s.interleavedCell(logicalIndex, estimateLane)
			probedValue = estimatePage[estimateOffset]
			updatePage[updateOffset] += delta
		}

		if magnitude := AbsFloat64(probedValue); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = probedValue
		}

		rowBase += s.columns
	}

	return best
}

// estimateFromHash fuses row-position derivation with the one-time counter
// lookup for the same reason as updateAndEstimateFromHash.
func (s *interleavedCountMinSketch) estimateFromHash(
	hash uint64,
	lane int,
) float64 {
	s.validateLane(lane)

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.rows; row++ {
		rowHash := (hash ^ rowMul[row]) * rowMul[row]
		logicalIndex := rowBase + s.columnFromHash(rowHash>>32)
		page, offset := s.interleavedCell(logicalIndex, lane)

		value := page[offset]
		if magnitude := AbsFloat64(value); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = value
		}

		rowBase += s.columns
	}

	return best
}

func (s *interleavedCountMinSketch) estimateAtPositions(
	positions []int,
	lane int,
) float64 {
	s.validateLane(lane)

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.rows; row++ {
		logicalIndex := rowBase + positions[row]
		page, offset := s.interleavedCell(logicalIndex, lane)

		value := page[offset]
		if magnitude := AbsFloat64(value); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = value
		}

		rowBase += s.columns
	}

	return best
}

func (s *interleavedCountMinSketch) release() {
	if s == nil {
		return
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

}
