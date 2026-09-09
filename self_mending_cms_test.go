package self_mending

import (
	"fmt"
	"math"
	"testing"
)

func TestSelfMendingValidation(t *testing.T) {
	seeds := testSeed
	cases := []struct {
		name  string
		row   int
		col   int
		seeds uint64
	}{
		{"row <= 0", 0, 16, seeds},
		{"col <= 0", CM_ROW_NO, 0, seeds},
		{"odd col", CM_ROW_NO, 15, seeds},
	}
	for _, c := range cases {
		if _, err := NewSelfMeasuringCountMinSketch(c.row, c.col, c.seeds, 99, c.col); err == nil {
			t.Errorf("%s: expected error, got nil", c.name)
		}
	}
}

func TestSelfMendingSplitDeterministic(t *testing.T) {
	seeds := testSeed
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, 12345, CM_MIN_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	for i := 0; i < 100; i++ {
		k := fmt.Sprintf("key-%d", i)
		first := s.splitIndex(k)
		if first != cms1 && first != cms2 {
			t.Fatalf("splitIndex(%q) = %d, want 0 or 1", k, first)
		}
		for j := 0; j < 5; j++ {
			if got := s.splitIndex(k); got != first {
				t.Fatalf("splitIndex(%q) not deterministic: %d then %d", k, first, got)
			}
		}
	}
}

func TestProbeCyclicNextIsDefault(t *testing.T) {
	s := testNewSelfMendingCMS(t, 2, 16, 4, testSeed, 12345, 8)
	defer s.FreeCountSketch()

	h := s.cm[0].baseHash("key")
	for source := 0; source < s.NumSubSketches(); source++ {
		if got, want := s.probeSketchIndex(h, source), (source+1)%s.NumSubSketches(); got != want {
			t.Fatalf("probe from %d = %d, want %d", source, got, want)
		}
	}
	if s.probeSequence != 0 {
		t.Fatalf("cyclic-next advanced random sequence to %d", s.probeSequence)
	}
}

func TestProbeRandomOtherExcludesSourceAndCoversPeers(t *testing.T) {
	newRandom := func() SelfMendingCountMinSketch {
		s, err := NewSelfMeasuringCountMinSketchWithProbePolicy(
			2, 16, 4, testSeed, 12345, 8, ProbeRandomOther, 9876,
		)
		if err != nil {
			t.Fatalf("NewSelfMeasuringCountMinSketchWithProbePolicy: %v", err)
		}
		return s
	}

	a, b := newRandom(), newRandom()
	defer a.FreeCountSketch()
	defer b.FreeCountSketch()

	h := a.cm[0].baseHash("repeated-key")
	const source = 2
	seen := make(map[int]bool)
	for i := 0; i < 256; i++ {
		gotA := a.probeSketchIndex(h, source)
		gotB := b.probeSketchIndex(h, source)
		if gotA != gotB {
			t.Fatalf("seeded random policy diverged at sample %d: %d != %d", i, gotA, gotB)
		}
		if gotA == source || gotA < 0 || gotA >= a.NumSubSketches() {
			t.Fatalf("random probe target %d is invalid for source %d", gotA, source)
		}
		seen[gotA] = true
	}
	if len(seen) != a.NumSubSketches()-1 {
		t.Fatalf("random probing reached %d peers, want %d", len(seen), a.NumSubSketches()-1)
	}
}

func TestProbeRandomOtherCloneContinuesSequence(t *testing.T) {
	s, err := NewSelfMeasuringCountMinSketchWithProbePolicy(
		2, 16, 4, testSeed, 12345, 8, ProbeRandomOther, 9876,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer s.FreeCountSketch()

	h := s.cm[0].baseHash("repeated-key")
	for i := 0; i < 17; i++ {
		s.probeSketchIndex(h, 2)
	}
	clone, err := s.Clone()
	if err != nil {
		t.Fatal(err)
	}
	defer clone.FreeCountSketch()

	for i := 0; i < 64; i++ {
		if got, want := clone.probeSketchIndex(h, 2), s.probeSketchIndex(h, 2); got != want {
			t.Fatalf("clone sequence diverged at %d: got %d, want %d", i, got, want)
		}
	}
}

func TestProbePolicyMergeStateAndValidation(t *testing.T) {
	newSketch := func(policy ProbePolicy, seed uint64) SelfMendingCountMinSketch {
		s, err := NewSelfMeasuringCountMinSketchWithProbePolicy(
			2, 16, 4, testSeed, 12345, 8, policy, seed,
		)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	a, b := newSketch(ProbeRandomOther, 99), newSketch(ProbeRandomOther, 99)
	defer a.FreeCountSketch()
	defer b.FreeCountSketch()
	h := a.cm[0].baseHash("key")
	for i := 0; i < 3; i++ {
		a.probeSketchIndex(h, 0)
	}
	for i := 0; i < 5; i++ {
		b.probeSketchIndex(h, 0)
	}
	merged, err := Merge([]SelfMendingCountMinSketch{a, b})
	if err != nil {
		t.Fatal(err)
	}
	defer merged.FreeCountSketch()
	if merged.probePolicy != ProbeRandomOther || merged.probeSeed != 99 || merged.probeSequence != 8 {
		t.Fatalf("merged probe state = (%v,%d,%d), want (%v,99,8)", merged.probePolicy, merged.probeSeed, merged.probeSequence, ProbeRandomOther)
	}

	differentSeed := newSketch(ProbeRandomOther, 100)
	defer differentSeed.FreeCountSketch()
	if _, err := Merge([]SelfMendingCountMinSketch{a, differentSeed}); err == nil {
		t.Fatal("merge with different random probe seeds succeeded")
	}
	differentPolicy := newSketch(ProbeCyclicNext, 123)
	defer differentPolicy.FreeCountSketch()
	if differentPolicy.probeSeed != 0 {
		t.Fatalf("ignored cyclic-next seed was not canonicalized: %d", differentPolicy.probeSeed)
	}
	if _, err := Merge([]SelfMendingCountMinSketch{a, differentPolicy}); err == nil {
		t.Fatal("merge with different probe policies succeeded")
	}
}

func TestProbePolicyValidation(t *testing.T) {
	if _, err := NewSelfMeasuringCountMinSketchWithProbePolicy(
		2, 8, 2, testSeed, 12345, 4, ProbePolicy(99), 1,
	); err == nil {
		t.Fatal("invalid probe policy error = nil")
	}
	if _, err := NewSelfMeasuringCountMinSketchWithProbePolicy(
		2, 4, 1, testSeed, 12345, 4, ProbeRandomOther, 1,
	); err == nil {
		t.Fatal("random-other with one sub-sketch error = nil")
	}
}

func TestSelfMendingBasicCount(t *testing.T) {
	seeds := testSeed
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, 777, CM_MIN_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	const n = 50
	for i := 0; i < n; i++ {
		s.SelfMendingCMProcessing("hello", 1)
	}

	if got := s.EstimateString("hello"); got < n {
		t.Errorf("count(hello) = %v, want >= %d", got, n)
	}
	// Every processed item records exactly one unseen-error sample on the
	// sibling sub-sketch, so the two counters must sum to the call count.
	if total := s.UnseenSamplesCMS1() + s.UnseenSamplesCMS2(); total != n {
		t.Errorf("total unseen samples = %d, want %d", total, n)
	}
}

func TestSelfMendingUnseenSamplesInvariant(t *testing.T) {
	seeds := testSeed
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, 555, CM_MIN_COL_NO)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	const total = 1000
	for i := 0; i < total; i++ {
		s.SelfMendingCMProcessing(fmt.Sprintf("k%d", i%37), 1)
	}

	if got := s.UnseenSamplesCMS1() + s.UnseenSamplesCMS2(); got != total {
		t.Errorf("total unseen samples = %d, want %d", got, total)
	}
	if e := s.AvgUnseenErrorCMS1(); e < 0 {
		t.Errorf("avg unseen error cms1 = %v, want >= 0", e)
	}
	if e := s.AvgUnseenErrorCMS2(); e < 0 {
		t.Errorf("avg unseen error cms2 = %v, want >= 0", e)
	}
	// An out-of-range sketch index is defined to return 0.
	if e := s.AvgUnseenError(5); e != 0 {
		t.Errorf("AvgUnseenError(out-of-range) = %v, want 0", e)
	}
}

// findKeyWithSplit returns a key that routes to the requested sub-sketch.
func findKeyWithSplit(s SelfMendingCountMinSketch, want int) string {
	for i := 0; i < 1_000_000; i++ {
		k := fmt.Sprintf("probe-%d", i)
		if s.splitIndex(k) == want {
			return k
		}
	}
	panic("no key found for requested split")
}

// With col=2 each sub-sketch has a single column, so every key collides into
// that one cell and all estimates are exact. This lets us assert the exact
// unseen-error value the self-measuring mechanism reports.
//
// We insert b three times (into cms2), then a twice (into cms1). When a is
// processed, the unseen error is measured against cms2, which already holds 3
// counts in its shared cell, so each of a's two inserts records an error of 3.
func TestSelfMendingUnseenErrorDeterministic(t *testing.T) {
	seeds := testSeed
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, 2, seeds, 31337, 2)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	if s.SubSketchCol() != 1 {
		t.Fatalf("SubSketchCol() = %d, want 1", s.SubSketchCol())
	}

	a := findKeyWithSplit(s, cms1) // routes to sub-sketch 0
	b := findKeyWithSplit(s, cms2) // routes to sub-sketch 1

	for i := 0; i < 3; i++ {
		s.SelfMendingCMProcessing(b, 1)
	}
	for i := 0; i < 2; i++ {
		s.SelfMendingCMProcessing(a, 1)
	}

	if got := s.EstimateString(a); got != 2 {
		t.Errorf("count(a) = %v, want 2", got)
	}
	if got := s.EstimateString(b); got != 3 {
		t.Errorf("count(b) = %v, want 3", got)
	}
	// b's inserts measured the unseen error on cms1, which was empty -> 0.
	if got := s.AvgUnseenErrorCMS1(); got != 0 {
		t.Errorf("avg unseen error cms1 = %v, want 0", got)
	}
	// a's inserts measured the unseen error on cms2, which held 3 -> avg 3.
	if got := s.AvgUnseenErrorCMS2(); got != 3 {
		t.Errorf("avg unseen error cms2 = %v, want 3", got)
	}
	wantEWMA := 3.0
	if got := s.EWMAUnseenError(cms2); math.Abs(got-wantEWMA) > 1e-12 {
		t.Errorf("EWMA unseen error cms2 = %v, want first-sample initialized %v", got, wantEWMA)
	}
	if got := s.UnseenSamplesCMS1(); got != 3 {
		t.Errorf("unseen samples cms1 = %d, want 3", got)
	}
	if got := s.UnseenSamplesCMS2(); got != 2 {
		t.Errorf("unseen samples cms2 = %d, want 2", got)
	}
}

func TestRelativeUnseenErrorUsesInsertedMassAndTracksEWMA(t *testing.T) {
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, 2, testSeed, 31337, 2)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	a := findKeyWithSplit(s, cms1)
	b := findKeyWithSplit(s, cms2)

	// b contributes eight units of mass. When a is inserted, probing b's
	// one-column sub-sketch observes eight units against ten total units.
	s.SelfMendingCMProcessing(b, 8)
	s.SelfMendingCMProcessing(a, 2)

	if got, want := s.totalInsertedMass, 10.0; got != want {
		t.Fatalf("totalInsertedMass = %v, want %v", got, want)
	}
	if got, want := s.AvgRelativeUnseenError(cms2), 0.8; got != want {
		t.Fatalf("AvgRelativeUnseenError(cms2) = %v, want %v", got, want)
	}
	if got, want := s.EWMARelativeUnseenError(cms2), 0.8; got != want {
		t.Fatalf("EWMARelativeUnseenError(cms2) = %v, want %v", got, want)
	}
	// One zero observation for cms1 and one 0.8 observation for cms2.
	if got, want := s.WeightedAvgEWMARelativeUnseenError(), 0.4; got != want {
		t.Fatalf("WeightedAvgEWMARelativeUnseenError = %v, want %v", got, want)
	}
}

func TestRelativeUnseenErrorUsesAbsoluteMassForSignedDelta(t *testing.T) {
	s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, 2, testSeed, 31337, 2)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.FreeCountSketch()

	a := findKeyWithSplit(s, cms1)
	b := findKeyWithSplit(s, cms2)
	s.SelfMendingCMProcessing(b, -8)
	s.SelfMendingCMProcessing(a, 2)

	if got, want := s.totalInsertedMass, 10.0; got != want {
		t.Fatalf("totalInsertedMass = %v, want %v", got, want)
	}
	if got, want := s.AvgRelativeUnseenError(cms2), 0.8; got != want {
		t.Fatalf("AvgRelativeUnseenError(cms2) = %v, want nonnegative %v", got, want)
	}
}

func TestRelativeUnseenErrorIsInvariantToDeltaScale(t *testing.T) {
	newSketch := func() SelfMendingCountMinSketch {
		s, err := NewSelfMeasuringCountMinSketch(CM_ROW_NO, 2, testSeed, 31337, 2)
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return s
	}

	base := newSketch()
	scaled := newSketch()
	defer base.FreeCountSketch()
	defer scaled.FreeCountSketch()

	a := findKeyWithSplit(base, cms1)
	b := findKeyWithSplit(base, cms2)
	for _, update := range []struct {
		key   string
		delta float64
	}{{b, 8}, {a, 2}, {a, 3}, {b, 5}} {
		base.SelfMendingCMProcessing(update.key, update.delta)
		scaled.SelfMendingCMProcessing(update.key, 100*update.delta)
	}

	for i := 0; i < base.NumSubSketches(); i++ {
		if got, want := scaled.AvgRelativeUnseenError(i), base.AvgRelativeUnseenError(i); math.Abs(got-want) > 1e-12 {
			t.Fatalf("AvgRelativeUnseenError(%d) = %v after scaling, want %v", i, got, want)
		}
		if got, want := scaled.EWMARelativeUnseenError(i), base.EWMARelativeUnseenError(i); math.Abs(got-want) > 1e-12 {
			t.Fatalf("EWMARelativeUnseenError(%d) = %v after scaling, want %v", i, got, want)
		}
	}
}

func TestSelfMendingCountMinSketchCloneCopiesStateAndDoesNotShareStorage(t *testing.T) {
	seeds := testSeed

	original, err := NewSelfMeasuringCountMinSketch(2, 8, seeds, 12345, 4)
	if err != nil {
		t.Fatalf("NewSelfMeasuringCountMinSketch original: %v", err)
	}
	defer func() { _ = original.FreeCountSketch() }()

	original.SelfMendingCMProcessing("apple", 3)
	original.SelfMendingCMProcessing("apple", 4)
	original.SelfMendingCMProcessing("banana", 5)

	clone, err := original.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	defer func() { _ = clone.FreeCountSketch() }()

	if clone.Row() != original.Row() {
		t.Fatalf("clone row = %d, want %d", clone.Row(), original.Row())
	}
	if clone.SubSketchCol() != original.SubSketchCol() {
		t.Fatalf("clone subCol = %d, want %d", clone.SubSketchCol(), original.SubSketchCol())
	}
	if clone.NumSubSketches() != original.NumSubSketches() {
		t.Fatalf("clone sub-sketch count = %d, want %d", clone.NumSubSketches(), original.NumSubSketches())
	}
	if clone.splitSeed != original.splitSeed {
		t.Fatalf("clone splitSeed = %d, want %d", clone.splitSeed, original.splitSeed)
	}

	for i := range original.cm {
		if clone.cm[i].Row() != original.cm[i].Row() ||
			clone.cm[i].Col() != original.cm[i].Col() {
			t.Fatalf(
				"clone cm[%d] shape = (%d,%d), want (%d,%d)",
				i,
				clone.cm[i].Row(),
				clone.cm[i].Col(),
				original.cm[i].Row(),
				original.cm[i].Col(),
			)
		}

		total := 3*original.cm[i].n + 2*original.cm[i].row
		for cell := 0; cell < total; cell++ {
			got := clone.cm[i].pages[cell>>pageShift][cell&pageMask]
			want := original.cm[i].pages[cell>>pageShift][cell&pageMask]
			if got != want {
				t.Fatalf("clone cm[%d] cell %d = %v, want %v", i, cell, got, want)
			}
		}
	}

	for i := range original.cm {
		if clone.unseenSum[i] != original.unseenSum[i] {
			t.Fatalf("clone unseenSum[%d] = %v, want %v", i, clone.unseenSum[i], original.unseenSum[i])
		}
		if clone.unseenSamples[i] != original.unseenSamples[i] {
			t.Fatalf("clone unseenSamples[%d] = %v, want %v", i, clone.unseenSamples[i], original.unseenSamples[i])
		}
		if clone.EWMAUnseenAvg[i] != original.EWMAUnseenAvg[i] {
			t.Fatalf("clone EWMAUnseenAvg[%d] = %v, want %v", i, clone.EWMAUnseenAvg[i], original.EWMAUnseenAvg[i])
		}
		if clone.EWMARelativeUnseenAvg[i] != original.EWMARelativeUnseenAvg[i] {
			t.Fatalf("clone EWMARelativeUnseenAvg[%d] = %v, want %v", i, clone.EWMARelativeUnseenAvg[i], original.EWMARelativeUnseenAvg[i])
		}
		if clone.ewmaRelativeUnseenZero[i] != original.ewmaRelativeUnseenZero[i] {
			t.Fatalf("clone ewmaRelativeUnseenZero[%d] = %v, want %v", i, clone.ewmaRelativeUnseenZero[i], original.ewmaRelativeUnseenZero[i])
		}
	}

	clone.cm[0].pages[0][0] += 100
	if clone.cm[0].pages[0][0] == original.cm[0].pages[0][0] {
		t.Fatalf("clone shares inner CMS page storage with original")
	}

	clone.unseenSum[0] += 100
	if clone.unseenSum[0] == original.unseenSum[0] {
		t.Fatalf("clone shares unseenSum storage with original")
	}

	clone.unseenSamples[0]++
	if clone.unseenSamples[0] == original.unseenSamples[0] {
		t.Fatalf("clone shares unseenSamples storage with original")
	}

	clone.EWMAUnseenAvg[0] += 100
	if clone.EWMAUnseenAvg[0] == original.EWMAUnseenAvg[0] {
		t.Fatalf("clone shares EWMAUnseenAvg storage with original")
	}

	clone.EWMARelativeUnseenAvg[0] += 100
	if clone.EWMARelativeUnseenAvg[0] == original.EWMARelativeUnseenAvg[0] {
		t.Fatalf("clone shares EWMARelativeUnseenAvg storage with original")
	}
	clone.ewmaRelativeUnseenZero[0] += 100
	if clone.ewmaRelativeUnseenZero[0] == original.ewmaRelativeUnseenZero[0] {
		t.Fatalf("clone shares ewmaRelativeUnseenZero storage with original")
	}
}
