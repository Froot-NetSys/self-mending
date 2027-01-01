package metrics

import (
	"math"
	"reflect"
	"testing"

	"github.com/froot-netsys/self-mending/integration/eval/policy"
	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

func testTraceAndResult(t *testing.T) (*trace.Trace, policy.Result) {
	t.Helper()
	tr := trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "s1", NumValues: 8, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 1.5}}},
		},
		Duration: 5000,
		Seed:     1,
	})
	cfg := policy.FixedSizedConfig{WindowMS: 500, Row: 4, Col: 64, Retain: 12, HeavyHitters: 8}
	res, err := policy.RunFixedSized(tr, cfg)
	if err != nil {
		t.Fatalf("RunFixedSized: %v", err)
	}
	t.Cleanup(func() { res.Close() })
	return tr, res
}

func TestScoreTopKLeavesGenericFrequencyErrorUnsupported(t *testing.T) {
	tr, res := testTraceAndResult(t)
	row, ok := ScoreTopK(res, tr, "s1", 3, 0, 5000)
	if !ok {
		t.Fatal("ScoreTopK: want covered range")
	}
	if !math.IsNaN(row.FreqError) {
		t.Errorf("FreqError = %v, want NaN", row.FreqError)
	}
	if !math.IsNaN(row.FreqRelativeError) {
		t.Errorf("FreqRelativeError = %v, want NaN", row.FreqRelativeError)
	}
	if row.TopKError < 0 || row.TopKPrecision < 0 || row.TopKRecall < 0 {
		t.Errorf("invalid top-k metrics: %+v", row)
	}
}

func TestScoreBasic(t *testing.T) {
	tr, res := testTraceAndResult(t)
	row, ok := Score(res, tr, "s1", 3, 0, 5000)
	if !ok {
		t.Fatal("Score: want covered range")
	}
	if row.Series != "s1" || row.Mint != 0 || row.Maxt != 5000 {
		t.Errorf("Row identity fields = %+v", row)
	}
	if row.FreqError < 0 {
		t.Errorf("FreqError = %v, want >= 0", row.FreqError)
	}
	if row.TotalCount <= 0 || row.FreqRelativeError < 0 || row.TopKRelativeError < 0 {
		t.Errorf("invalid count/relative errors: %+v", row)
	}
	if row.TopKError < 0 {
		t.Errorf("TopKError = %v, want >= 0", row.TopKError)
	}
	if row.TopKPrecision < 0 || row.TopKPrecision > 1 {
		t.Errorf("TopKPrecision = %v, want in [0,1]", row.TopKPrecision)
	}
	if row.TopKRecall < 0 || row.TopKRecall > 1 {
		t.Errorf("TopKRecall = %v, want in [0,1]", row.TopKRecall)
	}
	// Width 64 over an 8-value domain: essentially collision-free, so the
	// policy should recover the true top-k exactly.
	if row.TopKPrecision != 1 || row.TopKRecall != 1 {
		t.Errorf("with a wide sketch over a tiny domain, want perfect precision/recall; got precision=%v recall=%v", row.TopKPrecision, row.TopKRecall)
	}
}

func TestScoreNoTrueTraffic(t *testing.T) {
	tr, res := testTraceAndResult(t)
	if _, ok := Score(res, tr, "s1", 3, 1_000_000, 1_000_100); ok {
		t.Error("Score on a range with no true traffic: want false")
	}
}

func TestScoreUncoveredRangeReturnsFalse(t *testing.T) {
	tr, res := testTraceAndResult(t)
	// s1 has true traffic at every 5ms tick, so [0,5000) has traffic, but
	// pretend a policy declines a range it doesn't cover by scoring an
	// unknown series against tr's real ground truth.
	if _, ok := Score(res, tr, "unknown", 3, 0, 5000); ok {
		t.Error("Score on unknown series: want false (no true traffic there either)")
	}
}

func TestPrecisionRecallExactMatch(t *testing.T) {
	// A synthetic stub Result whose TopK always matches ground truth
	// exactly should score precision=recall=1.
	tr := trace.Generate(trace.GenConfig{
		Series: []trace.SeriesSpec{
			{ID: "s1", NumValues: 4, IntervalMS: 5, Phases: []trace.SkewPhase{{Duration: 100000, Skew: 2}}},
		},
		Duration: 1000,
		Seed:     9,
	})
	truth := tr.TrueTopK("s1", 2, 0, 1000)
	stub := &stubResult{top: truth, estimates: map[float64]float64{}}
	// Populate estimates for EVERY true value in range, not just the top-k
	// ones -- Score's FreqError walks the full true histogram, and an
	// unanswered value would make it report the range as uncovered.
	for v, c := range tr.TrueCounts("s1", 0, 1000) {
		stub.estimates[v] = float64(c)
	}
	row, ok := Score(stub, tr, "s1", 2, 0, 1000)
	if !ok {
		t.Fatal("Score: want ok")
	}
	if row.TopKPrecision != 1 || row.TopKRecall != 1 {
		t.Errorf("precision=%v recall=%v, want both 1 for an exact-match stub", row.TopKPrecision, row.TopKRecall)
	}
}

// stubResult is a minimal policy.Result for isolating metrics.Score's own
// logic from any real policy's estimation behavior.
type stubResult struct {
	top       []trace.ValueCount
	estimates map[float64]float64
	queried   [][]float64
}

func (s *stubResult) Estimate(_ string, value float64, _, _ int64) (float64, bool) {
	v, ok := s.estimates[value]
	return v, ok
}
func (s *stubResult) EstimateMany(_ string, values []float64, _, _ int64) (map[float64]float64, bool) {
	s.queried = append(s.queried, append([]float64(nil), values...))
	out := make(map[float64]float64, len(values))
	for _, value := range values {
		v, ok := s.estimates[value]
		if !ok {
			return nil, false
		}
		out[value] = v
	}
	return out, true
}

func TestScoreSampledUsesRandomUniverseKeysAndActualHeavyKeys(t *testing.T) {
	tr := &trace.Trace{Series: map[string][]trace.Sample{
		"s": {{T: 0, Value: 1}, {T: 1, Value: 1}, {T: 2, Value: 7}},
	}, Duration: 3}
	random := SampleDomainKeys(10, 4, 11)
	estimates := make(map[float64]float64)
	for _, value := range random {
		estimates[value] = float64(tr.TrueCounts("s", 0, 3)[value])
	}
	estimates[1] = 2
	stub := &stubResult{top: []trace.ValueCount{{Value: 1, Count: 2}}, estimates: estimates}
	if _, ok := ScoreSampled(stub, tr, "s", 1, 10, 4, 11, 0, 3); !ok {
		t.Fatal("ScoreSampled: want covered")
	}
	if len(stub.queried) != 2 {
		t.Fatalf("EstimateMany calls = %d, want random-frequency plus top-k", len(stub.queried))
	}
	if !reflect.DeepEqual(stub.queried[0], random) {
		t.Errorf("frequency keys = %v, want %v", stub.queried[0], random)
	}
	if !reflect.DeepEqual(stub.queried[1], []float64{1}) {
		t.Errorf("top-k query keys = %v, want actual heavy key [1]", stub.queried[1])
	}
}
func (s *stubResult) TopK(_ string, k int, _, _ int64) ([]trace.ValueCount, bool) {
	if len(s.top) > k {
		return s.top[:k], true
	}
	return s.top, true
}
func (s *stubResult) HeavyHitters(string, float64, int64, int64) ([]trace.ValueCount, bool) {
	return s.top, true
}
func (s *stubResult) CandidateMemory() (float64, float64) { return 0, 0 }
func (s *stubResult) EstimatedHHPrecision(string, int64, int64) (float64, bool) {
	return 0, false
}
func (s *stubResult) EstimatedErrorBound(string, int64, int64) (float64, bool) {
	return 0, false
}

func TestScoreErrorBound(t *testing.T) {
	tr := &trace.Trace{Series: map[string][]trace.Sample{
		"s": {{T: 0, Value: 1}, {T: 1, Value: 2}, {T: 2, Value: 3}, {T: 3, Value: 4}},
	}, Duration: 4}
	res := &stubResult{estimates: map[float64]float64{1: 1, 2: 3, 3: 5, 4: 8}}
	actual, coverage, ok := ScoreErrorBound(res, tr, "s", 0.25, 2, 0, 4)
	if !ok {
		t.Fatal("ScoreErrorBound not covered")
	}
	// Errors are [0,2,4,7]; nearest-rank 75th percentile is 4.
	if actual != 4 {
		t.Errorf("actual = %v, want 4", actual)
	}
	if coverage != 0.5 {
		t.Errorf("coverage = %v, want .5", coverage)
	}
}
func (s *stubResult) Memory() (float64, float64)                 { return 0, 0 }
func (s *stubResult) MemoryInRange(string, int64, int64) float64 { return 0 }
func (s *stubResult) Close() error                               { return nil }
