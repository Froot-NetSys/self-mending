package pcapanomaly

import (
	"math"
	"testing"
	"time"
)

func TestWeightedSketchTopK(t *testing.T) {
	r, err := NewSketchRunner(SketchConfig{Policy: PolicyFixed, Window: time.Minute, Rows: 4, InitialWidth: 64, MinWidth: 8, MaxWidth: 256, CandidateCapacity: 8, Retain: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t0 := time.Unix(0, 0)
	for i := 0; i < 5; i++ {
		_ = r.Add(Event{Timestamp: t0.Add(time.Duration(i) * time.Second), SourceIP: "a", Bytes: 100})
	}
	for i := 0; i < 10; i++ {
		_ = r.Add(Event{Timestamp: t0.Add(time.Duration(i) * time.Second), SourceIP: "b", Bytes: 10})
	}
	r.Finalize()
	got := r.TopK(2, t0, t0.Add(time.Minute))
	if len(got) != 2 || got[0].SourceIP != "a" {
		t.Fatalf("got %+v", got)
	}
	_, _, liveCandidates, peakCandidates := r.Memory()
	if liveCandidates != 2 || peakCandidates != 2 {
		t.Fatalf("candidate entries = live %d peak %d, want 2/2", liveCandidates, peakCandidates)
	}
}

func TestMemoryInRangeExcludesRetainedAndCurrentWindows(t *testing.T) {
	r, err := NewSketchRunner(SketchConfig{Policy: PolicyFixed, Window: time.Minute, Rows: 4, InitialWidth: 16, CandidateCapacity: 8, Retain: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t0 := time.Unix(0, 0)
	for minute := 0; minute < 3; minute++ {
		if err := r.Add(Event{Timestamp: t0.Add(time.Duration(minute) * time.Minute), SourceIP: "key", Bytes: 1}); err != nil {
			t.Fatal(err)
		}
	}
	cells, candidates := r.MemoryInRange(t0.Add(time.Minute), t0.Add(2*time.Minute))
	if cells != 64 || candidates != 1 {
		t.Fatalf("range memory = %d cells, %d candidates; want 64/1", cells, candidates)
	}
}

func TestEightSubSketchWidthsMustBeDivisible(t *testing.T) {
	base := SketchConfig{Policy: PolicySelfMending, Window: time.Minute, Rows: 5, InitialWidth: 16, MinWidth: 8, MaxWidth: 32, SubSketches: 8, CandidateCapacity: 8}
	if _, err := NewSketchRunner(base); err != nil {
		t.Fatalf("valid eight-subsketch config: %v", err)
	}
	base.InitialWidth = 14
	if _, err := NewSketchRunner(base); err == nil {
		t.Fatal("expected a non-divisible total width to be rejected")
	}
}

func TestEightSubSketchMinimumPreventsOneColumnPartitions(t *testing.T) {
	cfg := SketchConfig{Policy: PolicySelfMending, Window: time.Minute, Rows: 5, InitialWidth: 16, MinWidth: 8, MaxWidth: 32, SubSketches: 8, MinSubSketchWidth: 2, CandidateCapacity: 8}
	r, err := NewSketchRunner(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.cfg.MinWidth != 16 {
		t.Fatalf("effective minimum width = %d, want 16", r.cfg.MinWidth)
	}
	cfg.InitialWidth = 8
	if _, err := NewSketchRunner(cfg); err == nil {
		t.Fatal("expected total width with one column per subsketch to be rejected")
	}
}

func TestTrueErrorControllerUsesTrueTopKRelativeCollision(t *testing.T) {
	r, err := NewSketchRunner(SketchConfig{Policy: PolicyTrueError, Window: time.Minute, Rows: 5, InitialWidth: 16, MinWidth: 16, MaxWidth: 64, SubSketches: 8, MinSubSketchWidth: 2, ControllerTopK: 2, CandidateCapacity: 8, RelativeErrorTarget: 0.01, Retain: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t0 := time.Unix(0, 0)
	for key, n := range map[string]uint64{"heavy-a": 1000, "heavy-b": 500, "tail": 10} {
		if err := r.Add(Event{Timestamp: t0, SourceIP: key, Bytes: n}); err != nil {
			t.Fatal(err)
		}
	}
	_, want := trueTopKError(r.current, 2)
	if err := r.Add(Event{Timestamp: t0.Add(time.Minute), SourceIP: "next", Bytes: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.ControllerSignal(); math.Abs(got-want) > 1e-15 {
		t.Fatalf("controller signal = %g, want true top-k relative collision %g", got, want)
	}
}

func TestSelfMendingControllerUsesCandidateTailSignal(t *testing.T) {
	r, err := NewSketchRunner(SketchConfig{Policy: PolicySelfMending, Window: time.Minute, Rows: 5, InitialWidth: 16, MinWidth: 16, MaxWidth: 64, SubSketches: 8, MinSubSketchWidth: 2, ControllerTopK: 2, ControllerQuantile: 0.95, CandidateCapacity: 8, RelativeErrorTarget: 0.01, Retain: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t0 := time.Unix(0, 0)
	for key, n := range map[string]uint64{"heavy-a": 1000, "heavy-b": 500, "tail-a": 10, "tail-b": 5} {
		if err := r.Add(Event{Timestamp: t0, SourceIP: key, Bytes: n}); err != nil {
			t.Fatal(err)
		}
	}
	want := topKControllerRelativeSignal(r.current, 2, 0.95, 8)
	if err := r.Add(Event{Timestamp: t0.Add(time.Minute), SourceIP: "next", Bytes: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.ControllerSignal(); math.Abs(got-want) > 1e-15 {
		t.Fatalf("controller signal = %g, want candidate-tail relative unseen %g", got, want)
	}
}

func TestIMC21HybridUsesRelativePosteriorBound(t *testing.T) {
	r, err := NewSketchRunner(SketchConfig{Policy: PolicyIMC21Hybrid, Window: time.Minute, Rows: 5, InitialWidth: 16, MinWidth: 8, MaxWidth: 64, SubSketches: 8, CandidateCapacity: 8, RelativeErrorTarget: 0.01, IMC21Delta: 0.05, Retain: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t0 := time.Unix(0, 0)
	for key, n := range map[string]uint64{"a": 1000, "b": 500, "c": 250, "d": 125} {
		if err := r.Add(Event{Timestamp: t0, SourceIP: key, Bytes: n}); err != nil {
			t.Fatal(err)
		}
	}
	bound, err := r.current.plain.imc21ErrorBound(0.05)
	if err != nil {
		t.Fatal(err)
	}
	want := bound / float64(r.current.bytes)
	if err := r.Add(Event{Timestamp: t0.Add(time.Minute), SourceIP: "next", Bytes: 1}); err != nil {
		t.Fatal(err)
	}
	if got := r.ControllerSignal(); math.Abs(got-want) > 1e-15 {
		t.Fatalf("controller signal = %g, want relative IMC21 bound %g", got, want)
	}
}

func TestFixedAndIMC21UseIdenticalPlainMapping(t *testing.T) {
	t0 := time.Unix(0, 0)
	runners := make([]*SketchRunner, 0, 3)
	for _, policy := range []SketchPolicy{PolicyFixed, PolicyIMC21, PolicyIMC21Hybrid} {
		r, err := NewSketchRunner(SketchConfig{Policy: policy, Window: time.Minute, Rows: 5, InitialWidth: 32, MinWidth: 8, MaxWidth: 32, CandidateCapacity: 8, RelativeErrorTarget: 0.01})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for key, n := range map[string]uint64{"a": 100, "b": 50, "c": 25, "d": 10} {
			if err := r.Add(Event{Timestamp: t0, SourceIP: key, Bytes: n}); err != nil {
				t.Fatal(err)
			}
		}
		runners = append(runners, r)
	}
	for _, key := range []string{"a", "b", "c", "missing"} {
		want := runners[0].current.estimate(key)
		for i := 1; i < len(runners); i++ {
			if got := runners[i].current.estimate(key); got != want {
				t.Fatalf("policy %s estimate(%q) = %g, fixed = %g", runners[i].cfg.Policy, key, got, want)
			}
		}
	}
}

func TestFullCandidateHeapAddsUncertaintyFloor(t *testing.T) {
	r, err := NewSketchRunner(SketchConfig{Policy: PolicySelfMending, Window: time.Minute, Rows: 5, InitialWidth: 16, MinWidth: 16, MaxWidth: 64, SubSketches: 8, MinSubSketchWidth: 2, ControllerTopK: 1, ControllerQuantile: 0.95, CandidateCapacity: 2, RelativeErrorTarget: 0.01})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t0 := time.Unix(0, 0)
	for key, n := range map[string]uint64{"a": 1000, "b": 500, "c": 250} {
		if err := r.Add(Event{Timestamp: t0, SourceIP: key, Bytes: n}); err != nil {
			t.Fatal(err)
		}
	}
	boundary := math.MaxFloat64
	for _, candidate := range r.current.hh.Snapshot() {
		if candidate.Count < boundary {
			boundary = candidate.Count
		}
	}
	wantFloor := boundary / float64(r.current.bytes)
	if got := topKControllerRelativeSignal(r.current, 1, 0.95, 2); got < wantFloor {
		t.Fatalf("controller signal %g is below candidate floor %g", got, wantFloor)
	}
}
