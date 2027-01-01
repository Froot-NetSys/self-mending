package sketchcache

import "fmt"

// hhMetric names what a topk index's sketches accumulate.
//
// A self-mending Count-Min sketch accumulates exactly one thing, chosen by the
// delta it is fed, and a count is a sum of ones:
//
//	hhCount: insert 1 per sample     -> serves topk over count_over_time
//	hhSum:   insert the sample value -> serves topk over sum_over_time
//
// One index therefore serves one rollup, and a topk over the other one falls
// back to the caller's own fallback path. Building both up front would be a
// guess: a deployment that only asks for `sum_over_time` would pay a second
// sketch, a second heap, a second hash and a second unseen-error probe on
// every sample, for nothing.
//
// The two cannot share a sketch anyway. A key inserted often with tiny values
// is heavy by count and light by mass, so a bounded heavy-hitters heap built
// over one ranking holds the wrong candidates for the other -- the key goes
// missing from the answer rather than ranking low. And their ||a||_1 (the
// sample count and the value mass) differ by orders of magnitude, so each
// wants its own adapted width.
type hhMetric int

const (
	hhSum   hhMetric = iota // value mass; the default
	hhCount                 // insertion counts
)

// hhMetricFor maps a warm-eligible rollup to the accumulator its topk ranks on.
func hhMetricFor(fn string) hhMetric {
	if fn == "count_over_time" {
		return hhCount
	}
	return hhSum
}

// parseHHMetric reads the configured rollup name. "" selects the default.
func parseHHMetric(rollup string) (hhMetric, error) {
	switch rollup {
	case "", "sum_over_time":
		return hhSum, nil
	case "count_over_time":
		return hhCount, nil
	default:
		return 0, fmt.Errorf("sketchcache/topk: rollup must be sum_over_time or count_over_time, got %q", rollup)
	}
}

func (m hhMetric) String() string {
	if m == hhCount {
		return "count"
	}
	return "sum"
}

// delta is what one sample contributes to the sketch.
func (m hhMetric) delta(value float64) float64 {
	if m == hhCount {
		return 1
	}
	return value
}

// monotone reports whether a key's estimate under this accumulator can only
// grow as a window ingests samples -- the admission argument a bounded
// min-heap needs, since a key evicted while small must be re-admissible
// later at its true score. Insertion counts always grow; value mass only for
// non-negative samples, which is also the condition for Count-Min's
// one-sided error bound.
func (m hhMetric) monotone(negatives uint64) bool { return m == hhCount || negatives == 0 }
