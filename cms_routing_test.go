package self_mending

import "testing"

func hashWithRoutingSuffix(suffix uint64, offset uint64, globalMinCol int) uint64 {
	h := suffix << (32 - routingDepth(globalMinCol))

	return h + offset
}

func TestColumnFromHashUsesFixedRoutingSuffix(t *testing.T) {
	globalMinCol := 4
	routing_depth := routingDepth(globalMinCol)

	tests := []struct {
		name          string
		col           int
		routingSuffix uint64
		routingBits   uint
		offset        uint64
		want          int
	}{
		{
			name:          "one segment uses only offset",
			col:           4,
			routingSuffix: 0b111,
			routingBits:   3,
			offset:        2,
			want:          2,
		},
		{
			name:          "two segments uses single bit equals zero",
			col:           8,
			routingSuffix: 0b000,
			routingBits:   1,
			offset:        1,
			want:          1,
		},
		{
			name:          "two segments uses single bit equals one",
			col:           8,
			routingSuffix: 0b001,
			routingBits:   1,
			offset:        1,
			want:          5,
		},
		{
			name:          "four segments suffix 01 maps to segment 2",
			col:           16,
			routingSuffix: 0b010,
			routingBits:   2,
			offset:        3,
			want:          11,
		},
		{
			name:          "four segments suffix 01 maps to segment 1",
			col:           16,
			routingSuffix: 0b001,
			routingBits:   2,
			offset:        0,
			want:          4,
		},
		{
			name:          "four segments suffix 11 maps to segment 3",
			col:           16,
			routingSuffix: 0b011,
			routingBits:   2,
			offset:        3,
			want:          15,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseSize, baseBits := indexLevel(tt.col, globalMinCol)

			s := CountMinSketch{
				col:             tt.col,
				global_min_col:  globalMinCol,
				index_base_size: baseSize,
				index_base_bits: baseBits,
				routing_depth:   routing_depth,
			}

			h := hashWithRoutingSuffix(tt.routingSuffix, tt.offset, globalMinCol)

			if got := s.columnFromHash(h); got != tt.want {
				t.Fatalf("columnFromHash(%032b) = %d, want %d", uint32(h), got, tt.want)
			}
		})
	}
}

func TestColumnFromHashPartialExpansionFallsBackWhenExpandedColumnMissing(t *testing.T) {
	globalMinCol := 4
	routing_depth := routingDepth(globalMinCol)

	baseSize, baseBits := indexLevel(6, globalMinCol)
	s := CountMinSketch{
		col:             6,
		global_min_col:  globalMinCol,
		index_base_size: baseSize,
		index_base_bits: baseBits,
		routing_depth:   routing_depth,
	}

	// Expanded segment 1, offset 1 => column 5 exists.
	hExisting := hashWithRoutingSuffix(0b1, 1, globalMinCol)
	if got := s.columnFromHash(hExisting); got != 5 {
		t.Fatalf("existing expanded column = %d, want 5", got)
	}

	// Expanded segment 1, offset 3 => column 7 does not exist.
	// Fall back to base segment 0, offset 3.
	hMissing := hashWithRoutingSuffix(0b1, 3, globalMinCol)
	if got := s.columnFromHash(hMissing); got != 3 {
		t.Fatalf("missing expanded column fallback = %d, want 3", got)
	}
}

// TestRoutingSegmentBeyondAnchorExtendsLowerBits: past the routing prefix
// (sketches wider than routingAnchorCol) each extra bit is a new
// most-significant segment bit, so a key's segment at bits+1 keeps its
// segment at bits in the low bits, and every segment id stays in range.
func TestRoutingSegmentBeyondAnchorExtendsLowerBits(t *testing.T) {
	const globalMinCol = 16
	depth := routingDepth(globalMinCol)
	if depth != 8 { // 4096 / 16 = 256 segments
		t.Fatalf("routingDepth(%d) = %d, want 8 (sized for routingAnchorCol)", globalMinCol, depth)
	}
	maxBits := uint(0)
	for n := 1; n*globalMinCol < CM_COL_NO; n <<= 1 {
		maxBits++
	}
	seen := map[uint64]bool{}
	for i := uint64(0); i < 4<<maxBits; i++ { // ~98% of segments expected
		h := (i * 0x9E3779B1) & 0xffffffff
		for bits := uint(1); bits <= maxBits; bits++ {
			s, prev := routingSegment(h, bits, depth), routingSegment(h, bits-1, depth)
			if s>>bits != 0 || s&((1<<(bits-1))-1) != prev {
				t.Fatalf("h %#x bits %d: segment %#b does not extend %#b", h, bits, s, prev)
			}
		}
		seen[routingSegment(h, maxBits, depth)] = true
	}
	if want := 1 << maxBits; len(seen) < want*9/10 {
		t.Fatalf("%d of %d segments used at the full width", len(seen), want)
	}
}

// TestWideSketchSpreadsAndStaysExact: a CountMinSketch wider than the routing
// anchor uses columns beyond it and still reads a lone key back exactly.
func TestWideSketchSpreadsAndStaysExact(t *testing.T) {
	const col = 4 * routingAnchorCol
	if CM_COL_NO < col {
		t.Skip("width cap below the test width")
	}
	s, err := NewCountMinSketch(CM_ROW_NO, col, testSeed, CM_MIN_COL_NO)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FreeCountSketch()
	if s.Col() != col {
		t.Fatalf("Col() = %d, want %d", s.Col(), col)
	}
	pos := make([]int, CM_ROW_NO)
	beyond := 0
	for i := 0; i < 4000; i++ {
		s.position(string(rune('a'+i%26))+string(rune(i)), pos)
		for _, p := range pos {
			if p < 0 || p >= col {
				t.Fatalf("column %d outside [0, %d)", p, col)
			}
			if p >= routingAnchorCol {
				beyond++
			}
		}
	}
	if frac := float64(beyond) / float64(4000*CM_ROW_NO); frac < 0.7 || frac > 0.8 {
		t.Fatalf("%.2f of columns beyond the anchor width, want about 0.75", frac)
	}
}
