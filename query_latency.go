package self_mending

import "time"

// QueryLatencyMode controls optional query-path timing. The default disabled
// mode executes the original path without reading the clock.
type QueryLatencyMode uint8

const (
	QueryLatencyDisabled QueryLatencyMode = iota
	QueryLatencyEndToEnd
	QueryLatencyPhases
)

// QueryLatency reports one query's wall-clock latency. In EndToEnd mode only
// Total is populated. In Phases mode the applicable internal fields are also
// populated; their sum may differ slightly from Total because orchestration,
// locking, and clock reads are included only in Total. FinalComputation covers
// candidate collection, scoring, and ranking for TopKWithLatency.
type QueryLatency struct {
	Total            time.Duration
	Clone            time.Duration
	PhysicalExpand   time.Duration
	VirtualExpand    time.Duration
	Accumulator      time.Duration
	CounterMerge     time.Duration
	FinalComputation time.Duration
}

type queryLatencyRecorder struct {
	mode    QueryLatencyMode
	timings QueryLatency
}

func newQueryLatencyRecorder(mode QueryLatencyMode) *queryLatencyRecorder {
	if mode == QueryLatencyDisabled {
		return nil
	}
	return &queryLatencyRecorder{mode: mode}
}

type queryPhase uint8

const (
	phaseClone queryPhase = iota
	phasePhysicalExpand
	phaseVirtualExpand
	phaseAccumulator
	phaseCounterMerge
	phaseFinalComputation
)

func measurePhase(r *queryLatencyRecorder, phase queryPhase, fn func() error) error {
	if r == nil || r.mode != QueryLatencyPhases {
		return fn()
	}
	start := time.Now()
	err := fn()
	elapsed := time.Since(start)
	switch phase {
	case phaseClone:
		r.timings.Clone += elapsed
	case phasePhysicalExpand:
		r.timings.PhysicalExpand += elapsed
	case phaseVirtualExpand:
		r.timings.VirtualExpand += elapsed
	case phaseAccumulator:
		r.timings.Accumulator += elapsed
	case phaseCounterMerge:
		r.timings.CounterMerge += elapsed
	case phaseFinalComputation:
		r.timings.FinalComputation += elapsed
	}
	return err
}
