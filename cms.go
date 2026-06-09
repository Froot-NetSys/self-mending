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

	// minCol is the base/original row width used by the expandable indexing
	// scheme. Positions are built as minCol*segment + offset, where offset is
	// hash % minCol.
	minCol int

	// indexBaseSize is the largest power-of-two multiple of minCol that is not
	// larger than col. For example, if col is between 2*minCol and 4*minCol,
	// indexBaseSize is 2*minCol.
	indexBaseSize int

	// indexBaseBits is the number of most-significant hash bits needed to index
	// the segments inside indexBaseSize. For example, 2*minCol uses 1 bit and
	// 4*minCol uses 2 bits.
	indexBaseBits uint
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

// indexLevel finds the power-of-two minCol segment prefix used for indexing.
func indexLevel(col, minCol int) (baseSize int, baseBits uint) {
	segments := col / minCol
	if segments < 1 {
		segments = 1
	}

	pow := 1
	for pow*2 <= segments {
		pow *= 2
		baseBits++
	}

	return pow * minCol, baseBits
}

// msbValue returns the top bits of h as an integer.
func msbValue(h uint64, bits uint) uint64 {
	if bits == 0 {
		return 0
	}
	return h >> (32 - bits)
}

// columnFromHash maps h to a column using minCol offsets and MSB segments.
func (s CountMinSketch) columnFromHash(h uint64) int {
	offset := int(h % uint64(s.minCol))

	baseIdx := int(msbValue(h, s.indexBaseBits))*s.minCol + offset
	if s.col == s.indexBaseSize {
		return baseIdx
	}

	expandedIdx := int(msbValue(h, s.indexBaseBits+1))*s.minCol + offset
	if expandedIdx >= s.indexBaseSize && expandedIdx < s.col {
		return expandedIdx
	}

	return baseIdx
}

// expandSourceSegment returns, for a new-width segment segNew, the old-width
// segment whose value it must inherit so that Expand mirrors columnFromHash's
// routing for ANY widths (not only power-of-two multiples of minCol). All
// segment arguments are in units of minCol-wide segments; bits are the MSB
// counts from indexLevel.
//
// The number of leading hash bits the new geometry pins down for a segment is
// newBits for a base-region column and newBits+1 for an extra-region one (which
// columnFromHash reaches with the extra MSB bit). Running the *old* routing on
// those pinned bits — base segment bOld, promoted to the old extra segment eOld
// when it falls in the old extra range — yields the unique old segment whose
// keys are a superset of the new segment's, so copying its value never
// undercounts. This is the partial-segment copy columnFromHash performs at
// query time, applied in reverse to the stored cells.
func expandSourceSegment(segNew, oldColSeg, oldBaseSeg int, oldBits uint, newBaseSeg int, newBits uint) int {
	pinnedBits := newBits
	if segNew >= newBaseSeg {
		pinnedBits = newBits + 1
	}

	bOld := segNew >> (pinnedBits - oldBits)
	// No old extra region, or this column doesn't pin the old extra bit (only
	// when newBits==oldBits in the base region) — the un-promoted base segment
	// is then the unique source.
	if oldColSeg == oldBaseSeg || pinnedBits < oldBits+1 {
		return bOld
	}

	eOld := segNew >> (pinnedBits - (oldBits + 1))
	if eOld >= oldBaseSeg && eOld < oldColSeg {
		return eOld
	}
	return bOld
}

func NewCountMinSketch(row, col int, seed1 []uint32) (s CountMinSketch, err error) {
	if row <= 0 || col <= 0 {
		return CountMinSketch{}, errors.New("CountMinSketch New: values of row and col should be positive.")
	}

	if row > CM_ROW_NO {
		row = CM_ROW_NO
	}

	if col > CM_COL_NO {
		col = CM_COL_NO
	}

	minCol := CM_MIN_COL_NO
	if col < minCol {
		minCol = col
	}

	indexBaseSize, indexBaseBits := indexLevel(col, minCol)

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

	s = CountMinSketch{
		row:           row,
		col:           col,
		n:             n,
		pages:         pages,
		seed:          seed,
		minCol:        minCol,
		indexBaseSize: indexBaseSize,
		indexBaseBits: indexBaseBits,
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
	/*col := uint64(s.col)
	for i := 0; i < s.row; i++ {
		hi := (h ^ rowMul[i]) * rowMul[i]
		pos[i] = int((hi >> 32) % col)
	}*/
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

	oldCol := s.col
	newCol := oldCol + additionalSize

	// indexLevel gives the power-of-two segment prefix (and its MSB bit count)
	// that columnFromHash uses to route. Any width is allowed: a width that is
	// not a power-of-two multiple of minCol simply has an "extra" segment range
	// [baseSize, col) that the query path reaches with one additional MSB bit.
	// expandSourceSegment mirrors exactly that routing when copying cells, so no
	// power-of-two restriction on oldCol/newCol is needed.
	oldBaseSize, oldBits := indexLevel(oldCol, s.minCol)
	newBaseSize, newBits := indexLevel(newCol, s.minCol)
	oldColSeg := oldCol / s.minCol
	oldBaseSeg := oldBaseSize / s.minCol
	newBaseSeg := newBaseSize / s.minCol

	oldN := s.n
	newN := s.row * newCol
	total := 3*newN + 2*s.row
	npages := (total + pageSizeFloats - 1) >> pageShift

	newPages := pageTablePool.Get()[:0]
	for i := 0; i < npages; i++ {
		p := pagePool.Get()
		clear(p)
		newPages = append(newPages, p)
	}

	oldPages := s.pages

	// Copy count, sum, and sum2. Each new column inherits the old column it
	// would have shared a segment with before the expansion, matching the MSB
	// routing in columnFromHash (including the partial extra-segment range when a
	// width is not a power-of-two multiple of minCol).
	for region := 0; region < 3; region++ {
		oldRegionOff := region * oldN
		newRegionOff := region * newN

		for r := 0; r < s.row; r++ {
			oldRowOff := oldRegionOff + r*oldCol
			newRowOff := newRegionOff + r*newCol

			for c := 0; c < newCol; c++ {
				segNew := c / s.minCol
				off := c % s.minCol
				oldSeg := expandSourceSegment(segNew, oldColSeg, oldBaseSeg, oldBits, newBaseSeg, newBits)
				oldColIdx := oldSeg*s.minCol + off

				oldIdx := oldRowOff + oldColIdx
				newIdx := newRowOff + c

				newPages[newIdx>>pageShift][newIdx&pageMask] =
					oldPages[oldIdx>>pageShift][oldIdx&pageMask]
			}
		}
	}

	// Recompute l1/l2 from the expanded count region so the stored vectors
	// match the physical row contents after copying.
	l1Off := 3 * newN
	l2Off := 3*newN + s.row

	for r := 0; r < s.row; r++ {
		var rowL1 float64
		var rowL2 float64
		rowOff := r * newCol

		for c := 0; c < newCol; c++ {
			idx := rowOff + c
			v := newPages[idx>>pageShift][idx&pageMask]
			rowL1 += v
			rowL2 += v * v
		}

		newPages[(l1Off+r)>>pageShift][(l1Off+r)&pageMask] = rowL1
		newPages[(l2Off+r)>>pageShift][(l2Off+r)&pageMask] = rowL2
	}

	for i := range oldPages {
		pagePool.Put(oldPages[i])
		oldPages[i] = nil
	}
	pageTablePool.Put(oldPages[:0])

	s.col = newCol
	s.n = newN
	s.pages = newPages

	s.indexBaseSize, s.indexBaseBits = indexLevel(newCol, s.minCol)

	return nil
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
