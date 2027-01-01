package pcapanomaly

import (
	"testing"
	"time"
)

func TestProfilerWeightsBytesAndKeepsEmptyWindows(t *testing.T) {
	p := NewProfiler(10*time.Minute, 2)
	t0 := time.Unix(0, 0).UTC()
	p.Add(Event{Timestamp: t0.Add(time.Minute), SourceIP: "10.0.0.2", Bytes: 100})
	p.Add(Event{Timestamp: t0.Add(2 * time.Minute), SourceIP: "10.0.0.1", Bytes: 300})
	done := p.Add(Event{Timestamp: t0.Add(21 * time.Minute), SourceIP: "10.0.0.3", Bytes: 50})
	if len(done) != 2 || done[0].Bytes != 400 || done[0].TopK[0].SourceIP != "10.0.0.1" {
		t.Fatalf("unexpected first windows: %+v", done)
	}
	if done[1].Packets != 0 || done[1].Cardinality != 0 {
		t.Fatalf("idle window not preserved: %+v", done[1])
	}
}
