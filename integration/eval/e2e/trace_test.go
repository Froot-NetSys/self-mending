package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcapgo"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

var t0 = time.Date(2026, 9, 1, 14, 0, 0, 0, time.UTC)

func TestTimeShiftIsWholeWindowsUpToNow(t *testing.T) {
	live := t0.Add(2*time.Minute + 30*time.Second) // not on the minute grid of now
	now := time.Date(2026, 10, 29, 1, 2, 47, 0, time.UTC)
	shift := TimeShift(now, live, time.Hour, 1, time.Minute)
	if shift%time.Minute != 0 {
		t.Fatalf("shift %s is not whole windows", shift)
	}
	if got := live.Add(shift); got.After(now) || now.Sub(got) >= time.Minute {
		t.Fatalf("live start shifted to %s, want within one window before %s", got, now)
	}
	// At 10x, a 50 m live trace takes 5 m of wall time: live starts 45 m (and
	// under a window) before now, so the trace end lands at about now + 5 m,
	// when the live phase ends.
	got := live.Add(TimeShift(now, live, 50*time.Minute, 10, time.Minute))
	if want := now.Add(-45 * time.Minute); got.After(want) || want.Sub(got) >= time.Minute {
		t.Fatalf("10x live start shifted to %s, want within one window before %s", got, want)
	}
	// A trace dated in the future shifts backwards, still flooring.
	if got := live.Add(TimeShift(live.Add(-90*time.Second), live, time.Hour, 1, time.Minute)); got != live.Add(-2*time.Minute) {
		t.Fatalf("negative shift lands at %s", got)
	}
}

func TestLiveStartIsTheFirstWindowBoundaryAfterPreload(t *testing.T) {
	if got := LiveStart(t0.Add(20*time.Millisecond), 2*time.Minute, time.Minute); got != t0.Add(3*time.Minute) {
		t.Fatalf("LiveStart = %s", got)
	}
	if got := LiveStart(t0, 2*time.Minute, time.Minute); got != t0.Add(2*time.Minute) {
		t.Fatalf("LiveStart on a boundary = %s", got)
	}
}

func TestPacing(t *testing.T) {
	wall := time.Date(2026, 10, 29, 1, 0, 0, 0, time.UTC)
	p := Pacing{TraceStart: t0, WallStart: wall, Speedup: 10}
	if got := p.WallAt(t0.Add(100 * time.Second)); got != wall.Add(10*time.Second) {
		t.Fatalf("WallAt = %s", got)
	}
	if got := p.TraceAt(wall.Add(10 * time.Second)); got != t0.Add(100*time.Second) {
		t.Fatalf("TraceAt = %s", got)
	}
	if got := (Pacing{TraceStart: t0, WallStart: wall, Speedup: 1}).WallAt(t0.Add(1500 * time.Millisecond)); got != wall.Add(1500*time.Millisecond) {
		t.Fatalf("real-time WallAt = %s", got)
	}
}

func TestQuerySchedule(t *testing.T) {
	// Speedup 10 x 10 s interval = 100 s trace step, plus every 1 m boundary.
	got := QuerySchedule(t0.Add(2*time.Minute), t0.Add(5*time.Minute), 100*time.Second, time.Minute)
	var want []time.Time
	for _, s := range []int{120, 180, 200, 240, 300} {
		want = append(want, t0.Add(time.Duration(s)*time.Second))
	}
	if len(got) != len(want) {
		t.Fatalf("schedule = %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Fatalf("schedule[%d] = %s, want %s", i, got[i], want[i])
		}
	}
	if OracleResolution(100*time.Second, time.Minute) != 20*time.Second || OracleResolution(10*time.Second, time.Minute) != 10*time.Second {
		t.Fatal("OracleResolution is gcd(step, window)")
	}
}

func TestEvalTimesSnapToTheWindowGrid(t *testing.T) {
	schedule := []time.Time{t0.Add(2 * time.Minute), t0.Add(2*time.Minute + 20*time.Second), t0.Add(3*time.Minute + 40*time.Second), t0.Add(4 * time.Minute)}
	got := EvalTimes(schedule, time.Minute)
	want := []time.Time{t0.Add(2 * time.Minute), t0.Add(3 * time.Minute), t0.Add(4 * time.Minute)}
	if len(got) != len(want) {
		t.Fatalf("EvalTimes = %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Fatalf("EvalTimes[%d] = %s, want %s", i, got[i], want[i])
		}
	}
	if e := EvalTime(t0.Add(59*time.Second+900*time.Millisecond), time.Minute); !e.Equal(t0) {
		t.Fatalf("EvalTime = %s, want %s", e, t0)
	}
}

// writePcap writes one 60-byte UDP packet per timestamp.
func writePcap(t *testing.T, path string, src byte, ts ...time.Time) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := pcapgo.NewWriter(f)
	if err := w.WriteFileHeader(96, layers.LinkTypeEthernet); err != nil {
		t.Fatal(err)
	}
	for _, at := range ts {
		pkt := make([]byte, 42)
		pkt[12], pkt[13] = 0x08, 0x00
		pkt[14], pkt[23] = 0x45, 17
		pkt[26], pkt[27], pkt[28], pkt[29] = 10, 0, 0, src
		pkt[30], pkt[31], pkt[32], pkt[33] = 10, 0, 1, 1
		if err := w.WritePacket(gopacket.CaptureInfo{Timestamp: at, CaptureLength: len(pkt), Length: 60}, pkt); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWalkTraceConcatenatesFilesBackToBack(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.pcap"), filepath.Join(dir, "b.pcap")
	writePcap(t, a, 1, t0.Add(10*time.Millisecond), t0.Add(14*time.Minute+59*time.Second+950*time.Millisecond))
	day2 := t0.Add(24 * time.Hour).Add(30 * time.Millisecond) // a capture from the next day
	writePcap(t, b, 2, day2, day2.Add(time.Second))
	var got []time.Time
	tr, err := WalkTrace([]string{a, b}, 100*time.Millisecond, 0, func(e pcapanomaly.Event) error { got = append(got, e.Timestamp); return nil })
	if err != nil {
		t.Fatal(err)
	}
	// b's first packet lands on the first flush boundary after a's last
	// packet (14:15:00.000), keeping b's own spacing.
	start2 := t0.Add(15 * time.Minute)
	if len(tr.Offsets) != 2 || tr.Offsets[0] != 0 || tr.Offsets[1] != start2.Sub(day2) {
		t.Fatalf("offsets = %v", tr.Offsets)
	}
	if len(got) != 4 || !got[2].Equal(start2) || !got[3].Equal(start2.Add(time.Second)) {
		t.Fatalf("trace times = %v", got)
	}
	if !tr.Start.Equal(t0.Add(10*time.Millisecond)) || !tr.End.Equal(start2.Add(time.Second+100*time.Millisecond)) || tr.Packets != 4 {
		t.Fatalf("trace = %+v", tr)
	}
	// -duration cuts the concatenated timeline.
	tr, err = WalkTrace([]string{a, b}, 100*time.Millisecond, 15*time.Minute, func(pcapanomaly.Event) error { return nil })
	if err != nil || tr.Packets != 3 || !tr.End.Equal(t0.Add(15*time.Minute+10*time.Millisecond)) {
		t.Fatalf("cut trace = %+v, %v", tr, err)
	}
}

// TestSmokePreloadAndLive replays a short slice into a real patched
// Prometheus: preload, then a live phase at 20x with concurrent queries. It is
// skipped unless E2E_PCAP and E2E_PROMETHEUS point to a pcap and a built
// binary; E2E_DURATION (default 6m) bounds the slice.
func TestSmokePreloadAndLive(t *testing.T) {
	pcap, binary := os.Getenv("E2E_PCAP"), os.Getenv("E2E_PROMETHEUS")
	if pcap == "" || binary == "" {
		t.Skip("set E2E_PCAP and E2E_PROMETHEUS to run the end-to-end smoke test")
	}
	duration := 6 * time.Minute
	if s := os.Getenv("E2E_DURATION"); s != "" {
		var err error
		if duration, err = time.ParseDuration(s); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	promConfig, err := filepath.Abs("../pcap_anomaly_detection/prometheus.yml")
	if err != nil {
		t.Fatal(err)
	}
	const window, flush = time.Minute, 100 * time.Millisecond
	tr, err := WalkTrace([]string{pcap}, flush, duration, func(pcapanomaly.Event) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	live := LiveStart(tr.Start, 2*window, window)
	schedules := RangeSchedules(QuerySchedule(live, tr.End, 200*time.Second, window), []time.Duration{window, 2 * window}, window, FirstWindowStart(tr.Start, window))
	queries := len(schedules[0].Slots) + len(schedules[1].Slots)
	cfg := RunConfig{Trace: tr, Flush: flush, LiveStart: live, Schedules: schedules, Speedup: 20, Window: window, Theta: 1e6, Mode: pcapanomaly.LabelsSourceOnly}
	yaml, err := SketchCacheYAML(ArmSMEWMAThr, SketchCacheConfig{Metric: "network_flow_bytes_observed", GroupBy: []string{"src_ip"}, Window: window, Retain: int(duration/window) + 2, InitCol: 1024, Controller: "aligned_ewma", TargetError: 1e5, Threshold: 1e6, SubSketches: 4})
	if err != nil {
		t.Fatal(err)
	}
	sketchPath := filepath.Join(dir, "sketch.yaml")
	if err := os.WriteFile(sketchPath, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	var exact map[RangeEval][]pcapanomaly.PrometheusTopK
	for i, arm := range []Arm{ArmExact, ArmSMEWMAThr} {
		pc := ProcessConfig{Binary: binary, PromConfig: promConfig, Dir: dir, Port: 19190 + i}
		if arm != ArmExact {
			pc.SketchConfigPath = sketchPath
		}
		p, err := StartPrometheus(ctx, arm, pc)
		if err != nil {
			t.Fatal(err)
		}
		run, err := Run(ctx, p, cfg)
		if err == nil && arm == ArmExact {
			exact, err = QueryAt(ctx, p.URL, pcapanomaly.LabelsSourceOnly, 1e6, window, run.Shift, RangeEvals(schedules, window), 2)
		}
		p.Stop()
		if err != nil {
			t.Fatal(err)
		}
		if run.Ingest.PreloadSamples == 0 || run.Ingest.LiveSamples == 0 || len(run.Queries) != queries {
			t.Fatalf("arm %s: ingest %+v, %d of %d queries", arm, run.Ingest, len(run.Queries), queries)
		}
		for _, q := range run.Queries {
			if len(q.Answer.TopK) == 0 || len(exact[RangeEval{Eval: q.Eval, Range: q.Range}]) == 0 {
				t.Errorf("arm %s at %s: empty answer", arm, q.Trace)
			}
		}
	}
}

// TestRangeSchedulesSkipPartialRanges: rule-style cadence (one slot per
// window boundary) with W in {1m, 5m}; the 5m queries start at the first
// boundary with 5 whole windows behind it.
func TestRangeSchedulesSkipPartialRanges(t *testing.T) {
	start := t0.Add(20 * time.Second) // first whole window starts at t0+1m
	schedule := QuerySchedule(t0.Add(2*time.Minute), t0.Add(8*time.Minute), time.Minute, time.Minute)
	got := RangeSchedules(schedule, []time.Duration{time.Minute, 5 * time.Minute}, time.Minute, FirstWindowStart(start, time.Minute))
	if len(got) != 2 || got[0].Range != time.Minute || got[1].Range != 5*time.Minute {
		t.Fatalf("schedules %+v", got)
	}
	if len(got[0].Slots) != 7 || !got[0].Slots[0].Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("1m slots %v, want every boundary 2m..8m", got[0].Slots)
	}
	if len(got[1].Slots) != 3 || !got[1].Slots[0].Equal(t0.Add(6*time.Minute)) {
		t.Fatalf("5m slots %v, want 6m, 7m, 8m", got[1].Slots)
	}
}
