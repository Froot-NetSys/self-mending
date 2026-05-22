package self_mending

import "github.com/colega/zeropool"

/* sketch configurations */
const CM_ROW_NO int = 5
const CM_COL_NO int = 4096

// Memory pools reused by CountMinSketch so that the backing arrays can be
// recycled across NewCountMinSketch / FreeCountSketch cycles instead of being
// re-allocated every time. Copied from promsketch's utils.go and resized for
// the standalone CMS used in this repo:
//
//   - farr2Pool serves the count / sum / sum2 matrices ([row][col] float64).
//   - farrPool  serves the per-row l1 / l2 vectors   ([row] float64).
//
// The outer dimension is sized to CM_ROW_NO, the maximum number of rows
// (NewCountMinSketch caps row at CM_ROW_NO). NewCountMinSketch overwrites each
// inner row with make([]float64, col), so the inner CM_COL_NO length here is
// only the initial allocation and does not constrain a sketch's column count.
var (
	farr2Pool = zeropool.New(func() [][]float64 {
		tmp := make([][]float64, CM_ROW_NO)
		for r := 0; r < CM_ROW_NO; r++ {
			tmp[r] = make([]float64, CM_COL_NO)
		}
		return tmp
	})

	farrPool = zeropool.New(func() []float64 {
		return make([]float64, CM_ROW_NO)
	})
)

func AbsFloat64(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
