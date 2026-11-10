package self_mending

import (
	"errors"
	"math"

	"github.com/cespare/xxhash/v2"
)

// CountMinSketch is a Count-Min Sketch over ONE accumulator, whose cells are
// stored in a flat, page-backed array (see utils.go) so the backing memory can be
// recycled across windows of different widths via a single global page pool.
//
// The logical layout of the flat cell space (n = row*col) is:
//
//	[0, n)   data[r][c]   at  r*col + c
//
// Cell i is physically pages[i>>pageShift][i&pageMask].
//
// # One accumulator, not three
//
// CMProcessing(key, delta) adds delta to key's cell in every row. What that means
// is the caller's choice, because a count is nothing but a sum of ones:
//
//	delta = 1      -> data holds insertion counts   (frequency sketch)
//	delta = value  -> data holds inserted value mass (sum sketch)
//
// A caller that needs both keeps two sketches. That is strictly better than one
// sketch with parallel count/sum regions: same total memory, but each sketch then
// adapts its width to its own error target — and the two targets differ by orders
// of magnitude, since a frequency sketch's ||a||_1 is the sample count while a sum
// sketch's is the value mass. It also lets a caller that needs only one pay for
// only one.
type CountMinSketch struct {
	row   int
	col   int
	n     int         // row*col, the number of cells
	seed  uint64      // hash seed, folded into the base hash so different sketches can use independent column families
	pages [][]float64 // page table; each page is pageSizeFloats long

	min_time int64
	max_time int64

	// global_min_col is the base/original row width used by the expandable indexing
	// scheme. Positions are built as global_min_col*segment + offset, where offset is
	// hash % global_min_col.
	global_min_col int

	// index_base_size is the largest power-of-two multiple of global_min_col that is not
	// larger than col. For example, if col is between 2*global_min_col and 4*global_min_col,
	// index_base_size is 2*global_min_col.
	index_base_size int

	// index_base_bits is the number of most-significant hash bits needed to index
	// the segments inside index_base_size. For example, 2*global_min_col uses 1 bit and
	// 4*global_min_col uses 2 bits.
	index_base_bits uint

	// routing_depth is the fixed number of most-significant hash bits reserved for
	// segment routing, sized for the maximum sketch width (CM_COL_NO). It is constant
	// for a sketch's lifetime — independent of the current col — so that the segment a
	// key routes to stays stable as the sketch is expanded. See routingSegment.
	routing_depth uint

	// alignedStep selects the opt-in row-by-row power-of-two layout. The existing
	// uniform-column scheme remains the zero-value/default path.
	aligned     bool
	alignedStep int

	// Aligned scheme only, filled by fillAlignedCache from alignedStep: per row,
	// the cell offset where the row starts and the number of routing bits
	// (level, plus one for an expanded row).
	alignedRowBase [CM_ROW_NO]int
	alignedRowBits [CM_ROW_NO]uint
}

// goldenRatio64 is the 64-bit golden-ratio odd constant used as a finalizer to
// avalanche the seed into the base hash.
const goldenRatio64 = 0x9E3779B97F4A7C15

// indexLevel finds the power-of-two global_min_col segment prefix used for indexing.
func indexLevel(col, global_min_col int) (base_size int, base_bits uint) {
	segments := col / global_min_col
	if segments < 1 {
		segments = 1
	}

	pow := 1
	for pow*2 <= segments {
		pow *= 2
		base_bits++
	}

	return pow * global_min_col, base_bits
}

// columnFromHash maps h to a column using global_min_col offsets and the same
// routing order used by Expand.
//
// Important: h is treated as a 32-bit hash value because positionFromBase passes
// rowHash >> 32 into this method.
func (s *CountMinSketch) columnFromHash(h uint64) int {
	offset := int(h % uint64(s.global_min_col))

	baseSegment := int(routingSegment(h, s.index_base_bits, s.routing_depth))
	baseIdx := baseSegment*s.global_min_col + offset

	if s.col == s.index_base_size {
		return baseIdx
	}

	expandedSegment := int(routingSegment(h, s.index_base_bits+1, s.routing_depth))
	expandedIdx := expandedSegment*s.global_min_col + offset

	if expandedIdx >= s.index_base_size && expandedIdx < s.col {
		return expandedIdx
	}

	return baseIdx
}

// Notice! global_min_cms_col should be identical for all CMS in the same data source!
//
// seed is the single 64-bit hash seed. Per-row independence comes from the
// per-row mixing constants in rowMul (see positionFromBase), not from the seed,
// so one seed is all the sketch needs regardless of row count.
func NewCountMinSketch(row, col int, seed uint64, global_min_cms_col int) (s CountMinSketch, err error) {
	if row <= 0 || col <= 0 {
		return CountMinSketch{}, errors.New("CountMinSketch New: values of row and col should be positive.")
	}

	// global_min_cms_col is the segment size of the expandable index scheme and is
	// used as a divisor/modulus in indexLevel and columnFromHash. Reject non-positive
	// values explicitly here: otherwise a zero (the default when a caller forgets to
	// set it) reaches indexLevel and panics with an integer divide-by-zero.
	if global_min_cms_col <= 0 {
		return CountMinSketch{}, errors.New("CountMinSketch New: global_min_cms_col should be positive.")
	}

	if global_min_cms_col > col {
		col = global_min_cms_col
	}
	if row > CM_ROW_NO {
		row = CM_ROW_NO
	}

	if col > CM_COL_NO {
		col = CM_COL_NO
	}

	global_min_col := global_min_cms_col

	index_base_size, index_base_bits := indexLevel(col, global_min_col)

	n := row * col
	npages := (n + pageSizeFloats - 1) >> pageShift

	// Acquire and zero the pages. Pages come back from the pool dirty, so each
	// must be cleared to give the fresh sketch empty counters.
	pages := pageTablePool.Get()[:0]
	for i := 0; i < npages; i++ {
		p := pagePool.Get()
		clear(p)
		pages = append(pages, p)
	}
	routing_depth := routingDepth(global_min_col)
	s = CountMinSketch{
		row:             row,
		col:             col,
		n:               n,
		pages:           pages,
		seed:            seed,
		global_min_col:  global_min_col,
		index_base_size: index_base_size,
		index_base_bits: index_base_bits,
		routing_depth:   routing_depth,
	}

	return s, nil
}

func (s CountMinSketch) FreeCountSketch() error {
	for i := range s.pages {
		pagePool.Put(s.pages[i])
		s.pages[i] = nil
	}
	pageTablePool.Put(s.pages[:0])
	return nil
}

// Row returns the number of rows (hash functions)
func (s CountMinSketch) Row() int { return s.row }

// Col returns the uniform row width for the default scheme, or the widest row
// width for the aligned scheme. CellCount reports the exact aligned-scheme size.
func (s CountMinSketch) Col() int { return s.col }

// MinTime and MaxTime report the [MinTime, MaxTime) time span this sketch
// covers. They are meaningful only after SetTimeRange has stamped them (e.g. a
// tumbling window records its [start, end) here); a fresh sketch reports 0/0.
func (s CountMinSketch) MinTime() int64 { return s.min_time }
func (s CountMinSketch) MaxTime() int64 { return s.max_time }

// SetTimeRange records the [minTime, maxTime) span this sketch covers. Merge
// reconciles these across inputs so a merged sketch reports the union span.
func (s *CountMinSketch) SetTimeRange(minTime, maxTime int64) {
	s.min_time = minTime
	s.max_time = maxTime
}

// baseHash hashes key once with xxhash and folds in the sketch seed. All row
// columns and (for self-mending) the sub-sketch split are derived from this one
// 64-bit value, so a key is hashed exactly once per operation. No finalizer mix
// is needed here: xxhash already avalanches, and every consumer (positionFromBase,
// splitFromHash) applies its own distinct multiply.
func (s *CountMinSketch) baseHash(key string) uint64 {
	return xxhash.Sum64String(key) ^ s.seed
}

// rowMul holds one distinct odd 64-bit mixing constant per row (golden-ratio /
// splitmix / murmur finalizer constants). Each row's column is a separate
// multiply-shift hash of the single base hash, so the rows stay (near-)pairwise
// independent — unlike plain Kirsch–Mitzenmacher double hashing, where the whole
// row pattern is a linear function of just two values and two keys collide in
// every row with probability ~1/col^2 (which wrecks CMS tail/max error).
var rowMul = [CM_ROW_NO]uint64{
	0x9E3779B97F4A7C15,
	0xC2B2AE3D27D4EB4F,
	0x165667B19E3779F9,
	0xD6E8FEB86659FD93,
	0xFF51AFD7ED558CCD,
}

// positionFromBase fills pos[:s.row] with the per-row columns derived from a
// single base hash h: column_i = high32((h ^ rowMul_i) * rowMul_i) mod col. The
// expensive part (hashing the key string) happens once in baseHash; this is just
// row cheap integer multiplies. Callers pass a stack buffer so the hot path
// stays allocation-free; pos must have length >= s.row.
//
// The per-key hot path (baseHash, positionFromBase, columnFromHash,
// cmProcessingAtPositions, estimate, addRowCells) uses pointer receivers so a
// call does not copy the whole CountMinSketch struct; exported methods keep
// their value receivers.
func (s *CountMinSketch) positionFromBase(h uint64, pos []int) {
	if s.aligned {
		for i := 0; i < s.row; i++ {
			rowHash := (h ^ rowMul[i]) * rowMul[i]
			high := rowHash >> 32
			segment := routingSegment(high, s.alignedRowBits[i], s.routing_depth)
			pos[i] = int(segment)*s.global_min_col + int(high%uint64(s.global_min_col))
		}
		return
	}
	for i := 0; i < s.row; i++ {
		rowHash := (h ^ rowMul[i]) * rowMul[i]
		pos[i] = s.columnFromHash(rowHash >> 32)
	}
}

// position writes the per-row column index for key into pos[:s.row].
func (s *CountMinSketch) position(key string, pos []int) {
	s.positionFromBase(s.baseHash(key), pos)
}

// cmProcessingAtPositions adds delta to the cell of each row named by pos.
func (s *CountMinSketch) cmProcessingAtPositions(pos []int, delta float64) {
	// Hoist the page table into a local and index the pages directly: going
	// through an at/add helper would copy the value receiver on every cell and
	// tank insert throughput.
	pages := s.pages
	if s.aligned {
		for r := 0; r < s.row; r++ {
			ci := s.alignedRowBase[r] + pos[r]
			pages[ci>>pageShift][ci&pageMask] += delta
		}
		return
	}
	col := s.col
	rowBase := 0
	for r := 0; r < s.row; r++ {
		ci := rowBase + pos[r]
		pages[ci>>pageShift][ci&pageMask] += delta
		rowBase += col
	}
}

// CMProcessing adds delta to key's cell in every row. Pass 1 for a frequency
// sketch, the sample's value for a sum sketch.
func (s CountMinSketch) CMProcessing(key string, delta float64) {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	s.cmProcessingAtPositions(pos, delta)
}

func (s CountMinSketch) CMProcessingWithHashResults(key string, delta float64) []int {
	pos := make([]int, s.row)
	s.position(key, pos)

	s.cmProcessingAtPositions(pos, delta)

	return pos
}
func (s *CountMinSketch) Expand(additionalSize int) error {
	if s.aligned {
		return errors.New("CountMinSketch Expand: use ExpandOneRow for aligned scheme")
	}
	if additionalSize < 0 {
		return errors.New("CountMinSketch Expand: additionalSize should be non-negative")
	}
	if additionalSize == 0 {
		return nil
	}
	if s.row <= 0 || s.col <= 0 || s.global_min_col <= 0 {
		return errors.New("CountMinSketch Expand: sketch is not initialized")
	}
	if additionalSize > CM_COL_NO-s.col {
		return errors.New("CountMinSketch Expand: requested column count exceeds maximum")
	}

	oldCol := s.col
	newCol := oldCol + additionalSize
	newN := s.row * newCol

	copySrc := make([]int, additionalSize)
	baseSize, _ := indexLevel(oldCol, s.global_min_col)
	srcCol := oldCol - baseSize // len(seg2)

	for i := 0; i < additionalSize; i++ {
		copySrc[i] = srcCol

		srcCol++
		if srcCol == baseSize {
			// seg2 has filled seg1, so the whole array becomes the next seg1.
			baseSize *= 2
			srcCol = 0
		}
	}

	npages := (newN + pageSizeFloats - 1) >> pageShift

	newPages := pageTablePool.Get()[:0]
	for i := 0; i < npages; i++ {
		p := pagePool.Get()
		clear(p)
		newPages = append(newPages, p)
	}

	oldPages := s.pages

	at := func(pages [][]float64, i int) float64 {
		return pages[i>>pageShift][i&pageMask]
	}
	set := func(pages [][]float64, i int, v float64) {
		pages[i>>pageShift][i&pageMask] = v
	}

	for r := 0; r < s.row; r++ {
		oldBase := r * oldCol
		newBase := r * newCol

		for c := 0; c < oldCol; c++ {
			set(newPages, newBase+c, at(oldPages, oldBase+c))
		}

		// A widened column inherits its parent's cell verbatim, so a key's cell
		// value is unchanged by expansion. Merge relies on this.
		for i, src := range copySrc {
			set(newPages, newBase+oldCol+i, at(newPages, newBase+src))
		}
	}

	for i := range oldPages {
		pagePool.Put(oldPages[i])
		oldPages[i] = nil
	}
	pageTablePool.Put(oldPages[:0])

	s.col = newCol
	s.n = newN
	s.pages = newPages
	s.index_base_size, s.index_base_bits = indexLevel(newCol, s.global_min_col)

	return nil
}

func (s CountMinSketch) Clone() (CountMinSketch, error) {
	if s.row <= 0 || s.col <= 0 || s.global_min_col <= 0 {
		return CountMinSketch{}, errors.New("self_mending: cannot clone uninitialized CountMinSketch")
	}

	var clone CountMinSketch
	var err error
	if s.aligned {
		clone, err = newAlignedCountMinSketchAtStep(s.row, s.seed, s.global_min_col, s.alignedStep)
	} else {
		clone, err = NewCountMinSketch(s.row, s.col, s.seed, s.global_min_col)
	}
	if err != nil {
		return CountMinSketch{}, err
	}

	for i := 0; i < s.n; i++ {
		clone.pages[i>>pageShift][i&pageMask] =
			s.pages[i>>pageShift][i&pageMask]
	}

	clone.min_time = s.min_time
	clone.max_time = s.max_time

	return clone, nil
}

// estimate returns key's Count-Min estimate at precomputed positions: the cell
// with the smallest magnitude across rows, returned with its sign. For the
// non-negative deltas the one-sided error bound assumes, that is the classic
// min estimator; taking the magnitude keeps it well-defined when a caller inserts
// negative values (where no one-sided bound holds anyway).
func (s *CountMinSketch) estimate(pos []int) float64 {
	if s.aligned {
		pages := s.pages
		res := math.MaxFloat64
		bestIdx := 0
		for r := 0; r < s.row; r++ {
			idx := s.alignedRowBase[r] + pos[r]
			if a := AbsFloat64(pages[idx>>pageShift][idx&pageMask]); a < res {
				res = a
				bestIdx = idx
			}
		}
		return pages[bestIdx>>pageShift][bestIdx&pageMask]
	}
	pages := s.pages
	col := s.col
	var res float64 = math.MaxFloat64
	bestIdx := 0
	rowBase := 0
	for r := 0; r < s.row; r++ {
		idx := rowBase + pos[r]
		if a := AbsFloat64(pages[idx>>pageShift][idx&pageMask]); a < res {
			res = a
			bestIdx = idx
		}
		rowBase += col
	}
	return pages[bestIdx>>pageShift][bestIdx&pageMask]
}

// EstimateString returns key's estimate: a count if the sketch was fed deltas of
// 1, a value sum if it was fed sample values.
func (s CountMinSketch) EstimateString(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)
	return s.estimate(pos)
}

// addRowCells accumulates this sketch's cell for each row named by pos into
// dst[r]. It is how a key is scored across several sketches without merging
// them: see RangeEstimate.
func (s *CountMinSketch) addRowCells(pos []int, dst []float64) {
	pages := s.pages
	if s.aligned {
		for r := 0; r < s.row; r++ {
			ci := s.alignedRowBase[r] + pos[r]
			dst[r] += pages[ci>>pageShift][ci&pageMask]
		}
		return
	}
	col := s.col
	rowBase := 0
	for r := 0; r < s.row; r++ {
		ci := rowBase + pos[r]
		dst[r] += pages[ci>>pageShift][ci&pageMask]
		rowBase += col
	}
}

// EstimateStringWithHashResults is EstimateString reusing already-derived
// positions; it recomputes them only if pos is too short.
func (s CountMinSketch) EstimateStringWithHashResults(key string, pos []int) float64 {
	if len(pos) < s.row {
		var posBuf [CM_ROW_NO]int
		pos = posBuf[:s.row]
		s.position(key, pos)
	}
	return s.estimate(pos)
}
func (s CountMinSketch) virtualExpandedColumnSources(targetCol int) ([]int, error) {
	if s.col <= 0 || s.global_min_col <= 0 {
		return nil, errors.New("self_mending: cannot virtually expand uninitialized CountMinSketch")
	}
	if targetCol < s.col {
		return nil, errors.New("self_mending: virtual expansion target col is smaller than source col")
	}

	srcForDst := make([]int, targetCol)

	for col := 0; col < s.col; col++ {
		srcForDst[col] = col
	}

	baseSize := s.index_base_size
	if baseSize == 0 {
		baseSize, _ = indexLevel(s.col, s.global_min_col)
	}

	srcCol := s.col - baseSize

	for dstCol := s.col; dstCol < targetCol; dstCol++ {
		srcForDst[dstCol] = srcForDst[srcCol]

		srcCol++
		if srcCol == baseSize {
			baseSize *= 2
			srcCol = 0
		}
	}

	return srcForDst, nil
}
