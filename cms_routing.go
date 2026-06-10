package self_mending

// routingDepth returns the fixed number of hash bits needed to route up to the
// maximum sketch width. This value must not depend on the current s.col.
func routingDepth(globalMinCol int) uint {
	maxSegments := (CM_COL_NO + globalMinCol - 1) / globalMinCol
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
// If the fixed t-bit routing prefix is:
//
//	b1 b2 ... b[t-1] b[t]
//
// then:
//   - bits=0 returns 0
//   - bits=1 returns b[t]
//   - bits=2 returns b[t-1] b[t]
//   - bits=3 returns b[t-2] b[t-1] b[t]
func routingSegment(h uint64, bits uint, t uint) uint64 {
	if bits == 0 {
		return 0
	}
	if bits > t {
		bits = t
	}

	routingPrefix := h >> (32 - t)
	mask := (uint64(1) << bits) - 1

	return routingPrefix & mask
}
