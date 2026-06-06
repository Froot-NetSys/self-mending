package self_mending

import "github.com/colega/zeropool"

/* sketch configurations */
const CM_ROW_NO int = 5
const CM_COL_NO int = 4096

// Paged counter storage.
//
// Each CountMinSketch stores all of its float64 cells (the count / sum / sum2
// matrices plus the per-row l1 / l2 vectors, packed as contiguous regions) in a
// flat logical array that is physically backed by fixed-size "pages", à la OS
// virtual memory: a large, variable-sized logical space mapped onto small,
// uniform page frames. A cell at logical index i lives at
// pages[i>>pageShift][i&pageMask].
//
// Why pages instead of one variable-sized buffer per sketch: window adaptation
// gives every window's sketch a different width, so the backing arrays vary in
// size. A pool of variable-sized buffers either over-allocates to the max width
// or needs size classes (a freed 64-wide buffer can't serve a 128-wide need),
// leaving idle buffers stranded in the wrong class. Uniform pages are fully
// fungible instead: every freed page can back any sketch of any size, so a
// single global free list (pagePool) recycles memory both across a series'
// rolling windows and across all series, and internal fragmentation is at most
// one page per sketch regardless of width.
//
// pageSizeFloats is the page-size knob (must stay a power of two so the index
// math is a shift/mask). Smaller pages waste less on narrow sketches but grow
// the per-sketch page table; larger pages do the reverse. 512 float64s = 4 KiB,
// matching a typical OS page.
const (
	pageSizeFloats = 512
	pageShift      = 9 // log2(pageSizeFloats)
	pageMask       = pageSizeFloats - 1
)

var (
	// pagePool is the single global free list of uniform page frames. Pages are
	// not zeroed on return; NewCountMinSketch clears each page it takes so a
	// fresh sketch starts empty.
	pagePool = zeropool.New(func() []float64 {
		return make([]float64, pageSizeFloats)
	})

	// pageTablePool recycles the small [][]float64 page-table headers (the slice
	// of page pointers), so constructing a sketch need not allocate one each time.
	pageTablePool = zeropool.New(func() [][]float64 {
		return make([][]float64, 0, 16)
	})
)

func AbsFloat64(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
