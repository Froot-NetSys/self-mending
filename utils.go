package self_mending

import "github.com/colega/zeropool"

/* sketch configurations */
const CM_ROW_NO int = 5
const CM_COL_NO int = 1 << 20
const CM_MIN_COL_NO int = 128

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
// pageSizeFloats is the page-size knob (must stay a power of two, with pageShift
// = log2 and pageMask = size-1, so the index math is a shift/mask). It trades
// internal fragmentation against page-table overhead and construction cost:
//
//   - Smaller pages waste less on sketches narrower than a page (tail waste is
//     <= one page per sketch) but grow the per-sketch page table and make
//     construction touch (and zero) more pages.
//   - Larger pages shrink the page table and speed construction of wide sketches
//     but waste up to a full page on every narrow sketch.
//
// 128 float64s = 1 KiB sits at the knee of that curve for the adapted-window
// populations measured in TestPageSizeFragmentationSweep (pagesize_analysis_test.go):
// total live memory is within ~1% of its minimum across the 64..256 basin, while
// the default 512 wasted ~20% to fragmentation on windows that adapt narrow. If
// your windows run consistently wide, a larger page (256/512) trims the page
// table and construction cost at little fragmentation; re-run the sweep to retune.
const (
	pageSizeFloats = 128
	pageShift      = 7 // log2(pageSizeFloats)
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
