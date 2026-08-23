package scream

import "errors"

// Merge estimates key's total count across len(sketches) per-switch
// sketches of independently-chosen widths (paper §3 "Multiple switches" and
// §4 "Multiple switches", Figure 4): each switch's Count-Min estimate for
// key is already a valid upper bound on that switch's own true contribution
// (CountMinSketch.Estimate never undershoots), so summing the per-switch
// estimates is a valid upper bound on the true cross-switch total --
// Σ_s true_s <= Σ_s Estimate_s(key). This is well-defined regardless of
// whether the switches' sketches share a width, since each switch routes
// key through its own (rows, cols, seed) independently.
//
// This is a documented simplification of the paper's own row-level merge
// (§3/§4, Figure 4), which claims a tighter bound by taking a minimum
// across switches at each individual hash row before summing, rather than
// reducing each switch to its own combined estimate first. Reconstructing
// that formula's exact worked example from the paper's Figure 4 diagram
// could not be done reliably from the extracted PDF text/image for this
// port (the two candidate row-level formulas this package tried each
// disagreed with the figure's own stated result, and one of them turned
// out not to even preserve the never-undershoots guarantee for a key with
// traffic on only a subset of switches -- see this package's test history).
// Shipping that unverified would risk an "improved" merge that is actually
// wrong rather than merely less tight. Per-switch independent estimation is
// the conservative fallback: still a valid, never-undershooting bound, just
// not as tight as the paper's stated best case. Tightening this to the
// paper's row-level formula, once verified against the actual figure, is
// tracked as follow-up work.
//
// Every sketch must share the same row count and hash seed (so each row's
// hash function h_i is the same function on every switch, matching what
// the row-level merge this simplifies would also require); they may have
// any, possibly different, column count.
func Merge(sketches []*CountMinSketch, key string) (float64, error) {
	if len(sketches) == 0 {
		return 0, errors.New("scream: Merge: no sketches")
	}
	rows := sketches[0].rows
	seed := sketches[0].seed
	var total float64
	for _, s := range sketches {
		if s.rows != rows {
			return 0, errors.New("scream: Merge: sketches have different row counts")
		}
		if s.seed != seed {
			return 0, errors.New("scream: Merge: sketches have different hash seeds")
		}
		total += s.Estimate(key)
	}
	return total, nil
}
