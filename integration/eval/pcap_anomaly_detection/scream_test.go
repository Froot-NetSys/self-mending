package pcapanomaly

import (
	"testing"
	"time"
)

func TestScreamThresholdHH(t *testing.T) {
	r, err := NewScreamRunner(ScreamConfig{Window: time.Minute, Rows: 4, InitialWidth: 64, MinWidth: 8, MaxWidth: 128, InitialStep: 8, ThresholdBytes: 100, AccuracyLow: .5, AccuracyHigh: .8, Retain: 2})
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(0, 0)
	_ = r.Add(Event{Timestamp: t0, SourceIP: "hot", Bytes: 150})
	_ = r.Add(Event{Timestamp: t0, SourceIP: "cold", Bytes: 10})
	r.Finalize()
	got := r.HeavyHitters(t0, t0.Add(time.Minute))
	if len(got) != 1 || got[0].SourceIP != "hot" {
		t.Fatalf("%+v", got)
	}
	_, _, liveCandidates, peakCandidates := r.Memory()
	if liveCandidates != 1 || peakCandidates != 1 {
		t.Fatalf("candidate entries = live %d peak %d, want 1/1", liveCandidates, peakCandidates)
	}
}
