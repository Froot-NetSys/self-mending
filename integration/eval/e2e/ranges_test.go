package e2e

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

func TestParseRanges(t *testing.T) {
	got, err := ParseRanges("30m, 1m,5m,10m", time.Minute)
	if err != nil || !reflect.DeepEqual(got, []time.Duration{time.Minute, 5 * time.Minute, 10 * time.Minute, 30 * time.Minute}) {
		t.Fatalf("ParseRanges = %v, %v", got, err)
	}
	if got, err := ParseRanges("", time.Minute); err != nil || got != nil {
		t.Fatalf("empty list = %v, %v", got, err)
	}
	for _, bad := range []string{"90s", "0m", "1m,1m", "x"} {
		if _, err := ParseRanges(bad, time.Minute); err == nil {
			t.Errorf("ParseRanges(%q) accepted", bad)
		}
	}
	if MaxRange(got) != 30*time.Minute {
		t.Fatalf("MaxRange = %s", MaxRange(got))
	}
}

func TestRangeCoveredSkipsPartialStarts(t *testing.T) {
	first := t0 // start of the trace's first whole window
	if !RangeCovered(t0.Add(time.Minute), time.Minute, first) {
		t.Error("the first window end must be covered for W = 1m")
	}
	if RangeCovered(t0.Add(4*time.Minute), 5*time.Minute, first) {
		t.Error("only 4 whole windows before t0+4m: W = 5m is not covered")
	}
	if !RangeCovered(t0.Add(5*time.Minute), 5*time.Minute, first) {
		t.Error("W = 5m is covered from the fifth window end on")
	}
}

func TestReportRanks(t *testing.T) {
	for k, want := range map[int][]int{100: {1, 50, 100}, 10: {1, 5, 10}, 3: {1, 3}, 1: {1}} {
		if got := ReportRanks(k); !reflect.DeepEqual(got, want) {
			t.Errorf("ReportRanks(%d) = %v, want %v", k, got, want)
		}
	}
}

func TestTopKOfMatchesTheOracleOrder(t *testing.T) {
	sums := map[string]uint64{"a": 5, "b": 9, "c": 5, "d": 1, "e": 7}
	got := TopKOf(sums, 3)
	want := []pcapanomaly.PrometheusTopK{{SourceIP: "b", Bytes: 9}, {SourceIP: "e", Bytes: 7}, {SourceIP: "a", Bytes: 5}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("topKOf = %v, want %v (ties to the smaller key)", got, want)
	}
	if got := TopKOf(sums, 10); len(got) != 5 || got[4].SourceIP != "d" {
		t.Fatalf("k above the key count: %v", got)
	}
}

// TestReplayRangesMergeWindows: two 5-minute captures with one source each.
// Every W = 3m answer merges 3 windows and returns the exact range sums;
// the first two window ends are skipped (fewer than 3 whole windows); and
// adding ranges leaves the per-window outputs, sketch bytes included,
// unchanged.
func TestReplayRangesMergeWindows(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.pcap"), filepath.Join(dir, "b.pcap")
	var ts []time.Time
	for i := 0; i < 600; i++ {
		ts = append(ts, t0.Add(time.Duration(i)*500*time.Millisecond))
	}
	writePcap(t, a, 1, ts...)
	writePcap(t, b, 2, ts...)
	c := CalibrationConfig{Paths: []string{a, b}, Flush: 100 * time.Millisecond, Window: time.Minute, K: 3, MinCol: 64, MaxCol: 256, InitCol: 256, Dir: dir}
	sms := []SMSpec{{TargetError: 1000}}
	plain, err := ReplayOnce(c, []int{256}, sms)
	if err != nil {
		t.Fatal(err)
	}
	c.Ranges = []time.Duration{time.Minute, 3 * time.Minute}
	cal, err := ReplayOnce(c, []int{256}, sms)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plain.CMS, cal.CMS) || !reflect.DeepEqual(plain.SelfMending, cal.SelfMending) {
		t.Fatal("ranges changed the per-window outputs")
	}
	n := len(cal.ExactTopK)
	if n != 9 {
		t.Fatalf("%d windows, want 9", n)
	}
	count := map[string]map[time.Duration]int{}
	splices := 0
	for _, r := range cal.Ranges {
		if count[r.Sketch] == nil {
			count[r.Sketch] = map[time.Duration]int{}
		}
		count[r.Sketch][r.Range]++
		if r.Declined {
			t.Fatalf("%s declined %s ending %s", r.Sketch, r.Range, r.End)
		}
		if want := int(r.Range / time.Minute); r.Windows != want {
			t.Fatalf("%s over %s merged %d windows, want %d", r.Sketch, r.Range, r.Windows, want)
		}
		if r.Score.MeanSignedError != 0 || r.Score.Precision != 1 || r.Score.Recall != 1 {
			t.Fatalf("%s over %s ending %s: score %+v, want exact", r.Sketch, r.Range, r.End, r.Score)
		}
		if len(r.Ranks) != 2 || r.Ranks[0].Est != r.Ranks[0].Exact || r.Ranks[0].Est != r.Ranks[0].EstTrue || !math.IsNaN(r.Ranks[1].Est) {
			t.Fatalf("ranks %+v", r.Ranks)
		}
		if r.Range == 3*time.Minute && r.SpansSplice {
			splices++
		}
		// One packet of 60 bytes every 500 ms: 7200 bytes per source-minute.
		if r.Range == 3*time.Minute && !r.SpansSplice && r.Ranks[0].Exact != 3*7200 {
			t.Fatalf("W = 3m top value %g, want %d", r.Ranks[0].Exact, 3*7200)
		}
	}
	for _, sk := range []string{"cms", "self_mending"} {
		if count[sk][time.Minute] != n || count[sk][3*time.Minute] != n-2 {
			t.Fatalf("%s rows %v, want %d for 1m and %d for 3m", sk, count[sk], n, n-2)
		}
	}
	if splices != 2*3 { // three 3m ranges per arm hold the second capture's start
		t.Fatalf("%d splice-spanning 3m rows, want 6", splices)
	}
}

// TestReplayHeapAnswers: with HeavyHitters the calibration caches answer
// from the windows' heaps, per window and over merged ranges, and give the
// same answers as the registry when every key fits in a heap.
func TestReplayHeapAnswers(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.pcap"), filepath.Join(dir, "b.pcap")
	var ts []time.Time
	for i := 0; i < 600; i++ {
		ts = append(ts, t0.Add(time.Duration(i)*500*time.Millisecond))
	}
	writePcap(t, a, 1, ts...)
	writePcap(t, b, 2, ts...)
	c := CalibrationConfig{Paths: []string{a, b}, Flush: 100 * time.Millisecond, Window: time.Minute, K: 3, MinCol: 64, MaxCol: 256, InitCol: 256, Dir: dir,
		Ranges: []time.Duration{time.Minute, 3 * time.Minute}}
	sms := []SMSpec{{Controller: "aligned_ewma", TargetError: 1000}}
	reg, err := ReplayOnce(c, []int{256}, sms)
	if err != nil {
		t.Fatal(err)
	}
	c.HeavyHitters = 30
	heap, err := ReplayOnce(c, []int{256}, sms)
	if err != nil {
		t.Fatal(err)
	}
	if len(heap.Ranges) != len(reg.Ranges) || len(heap.Ranges) == 0 {
		t.Fatalf("%d heap range rows, %d registry rows", len(heap.Ranges), len(reg.Ranges))
	}
	for i, r := range heap.Ranges {
		if r.Declined || r.Ranks[0].Est != reg.Ranges[i].Ranks[0].Est || r.Score != reg.Ranges[i].Score {
			t.Fatalf("heap row %d %+v differs from the registry's %+v", i, r.RangeResult, reg.Ranges[i].RangeResult)
		}
	}
	for _, w := range heap.CMS[256] {
		if w.Declined || w.WindowSketchBytes != 8*5*256 {
			t.Fatalf("heap window %+v", w)
		}
	}
}

// TestReplayThresholdQuery: with Theta the calibration scores the
// threshold query: one source of 7200 bytes per minute against theta 5000
// is the one heavy hitter of every window and every range (theta x N), it
// is returned with recall 1, and the ranges have no ranks.
func TestReplayThresholdQuery(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.pcap")
	var ts []time.Time
	for i := 0; i < 600; i++ {
		ts = append(ts, t0.Add(time.Duration(i)*500*time.Millisecond))
	}
	writePcap(t, a, 1, ts...)
	c := CalibrationConfig{Paths: []string{a}, Flush: 100 * time.Millisecond, Window: time.Minute, MinCol: 64, MaxCol: 256, InitCol: 256, Dir: dir,
		Ranges: []time.Duration{time.Minute, 3 * time.Minute}, Theta: 5000, SubSketches: 4}
	cal, err := ReplayOnce(c, []int{256}, []SMSpec{{Controller: "aligned_ewma", TargetError: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	for _, ws := range [][]WindowError{cal.CMS[256], cal.SelfMending[SMSpec{Controller: "aligned_ewma", TargetError: 1000}]} {
		for _, w := range ws {
			if w.Declined || w.TrueHH != 1 || len(w.Answer) != 1 || w.Score.Recall != 1 || w.Score.Precision != 1 {
				t.Fatalf("window %+v", w)
			}
		}
	}
	for _, r := range cal.Ranges {
		if r.Declined || r.TrueHH != 1 || r.Score.Recall != 1 || len(r.Ranks) != 0 {
			t.Fatalf("range row %+v", r.RangeResult)
		}
	}
}

// TestReplayKeyedByCacheKey: a cache request trace (.csv) with -labels
// cache-key keys the oracle, the cache and the query by the cache key: key
// "a" (100 + 20 bytes per request, 2 requests a second) is the one key
// above theta 5000 per minute; key "b" (1 request a minute) is not.
// StartSpan 2m marks the first two windows as the start period.
func TestReplayKeyedByCacheKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trace.csv")
	var b strings.Builder
	start := t0.Unix()
	for s := int64(0); s < 300; s++ {
		fmt.Fprintf(&b, "%d,a,20,100,1,get,0\n%d,a,20,100,2,get,0\n", start+s, start+s)
		if s%60 == 0 {
			fmt.Fprintf(&b, "%d,b,10,50,3,set,3600\n", start+s)
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	c := CalibrationConfig{Paths: []string{path}, Flush: 100 * time.Millisecond, Window: time.Minute, MinCol: 64, MaxCol: 256, InitCol: 256, Dir: dir,
		Ranges: []time.Duration{2 * time.Minute}, Theta: 5000, SubSketches: 4, Key: pcapanomaly.LabelsCacheKey, StartSpan: 2 * time.Minute}
	cal, err := ReplayOnce(c, []int{256}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cal.CMS[256]) == 0 {
		t.Fatal("no windows")
	}
	for i, w := range cal.CMS[256] {
		if w.Start != (i < 2) {
			t.Fatalf("window %d: start %v", i, w.Start)
		}
		if w.Declined || len(w.Answer) != 1 || w.Answer[0].Key != "a" || w.Score.Recall != 1 || w.Answer[0].True != 120*120 {
			t.Fatalf("window %+v", w)
		}
	}
	for _, r := range cal.Ranges {
		if r.Declined || r.TrueHH != 1 || r.Score.Recall != 1 {
			t.Fatalf("range %+v", r.RangeResult)
		}
	}
}

// TestReplayWideSketchesShareTheCap: fixed CMS widths above the old
// 4096-column cap replay, and SMMaxCol caps self-mending at the same total
// width: a tiny target makes the controller grow every window, and no
// window exceeds the cap.
func TestReplayWideSketchesShareTheCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trace.csv")
	var b strings.Builder
	start := t0.Unix()
	for s := int64(0); s < 600; s++ {
		for k := 0; k < 50; k++ {
			fmt.Fprintf(&b, "%d,k%d-%d,10,%d,1,get,0\n", start+s, k, s%7, 100+k)
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	const capCols = 16384
	spec := SMSpec{Controller: "aligned_ewma", TargetError: 1e-9}
	c := CalibrationConfig{Paths: []string{path}, Flush: 100 * time.Millisecond, Window: time.Minute, MinCol: 64, MaxCol: capCols, InitCol: 1024, Dir: dir,
		Theta: 5000, SubSketches: 4, Key: pcapanomaly.LabelsCacheKey, SMMaxCol: capCols, DropAnswers: true}
	cal, err := ReplayOnce(c, []int{capCols}, []SMSpec{spec})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range cal.CMS[capCols] {
		if w.Declined || w.Cols != capCols || w.Answer != nil {
			t.Fatalf("cms window %+v", w)
		}
	}
	widest := 0
	for _, w := range cal.SelfMending[spec] {
		if w.Cols > capCols {
			t.Fatalf("self-mending window of %d columns above the cap %d", w.Cols, capCols)
		}
		widest = max(widest, w.Cols)
	}
	if widest <= 4096 {
		t.Fatalf("self-mending never grew past 4096 columns (widest %d)", widest)
	}
}
