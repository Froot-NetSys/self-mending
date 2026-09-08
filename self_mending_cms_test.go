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
	// The first insertion has a known zero-error empty source. Later probes are
	// unavailable because the sibling remains empty, so they are not recorded.
	if total := s.UnseenSamplesCMS1() + s.UnseenSamplesCMS2(); total != 1 {
		t.Errorf("total unseen samples = %d, want 1", total)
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

	if got := s.UnseenSamplesCMS1() + s.UnseenSamplesCMS2(); got == 0 || got > total {
		t.Errorf("total unseen samples = %d, want in [1,%d]", got, total)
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
// processed, the raw unseen error from cms2 is 3. Scaling it from cms2's mass
// to cms1's pre-update mass produces source-error samples 0 and 1.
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
	// a's scaled source-error samples are 0 and 1 -> avg 0.5 for cms1.
	if got := s.AvgUnseenErrorCMS1(); got != 0.5 {
		t.Errorf("avg unseen error cms1 = %v, want 0.5", got)
	}
	// b's probes saw an empty cms1, so cms2's estimated error remains zero.
	if got := s.AvgUnseenErrorCMS2(); got != 0 {
		t.Errorf("avg unseen error cms2 = %v, want 0", got)
	}
	if got := s.UnseenSamplesCMS1(); got != 2 {
		t.Errorf("unseen samples cms1 = %d, want 2", got)
	}
	if got := s.UnseenSamplesCMS2(); got != 1 {
		t.Errorf("unseen samples cms2 = %d, want 1", got)
	}
}

func TestScaleUnseenErrorBySubSketchMass(t *testing.T) {
	if got, ok := scaleUnseenError(1, 100, 10); !ok || got != 10 {
		t.Fatalf("scaleUnseenError(1, 100, 10) = (%v,%v), want (10,true)", got, ok)
	}
	if got, ok := scaleUnseenError(7, 0, 0); !ok || got != 0 {
		t.Fatalf("scaleUnseenError for empty source = (%v,%v), want (0,true)", got, ok)
	}
	if got, ok := scaleUnseenError(7, 100, 0); ok || got != 0 {
		t.Fatalf("scaleUnseenError with unavailable probe = (%v,%v), want (0,false)", got, ok)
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

	// b contributes eight units of mass. a's first update has an empty source,
	// while its second scales b's eight-unit probe to a's two-unit prior mass.
	s.SelfMendingCMProcessing(b, 8)
	s.SelfMendingCMProcessing(a, 2)
	s.SelfMendingCMProcessing(a, 2)

	if got, want := s.totalInsertedMass, 12.0; got != want {
		t.Fatalf("totalInsertedMass = %v, want %v", got, want)
	}
	if got, want := s.AvgRelativeUnseenError(cms1), 1.0/12.0; got != want {
		t.Fatalf("AvgRelativeUnseenError(cms1) = %v, want %v", got, want)
	}
	if got, want := s.EWMARelativeUnseenError(cms1), EWMAUnseenAlpha/6.0; math.Abs(got-want) > 1e-15 {
		t.Fatalf("EWMARelativeUnseenError(cms1) = %v, want %v", got, want)
	}
	// cms1 has two observations and cms2 has one, all starting from zero.
	if got, want := s.WeightedAvgEWMARelativeUnseenError(), EWMAUnseenAlpha/9.0; math.Abs(got-want) > 1e-15 {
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
	s.SelfMendingCMProcessing(a, 2)
	s.SelfMendingCMProcessing(b, -8)
	s.SelfMendingCMProcessing(a, 2)

	if got, want := s.totalInsertedMass, 12.0; got != want {
		t.Fatalf("totalInsertedMass = %v, want %v", got, want)
	}
	if got, want := s.AvgRelativeUnseenError(cms1), 1.0/12.0; math.Abs(got-want) > 1e-12 {
		t.Fatalf("AvgRelativeUnseenError(cms1) = %v, want nonnegative %v", got, want)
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
		if clone.insertedMass[i] != original.insertedMass[i] {
			t.Fatalf("clone insertedMass[%d] = %v, want %v", i, clone.insertedMass[i], original.insertedMass[i])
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
	clone.insertedMass[0] += 100
	if clone.insertedMass[0] == original.insertedMass[0] {
		t.Fatalf("clone shares insertedMass storage with original")
	}
}
