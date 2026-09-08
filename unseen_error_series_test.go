package self_mending

import (
	"math"
	"testing"

	"github.com/prometheus/prometheus/model/labels"
)

// unseenSeriesConfig: small windows + a narrow initial sketch so the skewed
// workload collides and the self-measured unseen error is clearly non-zero.
func unseenSeriesConfig() TumblingConfig {
	return TumblingConfig{
		WindowSize:      1000,
		Origin:          0,
		Row:             4,
		Seed:            testSeed,
		SplitSeed:       0x1234,
		InitCol:         16,
		Retain:          8,
		TargetError:     1.0,
		GlobalMinCMSCol: 16,
	}
}

// skewedVal maps i to one of ~40 distinct values, skewed toward small ones, so
// the sub-sketches collide within their narrow width.

func skewedVal(i int) float64 {
	return float64((i * 17) % 400)
}

func TestManagerSeriesUnseenErrorMatchesWindowMean(t *testing.T) {
	m, err := NewTumblingWindowManager(unseenSeriesConfig())
	if err != nil {
		t.Fatalf("NewTumblingWindowManager: %v", err)
	}
	const id = "series-a"
	// Fill windows 0, 1, 2 (ascending so nothing is dropped as late).
	for w := int64(0); w < 3; w++ {
		for i := 0; i < 400; i++ {
			if err := m.Insert(id, w*1000+int64(i%1000), skewedVal(i)); err != nil {
				t.Fatalf("Insert: %v", err)
			}
		}
	}

	got, ok := m.WeightedAvgEWMAUnseenError(id)
	if !ok {
		t.Fatalf("expected a per-series unseen error for %q", id)
	}
	if got <= 0 {
		t.Fatalf("per-series unseen error = %v, want > 0", got)
	}

	// Expected: the sample-weighted mean of each window's unseen error.
	var weighted float64
	var total uint64
	for w := int64(0); w < 3; w++ {
		st, ok := m.WindowStatsAt(id, w*1000+1)
		if !ok {
			t.Fatalf("WindowStatsAt(window %d) missing", w)
		}
		weighted += st.WeightedAvgEWMAUnseenError * float64(st.Samples)
		total += st.Samples
	}
	want := weighted / float64(total)
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("per-series unseen error = %v, want %v (weighted window mean)", got, want)
	}

	// The running-average variant is also populated and non-negative.
	if avg, ok := m.WeightedAvgUnseenError(id); !ok || avg < 0 {
		t.Errorf("WeightedAvgUnseenError = (%v, %v), want (>=0, true)", avg, ok)
	}
	if relative, ok := m.WeightedAvgEWMARelativeUnseenError(id); !ok || relative < 0 {
		t.Errorf("WeightedAvgEWMARelativeUnseenError = (%v, %v), want (>=0, true)", relative, ok)
	}
}

func TestManagerSeriesUnseenErrorUnknown(t *testing.T) {
	m, err := NewTumblingWindowManager(unseenSeriesConfig())
	if err != nil {
		t.Fatalf("NewTumblingWindowManager: %v", err)
	}
	if v, ok := m.WeightedAvgEWMAUnseenError("nope"); ok || v != 0 {
		t.Errorf("unknown series = (%v, %v), want (0, false)", v, ok)
	}
	if v, ok := m.WeightedAvgEWMARelativeUnseenError("nope"); ok || v != 0 {
		t.Errorf("unknown relative series = (%v, %v), want (0, false)", v, ok)
	}
}

func TestIndexSeriesUnseenError(t *testing.T) {
	ps, err := NewSelfMendingSketches(unseenSeriesConfig())
	if err != nil {
		t.Fatalf("NewSelfMendingSketches: %v", err)
	}
	lset := labels.FromStrings("__name__", "reqs", "job", "api")
	for w := int64(0); w < 3; w++ {
		for i := 0; i < 400; i++ {
			if err := ps.SketchInsertOrCreate(lset, w*1000+int64(i%1000), skewedVal(i)); err != nil {
				t.Fatalf("SketchInsertOrCreate: %v", err)
			}
		}
	}

	got, ok := ps.WeightedAvgEWMAUnseenError(lset)
	if !ok || got <= 0 {
		t.Fatalf("per-series unseen error = (%v, %v), want (>0, true)", got, ok)
	}

	// Consistency with the per-window stats, weighted by sample count.
	var weighted float64
	var total uint64
	for w := int64(0); w < 3; w++ {
		st, ok := ps.WindowStatsAt(lset, w*1000+1)
		if !ok {
			t.Fatalf("WindowStatsAt(window %d) missing", w)
		}
		weighted += st.WeightedAvgEWMAUnseenError * float64(st.Samples)
		total += st.Samples
	}
	if want := weighted / float64(total); math.Abs(got-want) > 1e-9 {
		t.Errorf("per-series unseen error = %v, want %v", got, want)
	}

	// Unknown series.
	if v, ok := ps.WeightedAvgEWMAUnseenError(labels.FromStrings("__name__", "absent")); ok || v != 0 {
		t.Errorf("unknown series = (%v, %v), want (0, false)", v, ok)
	}
	if relative, ok := ps.WeightedAvgEWMARelativeUnseenError(lset); !ok || relative < 0 {
		t.Errorf("relative series error = (%v, %v), want (>=0, true)", relative, ok)
	}
}
