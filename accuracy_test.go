package self_mending

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"testing"
)

// Error evaluation for SelfMendingCountMinSketch on a synthetic Zipf workload,
// modelled on ProjectASAP/sketch-bench's frequency accuracy comparator:
// build exact per-key counts, probe keys, and report L1 / L2 / mean and p99
// relative error. A heavy-hitter filter (min true count) is included because
// rare keys' relative error is dominated by collision noise -- the regime CMS
// is not designed for.
//
// On top of the generic accuracy metrics, this also validates the feature that
// makes the sketch "self-mending": its self-measured unseen error is compared
// against the actual mean over-count it makes on resident keys.
//
// Defaults follow the reference (Zipf exponent s=1.1, seed=42), scaled down for
// test runtime. Override via env vars to reproduce larger runs, e.g.:
//
//	ZIPF_N=10000000 ZIPF_SUPPORT=100000 go test -run Zipf -v

type zipfParams struct {
	n           int     // stream length (number of inserts)
	support     int     // distinct-key universe size (Zipf support)
	s           float64 // Zipf exponent / skew; must be > 1 for math/rand
	seed        int64
	subSketches int
}

func defaultZipfParams() zipfParams {
	return zipfParams{
		n:           envInt("ZIPF_N", 5_000_000),
		support:     envInt("ZIPF_SUPPORT", 5_000_000),
		s:           envFloat("ZIPF_S", 1.1),
		seed:        int64(envInt("ZIPF_SEED", 21)),
		subSketches: envInt("SELF_MENDING_SUB_SKETCHES", 4),
	}
}

func envInt(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envFloat(name string, def float64) float64 {
	if v := os.Getenv(name); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

// errorReport holds the accuracy metrics for one probe set.
type errorReport struct {
	probes  int
	l1      float64 // sum |est - truth|
	l2      float64 // sqrt(sum (est-truth)^2)
	meanRel float64 // mean of |est-truth| / truth
	p99Rel  float64
	maxRel  float64
	maxAbs  float64
}

// evalError probes every key whose true count is >= minCount and compares the
// sketch's estimate to the exact count.
func evalError(t *testing.T, estimate func(string) float64, keys []string, truth []uint64, minCount uint64) errorReport {
	t.Helper()
	var rep errorReport
	relErrs := make([]float64, 0, len(keys))
	for k := range keys {
		tc := truth[k]
		if tc == 0 || tc < minCount {
			continue
		}
		truthF := float64(tc)
		est := estimate(keys[k])
		if est < truthF {
			// Counts only ever increase, so a CMS must never underestimate.
			t.Errorf("underestimate for key %q: est=%.0f < truth=%.0f", keys[k], est, truthF)
		}
		diff := est - truthF
		rep.l1 += diff
		rep.l2 += diff * diff
		if diff > rep.maxAbs {
			rep.maxAbs = diff
		}
		rel := diff / truthF
		relErrs = append(relErrs, rel)
		if rel > rep.maxRel {
			rep.maxRel = rel
		}
		rep.probes++
	}
	rep.l2 = math.Sqrt(rep.l2)
	if len(relErrs) > 0 {
		sort.Float64s(relErrs)
		var sum float64
		for _, e := range relErrs {
			sum += e
		}
		rep.meanRel = sum / float64(len(relErrs))
		rep.p99Rel = percentile(relErrs, 0.99)
	}
	return rep
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Round(float64(len(sorted)-1) * q))
	return sorted[idx]
}

func TestSelfMendingZipfAccuracy(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping Zipf accuracy evaluation in -short mode")
	}

	p := defaultZipfParams()
	if p.s <= 1.0 {
		t.Fatalf("Zipf exponent s must be > 1 for math/rand (got %v)", p.s)
	}
	if p.support < 2 || p.n < 1 {
		t.Fatalf("need support >= 2 and n >= 1 (got support=%d n=%d)", p.support, p.n)
	}
	if p.subSketches < 2 {
		t.Fatalf("need at least 2 sub-sketches (got %d)", p.subSketches)
	}
	if CM_COL_NO%p.subSketches != 0 {
		t.Fatalf("CM_COL_NO=%d must be divisible by sub-sketches=%d", CM_COL_NO, p.subSketches)
	}

	seeds := testSeed
	sm, err := NewSelfMeasuringCountMinSketchWithSubSketches(
		CM_ROW_NO,
		CM_COL_NO,
		p.subSketches,
		seeds,
		benchSplit,
		CM_MIN_COL_NO*p.subSketches)
	if err != nil {
		t.Fatal(err)
	}
	defer sm.FreeCountSketch()
	plain, err := NewCountMinSketch(CM_ROW_NO, CM_COL_NO, seeds, CM_MIN_COL_NO)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.FreeCountSketch()

	randomProbe, err := NewRandomProbeSelfMendingCountMinSketch(
		CM_ROW_NO,
		CM_COL_NO,
		seeds,
		p.seed+1, // independent, reproducible probe RNG
		CM_MIN_COL_NO,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer randomProbe.FreeCountSketch()
	// Single pass: draw the Zipf stream, build exact ground truth, and feed the
	// same key sequence to both sketches. rand.Zipf yields k in [0, support-1]
	// with P(k) proportional to (1+k)^(-s), i.e. rank r=k+1 with P(r) ~ r^(-s),
	// matching the reference generator.
	rng := rand.New(rand.NewSource(p.seed))
	z := rand.NewZipf(rng, p.s, 1.0, uint64(p.support-1))
	keys := make([]string, p.support)
	for i := range keys {
		keys[i] = strconv.Itoa(i)
	}
	truth := make([]uint64, p.support)
	distinct := 0

	actualOverSum := make([]float64, p.subSketches)
	actualRelativeOverSum := make([]float64, p.subSketches)
	actualSamples := make([]float64, p.subSketches)

	var totalActualOverSum float64
	var totalActualRelativeOverSum float64
	var totalActualSamples float64
	var totalActualEWMA float64

	const actualEWMAlpha = 0.01 // must match the alpha used by the sketch's estimated EWMA
	actualEWMA := make([]float64, p.subSketches)
	for i := 0; i < p.n; i++ {
		k := z.Uint64()
		key := keys[k]

		if truth[k] == 0 {
			distinct++
		}

		idx := sm.splitIndex(key)

		truth[k]++

		// inserting into sketches
		plain.CMProcessing(key, 1)
		sm.SelfMendingCMProcessing(key, 1)
		randomProbe.SelfMendingCMProcessing(key, 1)

		// This is the actual error!
		actualOver := plain.EstimateString(key) - float64(truth[k])
		if actualOver < 0 {
			t.Errorf("underestimate during insertion for key %q: over=%.0f", key, actualOver)
		}

		totalActualSamples++

		actualRelativeOver := actualOver / float64(totalActualSamples)

		// collect the actual metrics but partition over the sub-sketches indices
		actualOverSum[idx] += actualOver
		actualRelativeOverSum[idx] += actualRelativeOver
		actualSamples[idx]++

		totalActualOverSum += actualOver
		totalActualRelativeOverSum += actualRelativeOver

		// Calculate actual EWMA, once partitioned, one total\global
		if actualSamples[idx] == 1 {
			actualEWMA[idx] = actualOver
		} else {
			actualEWMA[idx] = actualEWMAlpha*actualOver + (1-actualEWMAlpha)*actualEWMA[idx]
		}

		if totalActualSamples == 1 {
			totalActualEWMA = actualOver
		} else {
			totalActualEWMA =
				actualEWMAlpha*actualOver + (1-actualEWMAlpha)*totalActualEWMA
		}
	}

	t.Logf("Zipf workload: n=%d support=%d s=%.2f seed=%d -> %d distinct keys observed",
		p.n, p.support, p.s, p.seed, distinct)
	t.Logf("sketch: row=%d col=%d (self-mending = %d sub-sketches of %d cols); load = distinct/col = %.2f",
		CM_ROW_NO, CM_COL_NO, p.subSketches, CM_COL_NO/p.subSketches, float64(distinct)/float64(CM_COL_NO))

	// Accuracy over all observed keys, then over heavy hitters only.
	for _, minCount := range []uint64{0, 100} {
		smRep := evalError(t, sm.EstimateString, keys, truth, minCount)
		plRep := evalError(t, plain.EstimateString, keys, truth, minCount)
		rpRep := evalError(t, randomProbe.EstimateString, keys, truth, minCount)

		label := "all keys"
		if minCount > 0 {
			label = fmt.Sprintf("heavy hitters (truth >= %d)", minCount)
		}
		if smRep.probes == 0 {
			t.Logf("[%s] no probes matched the filter; skipping", label)
			continue
		}
		t.Logf("[%s] probes=%d", label, smRep.probes)
		t.Logf("  self-mending: L1=%.0f L2=%.1f mean_rel=%.4f p99_rel=%.4f max_rel=%.4f max_abs=%.0f",
			smRep.l1, smRep.l2, smRep.meanRel, smRep.p99Rel, smRep.maxRel, smRep.maxAbs)
		t.Logf("  plain CMS:    L1=%.0f L2=%.1f mean_rel=%.4f p99_rel=%.4f max_rel=%.4f max_abs=%.0f",
			plRep.l1, plRep.l2, plRep.meanRel, plRep.p99Rel, plRep.maxRel, plRep.maxAbs)
		t.Logf(
			"  random-probe: L1=%.0f L2=%.1f mean_rel=%.4f "+
				"p99_rel=%.4f max_rel=%.4f max_abs=%.0f",
			rpRep.l1, rpRep.l2, rpRep.meanRel, rpRep.p99Rel, rpRep.maxRel, rpRep.maxAbs)
	}

	// Self-measurement validation. AvgUnseenError(j) is the sketch's own
	// estimate of sub-sketch j's collision error, sampled per insertion using
	// keys that belong to the *other* sub-sketch. Compare it against the actual
	// errors average on the keys that actually reside in sub-sketch j

	t.Logf("self-measurement (unseen error vs actual per-insertion collision over-count):")

	totalSelfUnseenAvg := sm.WeightedAvgUnseenError()
	totalSelfRelative := sm.WeightedAvgRelativeUnseenError()
	selfWeightedEWMA := sm.WeightedAvgEWMAUnseenError()
	totalSelfEWMA := sm.TotalEWMAUnseenError()
	for j := 0; j < p.subSketches; j++ {
		var actualErrorAvg float64
		var actualRelativeAvg float64

		if actualSamples[j] > 0 {
			actualErrorAvg = actualOverSum[j] / actualSamples[j]
			actualRelativeAvg = actualRelativeOverSum[j] / actualSamples[j]
		}

		selfUnseenAvg := sm.AvgUnseenError(j)
		selfRelativeAvg := sm.AvgRelativeUnseenError(j)
		selfEWMA := sm.EWMAUnseenError(j)

		if selfUnseenAvg < 0 {
			t.Errorf("sub-sketch %d: self-measured unseen error %.3f < 0", j, selfUnseenAvg)
		}
		if actualErrorAvg < 0 {
			t.Errorf("sub-sketch %d: actual over-count %.3f < 0", j, actualErrorAvg)
		}
		if actualRelativeAvg < 0 {
			t.Errorf("sub-sketch %d: self-measured relative unseen error %.6f < 0", j, actualRelativeAvg)
		}
		if actualRelativeAvg < 0 {
			t.Errorf("sub-sketch %d: actual relative over-count %.6f < 0", j, actualRelativeAvg)
		}

		t.Logf(
			"  sub-sketch %d: self-measured-error-avg=%.3f  actual-error-avg=%.3f  "+
				"self-relative-avg=%.6f  actual-relative-avg=%.6f  "+
				"self-ewma=%.3f  actual-ewma=%.3f  "+
				"unseen-samples=%d actual-samples=%.0f",
			j, selfUnseenAvg, actualErrorAvg, selfRelativeAvg, actualRelativeAvg, selfEWMA, actualEWMA[j], unseenSamples(sm, j), actualSamples[j])
	}

	totalActualErrorAvg := totalActualOverSum / totalActualSamples
	totalActualRelativeAvg := totalActualRelativeOverSum / totalActualSamples
	t.Logf(
		"self-measurement total error-avg=%.3f  actual total error-avg=%.3f  "+
			"self-relative total=%.6f  actual-relative total=%.6f  "+
			"self-ewma total=%.3f weighted-self-ewma total=%.3f  actual-ewma total=%.3f",
		totalSelfUnseenAvg, totalActualErrorAvg, totalSelfRelative, totalActualRelativeAvg, totalSelfEWMA, selfWeightedEWMA, totalActualEWMA,
	)

	t.Logf(
		"random-probe self-measurement: "+
			"avg-unseen=%.3f  avg-relative=%.6f  "+
			"ewma-unseen=%.3f  unseen-samples=%d",
		randomProbe.AvgUnseenError(), randomProbe.AvgRelativeUnseenError(), randomProbe.EWMAUnseenError(), randomProbe.UnseenSamples(),
	)
}

// unseenSamples reports the per-sub-sketch unseen-error sample count.
func unseenSamples(sm SelfMendingCountMinSketch, j int) uint64 {
	return sm.UnseenSamples(j)
}
