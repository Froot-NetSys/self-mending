package self_mending

import "errors"

// In the aligned scheme, step = level*row + expandedRows. At a level's base
// width, the first expandedRows rows have doubled; the remaining rows have not.
// Keeping this canonical order makes layouts from different windows nested.
func alignedLayout(row, globalMin, step int) (baseWidth, expandedRows, cells int) {
	level := step / row
	expandedRows = step % row
	baseWidth = globalMin << level
	cells = (row + expandedRows) * baseWidth
	return
}

func alignedMaxStep(row, globalMin int) int {
	level := 0
	for width := globalMin; width <= CM_COL_NO/2; width *= 2 {
		level++
	}
	return level * row
}

// alignedStepForRowWidth accepts only a complete aligned level. Mixed-row layouts
// are reached explicitly with ExpandOneRow, never by rounding a constructor size.
func alignedStepForRowWidth(row, globalMin, rowWidth int) (int, error) {
	if rowWidth < globalMin || rowWidth > CM_COL_NO || rowWidth%globalMin != 0 {
		return 0, errors.New("CountMinSketch NewAligned: rowWidth must be globalMin * 2^k within maximum row width")
	}
	ratio := rowWidth / globalMin
	if ratio&(ratio-1) != 0 {
		return 0, errors.New("CountMinSketch NewAligned: rowWidth must be globalMin * 2^k")
	}
	level := 0
	for ratio > 1 {
		ratio >>= 1
		level++
	}
	return level * row, nil
}

// NewAlignedCountMinSketch uses power-of-two multiples of globalMin for each row.
// rowWidth is the number of counters in each row. It must be exactly
// globalMin * 2^k; mixed layouts use ExpandOneRow.
func NewAlignedCountMinSketch(row, rowWidth int, seed uint64, globalMin int) (CountMinSketch, error) {
	if row <= 0 || row > CM_ROW_NO || rowWidth <= 0 || globalMin <= 0 || globalMin > CM_COL_NO {
		return CountMinSketch{}, errors.New("CountMinSketch NewAligned: invalid row, rowWidth, or global minimum")
	}
	step, err := alignedStepForRowWidth(row, globalMin, rowWidth)
	if err != nil {
		return CountMinSketch{}, err
	}
	return newAlignedCountMinSketchAtStep(row, seed, globalMin, step)
}

func newAlignedCountMinSketchAtStep(row int, seed uint64, globalMin int, step int) (CountMinSketch, error) {
	if row <= 0 || row > CM_ROW_NO || globalMin <= 0 || globalMin > CM_COL_NO || step < 0 || step > alignedMaxStep(row, globalMin) {
		return CountMinSketch{}, errors.New("CountMinSketch NewAligned: invalid aligned layout")
	}
	baseWidth, expandedRows, cells := alignedLayout(row, globalMin, step)
	maxWidth := baseWidth
	if expandedRows > 0 {
		maxWidth *= 2
	}
	pages := pageTablePool.Get()[:0]
	for i := 0; i < (cells+pageSizeFloats-1)>>pageShift; i++ {
		p := pagePool.Get()
		clear(p)
		pages = append(pages, p)
	}
	s := CountMinSketch{
		row:            row,
		col:            maxWidth,
		n:              cells,
		seed:           seed,
		pages:          pages,
		global_min_col: globalMin,
		routing_depth:  routingDepth(globalMin),
		aligned:        true,
		alignedStep:    step,
	}
	s.fillAlignedCache()
	return s, nil
}

// fillAlignedCache precomputes, per row, what the insert/estimate hot path would
// otherwise derive from alignedStep with a division and a modulo on every row
// of every call: the row's base cell offset and its routing bit count. Every
// change to alignedStep must call it, or positions and cells go stale.
func (s *CountMinSketch) fillAlignedCache() {
	level := s.alignedStep / s.row
	expandedRows := s.alignedStep % s.row
	for r := 0; r < s.row; r++ {
		s.alignedRowBase[r], _ = s.rowLayout(r)
		s.alignedRowBits[r] = uint(level)
		if r < expandedRows {
			s.alignedRowBits[r]++
		}
	}
}

func (s CountMinSketch) rowLayout(r int) (base, width int) {
	if !s.aligned {
		return r * s.col, s.col
	}
	baseWidth, expandedRows, _ := alignedLayout(s.row, s.global_min_col, s.alignedStep)
	base = (r + min(r, expandedRows)) * baseWidth
	width = baseWidth
	if r < expandedRows {
		width *= 2
	}
	return
}

// CellCount reports the number of logical counters, excluding page tail space.
func (s CountMinSketch) CellCount() int { return s.n }

// AlignedStep reports the aligned scheme's expansion step and whether it is enabled.
func (s CountMinSketch) AlignedStep() (int, bool) { return s.alignedStep, s.aligned }

// ExpandOneRow doubles the next row in the aligned scheme. It preserves every
// counter's value at the new hash location immediately after expansion.
func (s *CountMinSketch) ExpandOneRow() error {
	if !s.aligned {
		return errors.New("CountMinSketch ExpandOneRow: aligned scheme required")
	}
	return s.expandAlignedToStep(s.alignedStep + 1)
}

func (s *CountMinSketch) expandAlignedToStep(target int) error {
	if !s.aligned || target < s.alignedStep || target > alignedMaxStep(s.row, s.global_min_col) {
		return errors.New("CountMinSketch aligned expansion: invalid target step")
	}
	if target == s.alignedStep {
		return nil
	}
	baseWidth, expandedRows, newN := alignedLayout(s.row, s.global_min_col, target)
	newPages := pageTablePool.Get()[:0]
	for i := 0; i < (newN+pageSizeFloats-1)>>pageShift; i++ {
		p := pagePool.Get()
		clear(p)
		newPages = append(newPages, p)
	}
	for r := 0; r < s.row; r++ {
		oldBase, oldWidth := s.rowLayout(r)
		newBase := (r + min(r, expandedRows)) * baseWidth
		newWidth := baseWidth
		if r < expandedRows {
			newWidth *= 2
		}
		for c := 0; c < newWidth; c++ {
			oldIndex := oldBase + c%oldWidth
			newIndex := newBase + c
			newPages[newIndex>>pageShift][newIndex&pageMask] = s.pages[oldIndex>>pageShift][oldIndex&pageMask]
		}
	}
	for i := range s.pages {
		pagePool.Put(s.pages[i])
		s.pages[i] = nil
	}
	pageTablePool.Put(s.pages[:0])
	s.pages = newPages
	s.n = newN
	s.alignedStep = target
	s.fillAlignedCache()
	s.col = baseWidth
	if expandedRows > 0 {
		s.col *= 2
	}
	return nil
}
