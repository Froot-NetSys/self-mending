package self_mending

import (
	"errors"
	"math"

	"github.com/cespare/xxhash/v2"
)

// CountMinSketch is a count/sum/sum2 Count-Min Sketch whose cells are stored in
// a flat, page-backed array (see utils.go) so that the backing memory can be
// recycled across windows of different widths via a single global page pool.
//
// The logical layout of the flat cell space (n = row*col) is:
//
//	[0,    n)        count[r][c]   at  r*col + c
//	[n,   2n)        sum[r][c]     at  n  + r*col + c
//	[2n,  3n)        sum2[r][c]    at  2n + r*col + c
//	[3n,  3n+row)    l1[r]         at  3n + r
//	[3n+row, 3n+2row) l2[r]        at  3n + row + r
//
// Cell i is physically pages[i>>pageShift][i&pageMask].
type CountMinSketch struct {
	row   int
	col   int
	n     int         // row*col, the stride between the count/sum/sum2 regions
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
}

// goldenRatio64 is the 64-bit golden-ratio odd constant used as a finalizer to
// avalanche the seed into the base hash.
const goldenRatio64 = 0x9E3779B97F4A7C15

// at reads the cell at logical index i. Used by the cold cm_l1 / cm_l2 paths;
// the hot insert/estimate paths index s.pages inline to avoid copying the value
// receiver per cell.
func (s CountMinSketch) at(i int) float64 {
	return s.pages[i>>pageShift][i&pageMask]
}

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
func (s CountMinSketch) columnFromHash(h uint64) int {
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
func NewCountMinSketch(row, col int, seed1 []uint32, global_min_cms_col int) (s CountMinSketch, err error) {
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

	if len(seed1) < row {
		return CountMinSketch{}, errors.New("CountMinSketch New: not enough row hash seeds")
	}

	// Double hashing needs a single 64-bit seed, not one per row. Fold the first
	// one or two input seeds into it so callers that pass distinct seed sets still
	// get distinct column families (and existing call sites keep working).
	seed := uint64(seed1[0])
	if len(seed1) > 1 {
		seed |= uint64(seed1[1]) << 32
	}

	n := row * col
	total := 3*n + 2*row // count + sum + sum2 regions, plus l1 and l2 vectors
	npages := (total + pageSizeFloats - 1) >> pageShift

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

// Col returns the number of colums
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
func (s CountMinSketch) baseHash(key string) uint64 {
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
func (s CountMinSketch) positionFromBase(h uint64, pos []int) {
	for i := 0; i < s.row; i++ {
		rowHash := (h ^ rowMul[i]) * rowMul[i]
		pos[i] = s.columnFromHash(rowHash >> 32)
	}
}

// position writes the per-row column index for key into pos[:s.row].
func (s CountMinSketch) position(key string, pos []int) {
	s.positionFromBase(s.baseHash(key), pos)
}

func (s CountMinSketch) cmProcessingAtPositions(pos []int, value float64) {
	// Hoist the page table and region offsets into locals and index the pages
	// directly: going through the at/add helpers would copy the value receiver
	// on every cell and tank insert throughput.
	pages := s.pages
	col := s.col
	sumOff := s.n
	sum2Off := 2 * s.n
	l1Off := 3 * s.n
	l2Off := 3*s.n + s.row
	value2 := value * value
	rowBase := 0
	for r := 0; r < s.row; r++ {
		ci := rowBase + pos[r] // count cell index

		// count[r][c]++ — read the old value for the l2 delta.
		p := pages[ci>>pageShift]
		off := ci & pageMask
		cur := p[off]
		p[off] = cur + 1

		si := sumOff + ci
		pages[si>>pageShift][si&pageMask] += value
		s2i := sum2Off + ci
		pages[s2i>>pageShift][s2i&pageMask] += value2
		l2i := l2Off + r
		pages[l2i>>pageShift][l2i&pageMask] += (cur+1)*(cur+1) - cur*cur
		l1i := l1Off + r
		pages[l1i>>pageShift][l1i&pageMask] += 1

		rowBase += col
	}
}

func (s CountMinSketch) CMProcessing(key string, value float64) {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	s.cmProcessingAtPositions(pos, value)
}

func (s CountMinSketch) CMProcessingWithHashResults(key string, value float64) []int {
	pos := make([]int, s.row)
	s.position(key, pos)

	s.cmProcessingAtPositions(pos, value)

	return pos
}
func (s *CountMinSketch) Expand(additionalSize int) error {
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
	oldN := s.n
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

	total := 3*newN + 2*s.row
	npages := (total + pageSizeFloats - 1) >> pageShift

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

	oldRegionOff := [3]int{0, oldN, 2 * oldN}
	newRegionOff := [3]int{0, newN, 2 * newN}

	for region := 0; region < 3; region++ {
		for r := 0; r < s.row; r++ {
			oldBase := oldRegionOff[region] + r*oldCol
			newBase := newRegionOff[region] + r*newCol

			for c := 0; c < oldCol; c++ {
				set(newPages, newBase+c, at(oldPages, oldBase+c))
			}

			for i, src := range copySrc {
				dst := oldCol + i
				set(newPages, newBase+dst, at(newPages, newBase+src))
			}
		}
	}

	l1Off := 3 * newN
	l2Off := l1Off + s.row

	for r := 0; r < s.row; r++ {
		rowBase := r * newCol

		var l1 float64
		var l2 float64
		for c := 0; c < newCol; c++ {
			v := at(newPages, rowBase+c)
			l1 += v
			l2 += v * v
		}

		set(newPages, l1Off+r, l1)
		set(newPages, l2Off+r, l2)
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

// seedSliceFromFolded reconstructs a seed slice from the folded 64-bit seed used
// internally by a CountMinSketch. NewCountMinSketch folds only seed1[0] and
// seed1[1] into the 64-bit seed, but it also requires len(seed1) >= row. Callers
// that rebuild a sketch from an existing one (Clone, Merge) only have the folded
// seed, so pad the slice out to row entries; the padding is never read.
func seedSliceFromFolded(seed uint64, row int) []uint32 {
	if row < 2 {
		row = 2
	}
	seed1 := make([]uint32, row)
	seed1[0] = uint32(seed)
	seed1[1] = uint32(seed >> 32)
	return seed1
}

func (s CountMinSketch) Clone() (CountMinSketch, error) {
	if s.row <= 0 || s.col <= 0 || s.global_min_col <= 0 {
		return CountMinSketch{}, errors.New("self_mending: cannot clone uninitialized CountMinSketch")
	}

	// The whole seed is folded into the 64-bit s.seed, so only the first two
	// uint32s carry information; the rest exist solely to satisfy the
	// constructor's len(seed1) >= row check for sketches with row > 2.
	seed1 := seedSliceFromFolded(s.seed, s.row)
	clone, err := NewCountMinSketch(s.row, s.col, seed1, s.global_min_col)
	if err != nil {
		return CountMinSketch{}, err
	}

	total := 3*s.n + 2*s.row
	for i := 0; i < total; i++ {
		clone.pages[i>>pageShift][i&pageMask] =
			s.pages[i>>pageShift][i&pageMask]
	}

	clone.min_time = s.min_time
	clone.max_time = s.max_time

	return clone, nil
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

func (s CountMinSketch) EstimateStringCount(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)
	return s.estimateCount(pos)
}

func (s CountMinSketch) EstimateStringCountWithHashResults(key string, pos []int) float64 {
	if len(pos) < s.row {
		var posBuf [CM_ROW_NO]int
		pos = posBuf[:s.row]
		s.position(key, pos)
	}
	return s.estimateCount(pos)
}

// estimateCount returns the min count cell across rows for the given per-row
// column positions, indexing the pages directly to avoid per-cell receiver copies.
func (s CountMinSketch) estimateCount(pos []int) float64 {
	pages := s.pages
	col := s.col
	var res float64 = math.MaxFloat64
	rowBase := 0
	for r := 0; r < s.row; r++ {
		ci := rowBase + pos[r]
		if v := pages[ci>>pageShift][ci&pageMask]; v < res {
			res = v
		}
		rowBase += col
	}
	return res
}

// estimateSum is the value-mass analog of estimateCount at precomputed
// positions: it reads the sum region (offset sumOff) instead of the count
// region, returning the cell with the smallest magnitude across rows (the
// classic Count-Min min estimator over inserted value mass). It mirrors
// EstimateStringSum but reuses positions already derived from the base hash.
func (s CountMinSketch) estimateSum(pos []int) float64 {
	pages := s.pages
	col := s.col
	sumOff := s.n
	var res float64 = math.MaxFloat64
	bestIdx := sumOff // index of the sum cell with the smallest magnitude
	rowBase := 0
	for r := 0; r < s.row; r++ {
		idx := sumOff + rowBase + pos[r]
		if a := AbsFloat64(pages[idx>>pageShift][idx&pageMask]); a < res {
			res = a
			bestIdx = idx
		}
		rowBase += col
	}
	return pages[bestIdx>>pageShift][bestIdx&pageMask]
}

func (s CountMinSketch) EstimateStringSum(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	pages := s.pages
	col := s.col
	sumOff := s.n
	var res float64 = math.MaxFloat64
	bestIdx := sumOff // index of the sum cell with the smallest magnitude
	rowBase := 0
	for r := 0; r < s.row; r++ {
		idx := sumOff + rowBase + pos[r]
		if a := AbsFloat64(pages[idx>>pageShift][idx&pageMask]); a < res {
			res = a
			bestIdx = idx
		}
		rowBase += col
	}
	return pages[bestIdx>>pageShift][bestIdx&pageMask]
}

func (s CountMinSketch) EstimateStringSum2(key string) float64 {
	var posBuf [CM_ROW_NO]int
	pos := posBuf[:s.row]
	s.position(key, pos)

	pages := s.pages
	col := s.col
	sum2Off := 2 * s.n
	var res float64 = math.MaxFloat64
	rowBase := 0
	for r := 0; r < s.row; r++ {
		idx := sum2Off + rowBase + pos[r]
		if v := pages[idx>>pageShift][idx&pageMask]; v < res {
			res = v
		}
		rowBase += col
	}
	return res
}

func (s CountMinSketch) cm_l1() float64 {
	var res float64 = math.MaxFloat64
	base := 0
	for i := 0; i < s.row; i++ {
		var tmp_sum float64
		for j := 0; j < s.col; j++ {
			tmp_sum += s.at(base + j)
		}
		if res > tmp_sum {
			res = tmp_sum
		}
		base += s.col
	}
	return res
}

func (s CountMinSketch) cm_l2() float64 {
	var res float64 = math.MaxFloat64
	base := 0
	for i := 0; i < s.row; i++ {
		var tmp_sq_sum float64
		for j := 0; j < s.col; j++ {
			v := s.at(base + j)
			tmp_sq_sum += v * v
		}
		if res > tmp_sq_sum {
			res = tmp_sq_sum
		}
		base += s.col
	}
	return math.Sqrt(res)
}
