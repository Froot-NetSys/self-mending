package pcapanomaly

import (
	"testing"
	"time"
)

func TestFlowAggregatorFiveTupleAndFlush(t *testing.T) {
	a := NewFlowAggregator(time.Second)
	t0 := time.Unix(0, 0).UTC()
	e := Event{Timestamp: t0.Add(time.Millisecond), SourceIP: "a", DestIP: "b", SourcePort: 1, DestPort: 2, Protocol: "tcp", Bytes: 10}
	if got := a.Add(e); len(got) != 0 {
		t.Fatal(got)
	}
	e.Timestamp, e.Bytes = t0.Add(2*time.Millisecond), 7
	a.Add(e)
	e.Timestamp, e.SourcePort = t0.Add(time.Second), 3
	got := a.Add(e)
	if len(got) != 1 || got[0].Bytes != 17 || !got[0].Timestamp.Equal(t0.Add(time.Second)) {
		t.Fatalf("got %+v", got)
	}
}
