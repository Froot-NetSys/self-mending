package self_mending

// routingAnchorCol is the sketch width the routing prefix is sized for. It was
// CM_COL_NO before the width cap was raised; keeping it fixed keeps every key's
// column at widths up to this one bit-identical to earlier releases, and wider
// sketches route with extra bits taken below the prefix (routingSegment).
const routingAnchorCol = 4096

// routingDepth returns the number of hash bits in the routing prefix: enough to
// route up to routingAnchorCol (or CM_COL_NO if smaller). It must not depend on
// the current s.col.
func routingDepth(globalMinCol int) uint {
	maxSegments := (min(routingAnchorCol, CM_COL_NO) + globalMinCol - 1) / globalMinCol
	if maxSegments < 1 {
		maxSegments = 1
	}

	var bits uint
	segments := 1
	for segments < maxSegments {
		segments <<= 1
		bits++
	}

	return bits
}

// routingSegment returns the segment id for the current expansion level.
//
// If the fixed t-bit routing prefix (the top t bits of the 32-bit hash h) is:
//
//	b1 b2 ... b[t-1] b[t]
//
// then:
//   - bits=0 returns 0
//   - bits=1 returns b[t]
//   - bits=2 returns b[t-1] b[t]
//   - bits=3 returns b[t-2] b[t-1] b[t]
//
// Beyond t bits (sketches wider than routingAnchorCol) segment bit k >= t is
// hash bit 31-k, the bits just below the prefix, so each expansion still adds
// one new most-significant segment bit and keeps the lower ones: a key's
// segment at bits+1 extends its segment at bits.
func routingSegment(h uint64, bits uint, t uint) uint64 {
	if bits == 0 {
		return 0
	}
	low := min(bits, t)
	routingPrefix := h >> (32 - t)
	segment := routingPrefix & ((uint64(1) << low) - 1)
	for k := t; k < bits; k++ {
		segment |= ((h >> (31 - k)) & 1) << k
	}
	return segment
}
