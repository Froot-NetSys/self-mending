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

// updateAndEstimateWithinPageFromHash updates the source at the key's real
// position and estimates the target at a different logical column on the same
// physical page. Successive target probe ordinals cycle through the available
// columns, preventing a repeated key from sampling one target counter forever
// while retaining one page-table lookup per row.
func (s *interleavedCountMinSketch) updateAndEstimateWithinPageFromHash(
	hash uint64,
	updateLane int,
	estimateLane int,
	probeOrdinal uint64,
	delta float64,
) float64 {
	s.validateLane(updateLane)
	s.validateLane(estimateLane)
	if updateLane == estimateLane {
		panic("interleaved CMS: update and estimate lanes must differ")
	}
	if !s.groupsStayWithinPages {
		panic("interleaved CMS: same-page diversification requires page-contained lane groups")
	}

	minimumMagnitude := math.MaxFloat64
	best := 0.0
	rowBase := 0

	for row := 0; row < s.rows; row++ {
		rowHash := (hash ^ rowMul[row]) * rowMul[row]
		updateLogicalIndex := rowBase + s.columnFromHash(rowHash>>32)
		updateGroupBase := updateLogicalIndex * s.lanes
		pageIndex := updateGroupBase >> pageShift

		// Restrict candidates to the source counter's page and the current row.
		// The row clamp matters when a row ends partway through a page.
		firstLogicalIndex := (pageIndex << pageShift) / s.lanes
		if firstLogicalIndex < rowBase {
			firstLogicalIndex = rowBase
		}
		lastLogicalIndex := ((pageIndex + 1) << pageShift) / s.lanes
		rowEnd := rowBase + s.columns
		if lastLogicalIndex > rowEnd {
			lastLogicalIndex = rowEnd
		}

		probeLogicalIndex := updateLogicalIndex
		logicalCellsOnPage := lastLogicalIndex - firstLogicalIndex
		if logicalCellsOnPage > 1 {
			alternativeCount := logicalCellsOnPage - 1
			phase := hashInsertionCount(
				hash^rowMul[row]^uint64(estimateLane)*goldenRatio64,
			) % uint64(alternativeCount)
			probeSlot := int((probeOrdinal + phase) %
				uint64(alternativeCount))
			updateSlot := updateLogicalIndex - firstLogicalIndex
			if probeSlot >= updateSlot {
				probeSlot++
			}
			probeLogicalIndex = firstLogicalIndex + probeSlot
		}

		page := s.pages[pageIndex]
		probePhysicalIndex := probeLogicalIndex*s.lanes + estimateLane
		probedValue := page[probePhysicalIndex&pageMask]
		page[(updateGroupBase+updateLane)&pageMask] += delta

		if magnitude := AbsFloat64(probedValue); magnitude < minimumMagnitude {
			minimumMagnitude = magnitude
			best = probedValue
		}

		rowBase += s.columns
	}

	return best
}

// updateAndEstimateAllOtherFromHash updates one lane and estimates every other
// lane at the same positions. Position derivation is shared by every probe and
// lane groups contained in a page require only one page-table lookup per row.
func (s *interleavedCountMinSketch) updateAndEstimateAllOtherFromHash(
	hash uint64,
	updateLane int,
	delta float64,
	estimates []float64,
) {
	s.validateLane(updateLane)
	if len(estimates) < s.lanes {
		panic("interleaved CMS: all-probe estimate buffer is too small")
	}
	for lane := 0; lane < s.lanes; lane++ {
		estimates[lane] = math.MaxFloat64
	}

	rowBase := 0
	for row := 0; row < s.rows; row++ {
		rowHash := (hash ^ rowMul[row]) * rowMul[row]
		logicalIndex := rowBase + s.columnFromHash(rowHash>>32)
		groupBase := logicalIndex * s.lanes
		groupOffset := groupBase & pageMask

		if groupOffset+s.lanes <= pageSizeFloats {
			page := s.pages[groupBase>>pageShift]
			page[groupOffset+updateLane] += delta
			for lane := 0; lane < s.lanes; lane++ {
				if lane == updateLane {
					continue
				}
				value := page[groupOffset+lane]
				if AbsFloat64(value) < AbsFloat64(estimates[lane]) {
					estimates[lane] = value
				}
			}
		} else {
			updatePhysicalIndex := groupBase + updateLane
			s.pages[updatePhysicalIndex>>pageShift][updatePhysicalIndex&pageMask] += delta
			for lane := 0; lane < s.lanes; lane++ {
				if lane == updateLane {
					continue
				}
				physicalIndex := groupBase + lane
				value := s.pages[physicalIndex>>pageShift][physicalIndex&pageMask]
				if AbsFloat64(value) < AbsFloat64(estimates[lane]) {
					estimates[lane] = value
				}
			}
		}

		rowBase += s.columns
	}
	// Callers skip the source lane; zeroing it avoids exposing the sentinel if
	// the buffer is inspected while debugging.
	estimates[updateLane] = 0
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
