// Package metrics scores a completed policy.Result against a trace's own
// ground truth, computing exactly the metrics the evaluation plan's Figure
// 1 (accuracy-memory tradeoff) wants: frequency-estimation error after
// merging the queried windows, the same restricted to the true top-k
// values, and top-k precision/recall.
package metrics

import (
	"math"
	"sort"

	"github.com/froot-netsys/self-mending/integration/eval/policy"
	"github.com/froot-netsys/self-mending/integration/eval/trace"
)

// ScoreErrorBound compares a posterior additive-error bound with the actual
// Count-Min overestimation errors of all observed keys in the query range.
// actual is the nearest-rank (1-delta) empirical quantile; coverage is the
// fraction of observed keys whose error is at most estimatedBound.
func ScoreErrorBound(res policy.Result, tr *trace.Trace, series string, delta, estimatedBound float64, mint, maxt int64) (actual, coverage float64, ok bool) {
	if delta <= 0 || delta >= 1 || math.IsNaN(delta) {
		return 0, 0, false
	}
	truth := tr.TrueCounts(series, mint, maxt)
	if len(truth) == 0 {
		return 0, 0, false
	}
	values := make([]float64, 0, len(truth))
	for value := range truth {
		values = append(values, value)
	}
	estimates, covered := res.EstimateMany(series, values, mint, maxt)
	if !covered {
		return 0, 0, false
	}
	errors := make([]float64, 0, len(values))
	inside := 0
	for value, trueCount := range truth {
		errorValue := estimates[value] - float64(trueCount)
		if errorValue < 0 {
			errorValue = 0
		}
		errors = append(errors, errorValue)
		if errorValue <= estimatedBound {
			inside++
		}
	}
	sort.Float64s(errors)
	rank := int(math.Ceil((1 - delta) * float64(len(errors))))
	if rank < 1 {
		rank = 1
	} else if rank > len(errors) {
		rank = len(errors)
	}
	return errors[rank-1], float64(inside) / float64(len(errors)), true
}

// Row is one policy's scored result for one series over one query range.
type Row struct {
	Series     string
	Mint, Maxt int64
	TotalCount float64

	// FreqError is the mean absolute error, over every value the series
	// truly took in [Mint, Maxt), between the policy's merged estimate and
	// the true count -- "frequency-estimation error after merging the
	// queried windows."
	FreqError         float64
	FreqRelativeError float64

	// TopKError is FreqError restricted to the true top-k values only --
	// "Top-k frequency-estimation error."
	TopKError         float64
	TopKRelativeError float64

	// TopKPrecision is the fraction of the policy's OWN detected top-k set
	// that is actually in the true top-k set (TP / detected size).
	TopKPrecision float64
	// TopKRecall is the fraction of the true top-k set the policy's own
	// detected set actually contains (TP / true size).
	TopKRecall  float64
	HHPrecision float64
	HHRecall    float64
}

// ScoreThresholdHH evaluates the fixed-theta heavy-hitter task independently
// of top-k. This is the only generic scoring path used for SCREAM.
func ScoreThresholdHH(res policy.Result, tr *trace.Trace, series string, theta float64, mint, maxt int64) (Row, bool) {
	truth := tr.TrueCounts(series, mint, maxt)
	if len(truth) == 0 {
		return Row{}, false
	}
	trueSet := make(map[float64]struct{})
	for v, n := range truth {
		if float64(n) > theta {
			trueSet[v] = struct{}{}
		}
	}
	items, ok := res.HeavyHitters(series, theta, mint, maxt)
	if !ok {
		return Row{}, false
	}
	detected := make(map[float64]struct{}, len(items))
	for _, item := range items {
		detected[item.Value] = struct{}{}
	}
	matched := 0
	for v := range detected {
		if _, ok := trueSet[v]; ok {
			matched++
		}
	}
	p, r := 0.0, 0.0
	if len(detected) > 0 {
		p = float64(matched) / float64(len(detected))
	}
	if len(trueSet) > 0 {
		r = float64(matched) / float64(len(trueSet))
	}
	return Row{Series: series, Mint: mint, Maxt: maxt, HHPrecision: p, HHRecall: r}, true
}

// Score computes Row for one series and query range [mint, maxt), or false
// if the range has no true traffic at all (nothing to score) or the
// policy's Result doesn't cover the range (a policy that declines to
// answer isn't the same as a policy that answers inaccurately, so this
// distinguishes them rather than silently scoring a zero).
func Score(res policy.Result, tr *trace.Trace, series string, k int, mint, maxt int64) (Row, bool) {
	truth := tr.TrueCounts(series, mint, maxt)
	if len(truth) == 0 {
		return Row{}, false
	}

	values := make([]float64, 0, len(truth))
	for value := range truth {
		values = append(values, value)
	}
	estimates, covered := res.EstimateMany(series, values, mint, maxt)
	if !covered {
		return Row{}, false
	}
	var sumErr, totalCount float64
	for v, trueCount := range truth {
		sumErr += absFloat(estimates[v] - float64(trueCount))
		totalCount += float64(trueCount)
	}
	freqErr := sumErr / float64(len(truth))

	row, ok := scoreTopK(res, tr, series, k, mint, maxt)
	if !ok {
		return Row{}, false
	}
	row.FreqError = freqErr
	row.TotalCount = totalCount
	row.FreqRelativeError = freqErr / totalCount
	return row, true
}

// ScoreSampled evaluates general point-query accuracy on a deterministic
// uniform sample from the declared value universe [0,domainSize). Top-k
// frequency accuracy remains a separate query of the oracle's actual heavy
// keys. Supplying the same seed gives every policy exactly the same queries.
func ScoreSampled(res policy.Result, tr *trace.Trace, series string, k, domainSize, queryKeys int, seed uint64, mint, maxt int64) (Row, bool) {
	truth := tr.TrueCounts(series, mint, maxt)
	if len(truth) == 0 || domainSize <= 0 || queryKeys <= 0 {
		return Row{}, false
	}
	values := SampleDomainKeys(domainSize, queryKeys, seed)
	estimates, covered := res.EstimateMany(series, values, mint, maxt)
	if !covered {
		return Row{}, false
	}
	var sumErr, totalCount float64
	for _, count := range truth {
		totalCount += float64(count)
	}
	for _, value := range values {
		sumErr += absFloat(estimates[value] - float64(truth[value]))
	}
	freqErr := sumErr / float64(len(values))
	row, ok := scoreTopK(res, tr, series, k, mint, maxt)
	if !ok {
		return Row{}, false
	}
	row.FreqError = freqErr
	row.TotalCount = totalCount
	row.FreqRelativeError = freqErr / totalCount
	return row, true
}

// SampleDomainKeys returns unique deterministic random integer-valued keys.
func SampleDomainKeys(domainSize, n int, seed uint64) []float64 {
	if domainSize <= 0 || n <= 0 {
		return nil
	}
	if n > domainSize {
		n = domainSize
	}
	seen := make(map[int]struct{}, n)
	out := make([]float64, 0, n)
	state := seed
	for len(out) < n {
		state += 0x9e3779b97f4a7c15
		z := state
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		z ^= z >> 31
		value := int(z % uint64(domainSize))
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, float64(value))
	}
	return out
}

// ScoreTopK evaluates only heavy-hitter/top-k estimation. In particular, it
// queries estimates for the exact top-k keys rather than enumerating every
// distinct key in the range. SCREAM uses this path because its paper supplies
// a heavy-hitter accuracy estimator, not a generic point-query-error one.
// FreqError is NaN to make that intentionally unsupported metric explicit in
// the flat CSV rather than accidentally presenting zero as a measurement.
func ScoreTopK(res policy.Result, tr *trace.Trace, series string, k int, mint, maxt int64) (Row, bool) {
	row, ok := scoreTopK(res, tr, series, k, mint, maxt)
	if ok {
		row.FreqError = math.NaN()
		row.FreqRelativeError = math.NaN()
	}
	return row, ok
}

func scoreTopK(res policy.Result, tr *trace.Trace, series string, k int, mint, maxt int64) (Row, bool) {
	truth := tr.TrueCounts(series, mint, maxt)
	var totalCount float64
	for _, count := range truth {
		totalCount += float64(count)
	}
	if totalCount == 0 {
		return Row{}, false
	}
	trueTop := tr.TrueTopK(series, k, mint, maxt)
	if len(trueTop) == 0 {
		return Row{}, false
	}
	values := make([]float64, 0, len(trueTop))
	for _, tv := range trueTop {
		values = append(values, tv.Value)
	}
	estimates, covered := res.EstimateMany(series, values, mint, maxt)
	if !covered {
		return Row{}, false
	}
	var topErrSum float64
	var topErrN int
	for _, tv := range trueTop {
		topErrSum += absFloat(estimates[tv.Value] - float64(tv.Count))
		topErrN++
	}
	var topErr float64
	if topErrN > 0 {
		topErr = topErrSum / float64(topErrN)
	}

	precision, recall := precisionRecall(res, series, k, mint, maxt, trueTop)

	return Row{
		Series: series, Mint: mint, Maxt: maxt,
		TotalCount: totalCount, TopKError: topErr, TopKRelativeError: topErr / totalCount,
		TopKPrecision: precision, TopKRecall: recall,
	}, true
}

func precisionRecall(res policy.Result, series string, k int, mint, maxt int64, trueTop []trace.ValueCount) (precision, recall float64) {
	detected, ok := res.TopK(series, k, mint, maxt)
	if !ok || len(trueTop) == 0 {
		return 0, 0
	}
	trueSet := make(map[float64]bool, len(trueTop))
	for _, tv := range trueTop {
		trueSet[tv.Value] = true
	}
	var truePositive int
	for _, d := range detected {
		if trueSet[d.Value] {
			truePositive++
		}
	}
	if len(detected) > 0 {
		precision = float64(truePositive) / float64(len(detected))
	}
	recall = float64(truePositive) / float64(len(trueTop))
	return precision, recall
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
