package pcapanomaly

import "time"

type FlowKey struct {
	SourceIP, DestIP     string
	SourcePort, DestPort uint16
	Protocol             string
}

type FlowDelta struct {
	Timestamp time.Time
	Key       FlowKey
	Bytes     uint64
}

// FlowAggregator combines packets by directional five-tuple in aligned flush
// intervals. Add returns the completed interval before adding the new packet.
type FlowAggregator struct {
	interval time.Duration
	start    time.Time
	flows    map[FlowKey]uint64
}

func NewFlowAggregator(interval time.Duration) *FlowAggregator {
	return &FlowAggregator{interval: interval}
}

func (a *FlowAggregator) Add(e Event) []FlowDelta {
	bucket := e.Timestamp.Truncate(a.interval)
	var out []FlowDelta
	if a.flows == nil {
		a.start, a.flows = bucket, make(map[FlowKey]uint64)
	}
	if bucket.After(a.start) {
		out = a.flush()
		a.start, a.flows = bucket, make(map[FlowKey]uint64)
	}
	key := FlowKey{e.SourceIP, e.DestIP, e.SourcePort, e.DestPort, e.Protocol}
	a.flows[key] += e.Bytes
	return out
}

func (a *FlowAggregator) Flush() []FlowDelta { return a.flush() }

func (a *FlowAggregator) flush() []FlowDelta {
	if a.flows == nil {
		return nil
	}
	out := make([]FlowDelta, 0, len(a.flows))
	t := a.start.Add(a.interval)
	for key, bytes := range a.flows {
		out = append(out, FlowDelta{t, key, bytes})
	}
	return out
}
