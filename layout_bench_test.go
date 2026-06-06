package self_mending

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
)

// Three-way layout benchmark. It isolates the cost of the physical storage
// layout on the CMS hot path by running the *same* count/sum/sum2/l1/l2 update
// (and the same min-count estimate) over three backings that differ only in how
// the float64 cells are laid out:
//
//   - nested2D: the pre-paging layout — count/sum/sum2 as separate [][]float64
//     (each row a distinct heap allocation), l1/l2 as []float64. Access is m[r][c].
//   - flat1D:   one contiguous []float64 packing count|sum|sum2|l1|l2 as regions;
//     access is cells[r*col+c]. No indirection — the theoretical lower bound.
//   - paged:    the production layout — the same packed flat space, but physically
//     backed by fixed-size pages; access is pages[i>>pageShift][i&pageMask].
//
// flat1D is the "no indirection" baseline; comparing paged to it shows how much
// the page indirection costs, and comparing both to nested2D shows what packing
// into one contiguous space buys regardless of paging.
//
// Run with:  go test -bench=Layout -benchmem -run='^$' .

const layoutRow = CM_ROW_NO

// --- nested2D (the fixed [][]float64 layout) ---

type nested2D struct {
	row, col         int
	count, sum, sum2 [][]float64
	l1, l2           []float64
}

func newNested2D(row, col int) *nested2D {
	m := &nested2D{row: row, col: col, l1: make([]float64, row), l2: make([]float64, row)}
	m.count = make([][]float64, row)
	m.sum = make([][]float64, row)
	m.sum2 = make([][]float64, row)
	for r := 0; r < row; r++ {
		m.count[r] = make([]float64, col)
		m.sum[r] = make([]float64, col)
		m.sum2[r] = make([]float64, col)
	}
	return m
}

func (m *nested2D) process(pos []int, value float64) {
	value2 := value * value
	for r := 0; r < m.row; r++ {
		c := pos[r]
		cur := m.count[r][c]
		m.count[r][c] = cur + 1
		m.sum[r][c] += value
		m.sum2[r][c] += value2
		m.l2[r] += (cur+1)*(cur+1) - cur*cur
		m.l1[r] += 1
	}
}

func (m *nested2D) estimate(pos []int) float64 {
	res := math.MaxFloat64
	for r := 0; r < m.row; r++ {
		if v := m.count[r][pos[r]]; v < res {
			res = v
		}
	}
	return res
}

// --- flat1D (one contiguous []float64, no indirection) ---

type flat1D struct {
	row, col, n int
	cells       []float64
}

func newFlat1D(row, col int) *flat1D {
	n := row * col
	return &flat1D{row: row, col: col, n: n, cells: make([]float64, 3*n+2*row)}
}

func (m *flat1D) process(pos []int, value float64) {
	cells := m.cells
	col := m.col
	sumOff, sum2Off, l1Off, l2Off := m.n, 2*m.n, 3*m.n, 3*m.n+m.row
	value2 := value * value
	rowBase := 0
	for r := 0; r < m.row; r++ {
		ci := rowBase + pos[r]
		cur := cells[ci]
		cells[ci] = cur + 1
		cells[sumOff+ci] += value
		cells[sum2Off+ci] += value2
		cells[l2Off+r] += (cur+1)*(cur+1) - cur*cur
		cells[l1Off+r] += 1
		rowBase += col
	}
}

func (m *flat1D) estimate(pos []int) float64 {
	cells := m.cells
	col := m.col
	res := math.MaxFloat64
	rowBase := 0
	for r := 0; r < m.row; r++ {
		if v := cells[rowBase+pos[r]]; v < res {
			res = v
		}
		rowBase += col
	}
	return res
}

// --- paged (production layout, uses the package's page-size constants) ---

type pagedMat struct {
	row, col, n int
	pages       [][]float64
}

func newPagedMat(row, col int) *pagedMat {
	n := row * col
	total := 3*n + 2*row
	npages := (total + pageSizeFloats - 1) / pageSizeFloats
	pages := make([][]float64, npages)
	for i := range pages {
		pages[i] = make([]float64, pageSizeFloats)
	}
	return &pagedMat{row: row, col: col, n: n, pages: pages}
}

func (m *pagedMat) process(pos []int, value float64) {
	pages := m.pages
	col := m.col
	sumOff, sum2Off, l1Off, l2Off := m.n, 2*m.n, 3*m.n, 3*m.n+m.row
	value2 := value * value
	rowBase := 0
	for r := 0; r < m.row; r++ {
		ci := rowBase + pos[r]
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

func (m *pagedMat) estimate(pos []int) float64 {
	pages := m.pages
	col := m.col
	res := math.MaxFloat64
	rowBase := 0
	for r := 0; r < m.row; r++ {
		ci := rowBase + pos[r]
		if v := pages[ci>>pageShift][ci&pageMask]; v < res {
			res = v
		}
		rowBase += col
	}
	return res
}

// benchPositions returns count position-vectors of per-row random columns,
// deterministic across runs. count must be a power of two so callers can mask.
func benchPositions(count, row, col int) [][]int {
	rng := rand.New(rand.NewSource(1))
	ps := make([][]int, count)
	for i := range ps {
		p := make([]int, row)
		for j := range p {
			p[j] = rng.Intn(col)
		}
		ps[i] = p
	}
	return ps
}

var layoutSink float64

func BenchmarkLayoutInsert(b *testing.B) {
	for _, col := range []int{64, 4096} {
		pos := benchPositions(4096, layoutRow, col)
		mask := len(pos) - 1

		n2 := newNested2D(layoutRow, col)
		b.Run(fmt.Sprintf("nested2D/col=%d", col), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				n2.process(pos[i&mask], 1)
			}
		})

		f1 := newFlat1D(layoutRow, col)
		b.Run(fmt.Sprintf("flat1D/col=%d", col), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				f1.process(pos[i&mask], 1)
			}
		})

		pg := newPagedMat(layoutRow, col)
		b.Run(fmt.Sprintf("paged/col=%d", col), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				pg.process(pos[i&mask], 1)
			}
		})
	}
}

func BenchmarkLayoutEstimate(b *testing.B) {
	for _, col := range []int{64, 4096} {
		pos := benchPositions(4096, layoutRow, col)
		mask := len(pos) - 1

		n2 := newNested2D(layoutRow, col)
		f1 := newFlat1D(layoutRow, col)
		pg := newPagedMat(layoutRow, col)
		for _, p := range pos { // prefill so estimates read real counts
			n2.process(p, 1)
			f1.process(p, 1)
			pg.process(p, 1)
		}

		var sink float64
		b.Run(fmt.Sprintf("nested2D/col=%d", col), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				sink += n2.estimate(pos[i&mask])
			}
		})
		b.Run(fmt.Sprintf("flat1D/col=%d", col), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				sink += f1.estimate(pos[i&mask])
			}
		})
		b.Run(fmt.Sprintf("paged/col=%d", col), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				sink += pg.estimate(pos[i&mask])
			}
		})
		layoutSink = sink
	}
}
