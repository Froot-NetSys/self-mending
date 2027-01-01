// Package policy implements the evaluation baselines and sizing strategies
// evaluation plan compares (Self-MeNDing, Fixed-Sized CMS, the true-error
// controller, IMC21 batch estimation, and SCREAM-inspired sizing) as
// trace-driven simulations that
// all expose the same Result interface, so eval/metrics can score them
// identically.
package policy

import (
	"sync"

	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// widthSample is one (window index, width) observation, recorded when a
// series' window closes -- the raw material for reconstructing memory usage
// over time after the fact, without needing to introspect a policy's
// internal retention ring.
type widthSample struct {
	index int64
	col   int
}

// memoryTracker accumulates each series' width history as its windows
// close, and reduces it to (total, peak) live-memory statistics.
//
// This assumes every series shares the same tumbling-window grid (WindowSize
// and Origin) -- true for every policy in this package, since the
// evaluation plan compares sizing DECISIONS, not window alignment -- so a
// window index is a shared timeline across series: index w for series A
// closes at the same point in the run as index w for series B, even though
// their own sample rates and chosen widths differ. That lets Memory()
// combine series without needing a merged wall-clock event log.
type memoryTracker struct {
	mu        sync.Mutex
	row       int
	retain    int
	perSeries map[string][]widthSample
}

func newMemoryTracker(row, retain int) *memoryTracker {
	return &memoryTracker{row: row, retain: retain, perSeries: make(map[string][]widthSample)}
}

// record notes that series' window at the given index closed with width
// col. Calls for one series must arrive in increasing index order (true of
// every policy's own simulation loop, which closes windows in trace order).
func (mt *memoryTracker) record(series string, index int64, col int) {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	mt.perSeries[series] = append(mt.perSeries[series], widthSample{index, col})
}

// stats reduces the recorded width history to (total, peak) live memory in
// cells (row * col, summed across every series' currently-retained windows
// -- the closed ring plus the just-opened current one, cfg.Retain+1 windows
// deep, matching self-mending's own eviction depth).
//
// total is the mean of live memory across every window-index checkpoint in
// the run (a fair "how much did this policy cost on average," matching how
// self-mending's own page pool behaves: it never holds more than Retain+1
// windows live per series regardless of how many windows the whole run
// opened). peak is the maximum observed at any single checkpoint.
func (mt *memoryTracker) stats() (total, peak float64) {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	var maxIndex int64 = -1
	for _, samples := range mt.perSeries {
		for _, s := range samples {
			if s.index > maxIndex {
				maxIndex = s.index
			}
		}
	}
	if maxIndex < 0 {
		return 0, 0
	}

	// liveAt[w] accumulates total live cells, summed across every series,
	// at window index w. Each series contributes via its own sliding-window
	// sum over its last retain+1 widths, so the whole reduction costs
	// O(total width samples), not O(windows^2).
	liveAt := make([]float64, maxIndex+1)
	for _, samples := range mt.perSeries {
		ring := make([]int, 0, mt.retain+1)
		sum := 0
		for _, s := range samples {
			ring = append(ring, s.col)
			sum += s.col
			if len(ring) > mt.retain+1 {
				sum -= ring[0]
				ring = ring[1:]
			}
			if s.index >= 0 && s.index <= maxIndex {
				liveAt[s.index] += float64(sum * mt.row)
			}
		}
	}

	var sum float64
	for _, v := range liveAt {
		sum += v
		if v > peak {
			peak = v
		}
	}
	total = sum / float64(len(liveAt))
	return total, peak
}

// inWindowRange returns one series' live resource represented by windows in
// the half-open index range [first, last). Figure 1 uses this query-scoped
// value so a 1-window query pays for one window, while a 4- or 16-window query
// pays for exactly the windows it reads.
func (mt *memoryTracker) inWindowRange(series string, first, last int64) float64 {
	if last <= first {
		return 0
	}
	mt.mu.Lock()
	defer mt.mu.Unlock()
	var total int
	for _, sample := range mt.perSeries[series] {
		if sample.index >= first && sample.index < last {
			total += sample.col * mt.row
		}
	}
	return float64(total)
}

// Result is what a completed sizing-policy simulation exposes for
// eval/metrics to query: per-series, per-value frequency estimates and
// top-k answers over an arbitrary window range, plus the memory the policy
// used over the run.
type Result interface {
	// Estimate returns the policy's frequency estimate for value in series
	// over [mint, maxt), merged across every window the range spans, and
	// whether the range is covered by any retained window at all.
	Estimate(series string, value float64, mint, maxt int64) (float64, bool)
	// EstimateMany answers one range for many values while allowing an
	// implementation to merge that range only once.
	EstimateMany(series string, values []float64, mint, maxt int64) (map[float64]float64, bool)
	// TopK returns the policy's own top-k answer for series over
	// [mint, maxt), ranked by ITS OWN estimates (not ground truth),
	// highest first, and whether the range is covered.
	TopK(series string, k int, mint, maxt int64) ([]trace.ValueCount, bool)
	// HeavyHitters returns this implementation's own discovered candidates
	// whose merged estimate exceeds theta. It must not enumerate a shared
	// ground-truth domain: candidate discovery is part of the evaluated system.
	HeavyHitters(series string, theta float64, mint, maxt int64) ([]trace.ValueCount, bool)
	// Memory returns (total, peak) resource units (counter cells) the
	// policy used across the whole run -- see memoryTracker.stats.
	Memory() (total, peak float64)
	// MemoryInRange returns counter cells belonging to one series' queried
	// tumbling windows. mint and maxt use trace timestamps.
	MemoryInRange(series string, mint, maxt int64) float64
	// CandidateMemory returns average and peak live candidate entries. Entries
	// stay separate from counter cells because their byte cost is implementation
	// and runtime dependent.
	CandidateMemory() (total, peak float64)
	// EstimatedHHPrecision exposes a policy-native precision estimate when one
	// exists. SCREAM defines it for a just-closed single window; the other
	// policies deliberately return false.
	EstimatedHHPrecision(series string, mint, maxt int64) (float64, bool)
	// EstimatedErrorBound exposes a posterior additive Count-Min error bound
	// when the policy provides one. The IMC 2021 baseline computes it in batch
	// over the exact merged query range; other policies return false.
	EstimatedErrorBound(series string, mint, maxt int64) (float64, bool)
	// Close releases any resources the result holds (e.g. self-mending
	// sketch pages). Safe to call once, after all queries are done.
	Close() error
}
