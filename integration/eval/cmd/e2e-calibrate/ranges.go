package main

import (
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/froot-netsys/self-mending/integration/eval/e2e"
)

// writeRanges writes the ranges CSV (one row per arm, window end and query
// range) and prints a per-arm, per-range summary. It does nothing when no
// range was evaluated.
func writeRanges(path string, cal e2e.Calibration, k int) {
	if path == "" || len(cal.Ranges) == 0 {
		return
	}
	rows := append([]e2e.RangeRow(nil), cal.Ranges...)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if an, bn := rangeArm(a), rangeArm(b); an != bn {
			return an < bn
		}
		if !a.End.Equal(b.End) {
			return a.End.Before(b.End)
		}
		return a.Range < b.Range
	})
	if err := writeRangesCSV(path, rows, k); err != nil {
		log.Fatal(err)
	}
	type key struct {
		arm string
		w   time.Duration
	}
	type agg struct {
		n, declined, splice   int
		signed, prec, unseen  float64
		maxSigned, queryTotal float64
	}
	sums := map[key]*agg{}
	var keys []key
	for _, r := range rows {
		kk := key{rangeArm(r), r.Range}
		a := sums[kk]
		if a == nil {
			a = &agg{}
			sums[kk] = a
			keys = append(keys, kk)
		}
		a.n++
		a.queryTotal += float64(r.QueryTime) / float64(time.Millisecond)
		if r.SpansSplice {
			a.splice++
		}
		if r.Declined {
			a.declined++
			continue
		}
		a.signed += r.Score.MeanSignedError
		a.maxSigned = max(a.maxSigned, r.Score.MeanSignedError)
		a.prec += r.Score.Precision
		a.unseen += r.Unseen
	}
	fmt.Printf("\nquery ranges (%s): per arm and range, over window ends with full coverage\n", path)
	fmt.Printf("%-34s %6s %5s %8s %8s %16s %16s %10s %16s %10s\n", "arm", "range", "ends", "declined", "splice", "mean_overest_B", "max_overest_B", "precision", "mean_unseen_B", "query_ms")
	for _, kk := range keys {
		a := sums[kk]
		ans := float64(a.n - a.declined)
		fmt.Printf("%-34s %6s %5d %8d %8d %16.0f %16.0f %10.3f %16.0f %10.1f\n", kk.arm, kk.w, a.n, a.declined, a.splice,
			div(a.signed, ans), a.maxSigned, div(a.prec, ans), div(a.unseen, ans), a.queryTotal/float64(a.n))
	}
}

func div(a, n float64) float64 {
	if n == 0 {
		return 0
	}
	return a / n
}

func rangeArm(r e2e.RangeRow) string {
	if r.Sketch == "cms" {
		return "cms_" + strconv.Itoa(r.Col)
	}
	return "self_mending_" + r.Spec.String()
}

func writeRangesCSV(path string, rows []e2e.RangeRow, k int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	head := []string{"arm", "sketch", "col", "controller", "target_error", "window_end", "range", "windows", "spans_splice", "declined", "true_heavy_hitters",
		"returned_keys", "precision", "recall", "mean_overestimate_bytes", "mean_abs_error_bytes", "max_abs_error_bytes", "mean_rel_error",
		"true_key_mean_rel_error", "false_positives", "reported_unseen_error", "epsilon", "error_envelope",
		"sub_col", "mean_total_cols", "window_sketch_bytes", "cache_query_ns"}
	for _, rank := range e2e.ReportRanks(k) {
		if len(rows) > 0 && len(rows[0].Ranks) == 0 {
			break // the threshold query has no ranks
		}
		r := strconv.Itoa(rank)
		head = append(head, "est_rank"+r, "est_rank"+r+"_true", "exact_rank"+r)
	}
	_ = w.Write(head)
	for _, r := range rows {
		s := r.Score
		ctl, te := "", ""
		if r.Sketch != "cms" {
			ctl, te = r.Spec.Controller, g(r.Spec.TargetError)
		}
		col := ""
		if r.Col > 0 {
			col = strconv.Itoa(r.Col)
		}
		row := []string{rangeArm(r), r.Sketch, col, ctl, te, r.End.UTC().Format(time.RFC3339), r.Range.String(), strconv.Itoa(r.Windows),
			strconv.FormatBool(r.SpansSplice), strconv.FormatBool(r.Declined), strconv.Itoa(r.TrueHH),
			strconv.Itoa(s.ScoredKeys), g(s.Precision), g(s.Recall), g(s.MeanSignedError), g(s.MeanAbsError), g(s.MaxAbsError), g(s.MeanRelativeError),
			g(r.TrueRelMean), strconv.Itoa(r.FP), g(r.Unseen), g(r.Epsilon), g(r.Envelope),
			strconv.Itoa(r.SubCol), strconv.Itoa(r.Cols), strconv.FormatInt(r.WindowSketchBytes, 10), strconv.FormatInt(int64(r.QueryTime), 10)}
		for _, v := range r.Ranks {
			row = append(row, gNaN(v.Est), gNaN(v.EstTrue), gNaN(v.Exact))
		}
		_ = w.Write(row)
	}
	w.Flush()
	return w.Error()
}

// gNaN formats v, or "" for NaN (a rank the answer does not reach).
func gNaN(v float64) string {
	if v != v {
		return ""
	}
	return g(v)
}

// runReplay replays the trace once into the given fixed widths and
// self-mending runs (no search) and writes
// calibration.csv and the ranges CSV: the cheap way to get the multi-range
// results of a few chosen arms after a -metric targets sweep.
func runReplay(c e2e.CalibrationConfig, cols []int, sms []e2e.SMSpec, outDir, rangesOut string) {
	cal, err := e2e.ReplayOnce(c, cols, sms)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Fatal(err)
	}
	if err := writeCSV(filepath.Join(outDir, "calibration.csv"), cal); err != nil {
		log.Fatal(err)
	}
	writeRanges(rangesOut, cal, c.K)
}
