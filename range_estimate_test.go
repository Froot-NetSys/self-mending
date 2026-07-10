package self_mending

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

func rangeTestWindows(t testing.TB, widths []int, nkeys int) []SelfMendingCountMinSketch {
	t.Helper()
	out := make([]SelfMendingCountMinSketch, 0, len(widths))
	for wi, col := range widths {
		s, err := NewSelfMeasuringCountMinSketch(5, col, testSeed, 0x1234, 32)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < nkeys; i++ {
			s.SelfMendingCMProcessing(fmt.Sprintf("k%d", i), float64((i%7)+1+wi))
		}
		out = append(out, s)
	}
	return out
}

// TestRangeEstimateEqualsMerge is the guard on Expand's copy semantics.
//
// RangeEstimate is only correct because Expand copies a key's cell verbatim into
// its widened position, so a key's cell value survives widening and the merged
// cell is exactly the per-window sum. If Expand ever splits a counter across the
// new columns instead of copying it, this identity breaks and this test fails.
func TestRangeEstimateEqualsMerge(t *testing.T) {
	// Mixed widths exercise the expansion path inside Merge; equal widths do not.
	for _, widths := range [][]int{{64}, {64, 64}, {32, 64, 128}, {128, 32, 64, 256}} {
		sks := rangeTestWindows(t, widths, 300)
		merged, err := Merge(sks)
		if err != nil {
			t.Fatalf("widths=%v Merge: %v", widths, err)
		}
		for i := 0; i < 300; i++ {
			key := fmt.Sprintf("k%d", i)
			want := merged.EstimateString(key)
			if got := RangeEstimate(key, sks); got != want {
				t.Fatalf("widths=%v key=%s: RangeEstimate=%v, Merge().EstimateString=%v",
					widths, key, got, want)
			}
		}
		// A key never inserted reads back zero from both.
		if got, want := RangeEstimate("absent", sks), merged.EstimateString("absent"); got != want {
			t.Errorf("widths=%v absent key: %v vs %v", widths, got, want)
		}
		_ = merged.FreeCountSketch()
		for _, s := range sks {
			_ = s.FreeCountSketch()
		}
	}
}

func TestRangeEstimateEmpty(t *testing.T) {
	if got := RangeEstimate("k", nil); got != 0 {
		t.Errorf("RangeEstimate over no sketches = %v, want 0", got)
	}
}

// TestTopKAgreesAcrossBreakEven: topK scores candidates directly while they are
// few and via a merged sketch once they are many. Both must rank identically.
func TestTopKAgreesAcrossBreakEven(t *testing.T) {
	build := func(heavyHitters, initCol int) (*SelfMendingSketches, labels.Labels) {
		t.Helper()
		cfg := TumblingConfig{
			WindowSize: 100, Origin: 0, Row: 4, Seed: testSeed, SplitSeed: 0x1234,
			InitCol: initCol, GlobalMinCMSCol: 16, Retain: 10,
			HeavyHitters: heavyHitters,
		}
		ps, err := NewSelfMendingSketches(cfg)
		if err != nil {
			t.Fatalf("NewSelfMendingSketches: %v", err)
		}
		lset := labels.FromStrings("__name__", "reqs")
		rng := rand.New(rand.NewSource(7))
		z := rand.NewZipf(rng, 1.2, 1.0, 255)
		for w := int64(0); w < 5; w++ {
			for i := 0; i < 4000; i++ {
				if err := ps.SketchInsertOrCreate(lset, w*100+int64(i%100), float64(z.Uint64())); err != nil {
					t.Fatalf("insert: %v", err)
				}
			}
		}
		return ps, lset
	}

	// Few candidates (cap 8, wide sketch) -> RangeEstimate path.
	few, lsetA := build(8, 512)
	defer few.Free()
	// Many candidates (cap 256, narrow sketch) -> merge path.
	many, lsetB := build(256, 64)
	defer many.Free()

	if got := rangeEstimateBreakEven(512); got <= 5*8 {
		t.Fatalf("break-even %d should exceed the few-candidate union", got)
	}
	if got := rangeEstimateBreakEven(64); got >= 256 {
		t.Fatalf("break-even %d should be under the many-candidate union", got)
	}

	for _, tc := range []struct {
		name string
		ps   *SelfMendingSketches
		lset labels.Labels
	}{{"few", few, lsetA}, {"many", many, lsetB}} {
		top, ok := tc.ps.TopK(tc.lset, 5, 0, 499)
		if !ok || len(top) == 0 {
			t.Fatalf("%s: TopK ok=%v len=%d", tc.name, ok, len(top))
		}
		// Whatever path ran, the scores must match a freshly merged sketch.
		mr, ok := tc.ps.MergeRange(tc.lset, 0, 499)
		if !ok || !mr.HasSketch {
			t.Fatalf("%s: MergeRange ok=%v", tc.name, ok)
		}
		for _, kc := range top {
			if want := mr.Sketch.EstimateString(kc.Key); kc.Count != want {
				t.Errorf("%s: key %s scored %v, merged sketch says %v", tc.name, kc.Key, kc.Count, want)
			}
		}
		_ = mr.Sketch.FreeCountSketch()
	}
}

func benchTopKScore(b *testing.B, nwin, col, ncand int) {
	sks := rangeTestWindows(b, repeatInt(col, nwin), 2000)
	cand := make([]string, ncand)
	for i := range cand {
		cand[i] = fmt.Sprintf("k%d", i)
	}
	b.ResetTimer()
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		for _, k := range cand {
			_ = RangeEstimate(k, sks)
		}
	}
}

func repeatInt(v, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func BenchmarkRangeEstimate24Windows32Keys(b *testing.B)  { benchTopKScore(b, 24, 1024, 32) }
func BenchmarkRangeEstimate24Windows128Keys(b *testing.B) { benchTopKScore(b, 24, 1024, 128) }

func BenchmarkMergeThenScore24Windows32Keys(b *testing.B) {
	sks := rangeTestWindows(b, repeatInt(1024, 24), 2000)
	cand := make([]string, 32)
	for i := range cand {
		cand[i] = fmt.Sprintf("k%d", i)
	}
	b.ResetTimer()
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		m, err := Merge(sks)
		if err != nil {
			b.Fatal(err)
		}
		for _, k := range cand {
			_ = m.EstimateString(k)
		}
		_ = m.FreeCountSketch()
	}
}
