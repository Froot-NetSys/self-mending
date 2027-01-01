package sketchcache

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	sm "github.com/froot-netsys/self-mending"

	"github.com/prometheus/prometheus/model/labels"
)

// TestFixedCMSTopKAnswers: a cms shared layer answers the same topk query as
// the self-mending one, exactly on data that fits, with no unseen error.
func TestFixedCMSTopKAnswers(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, TopKSketch: SketchCMS, TopKInitCol: 256})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ingest := func(path, inst string, vals ...float64) {
		lset := labels.FromStrings("__name__", "http_requests_total", "path", path, "instance", inst)
		for i, v := range vals {
			if err := c.InsertOrCreate(lset, int64(i*10)+1, v); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}
	ingest("/api", "a", 100, 100)
	ingest("/api", "b", 100, 100)
	ingest("/health", "a", 1, 1)
	ingest("/login", "a", 50, 50)

	q := TopKQuery{Metric: "http_requests_total", Func: "sum_over_time", RangeMS: 1000, K: 2, Agg: true, Grouping: []string{"path"}}
	groups, stats, ok, err := c.TopK(q, 1000)
	if err != nil || !ok {
		t.Fatalf("TopK ok=%v err=%v", ok, err)
	}
	if len(groups) != 2 || groups[0].Labels.Get("path") != "/api" || groups[0].Value != 400 ||
		groups[1].Labels.Get("path") != "/login" || groups[1].Value != 100 {
		t.Fatalf("groups = %+v, want /api=400, /login=100", groups)
	}
	if stats.Sketch != SketchCMS || stats.Unseen != 0 {
		t.Errorf("stats sketch=%q unseen=%v, want cms with no unseen error", stats.Sketch, stats.Unseen)
	}
	if stats.SubCol != 256 || stats.Epsilon != math.E/256 {
		t.Errorf("stats subCol=%d epsilon=%v, want the whole width 256 and e/256", stats.SubCol, stats.Epsilon)
	}
}

// TestFixedCMSTopKOverTimeAnswers: a cms per-series layer returns the exact
// top values on data that fits, with no unseen error.
func TestFixedCMSTopKOverTimeAnswers(t *testing.T) {
	c, err := New(Config{WindowMS: 1000, Retain: 8, InitCol: 128, TopKOverTimeHeavyHitters: 4, TopKOverTimeSketch: SketchCMS})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	lset := labels.FromStrings("__name__", "reqs")
	ts := int64(1)
	for v, n := range map[float64]int{7: 5, 3: 3, 9: 1} {
		for i := 0; i < n; i++ {
			if err := c.InsertOrCreate(lset, ts, v); err != nil {
				t.Fatalf("insert: %v", err)
			}
			ts++
		}
	}
	got, stats, ok := c.TopKOverTime(lset, 2, 0, 999)
	if !ok {
		t.Fatalf("TopKOverTime declined")
	}
	if want := []ValueCount{{7, 5}, {3, 3}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if stats.Sketch != SketchCMS || stats.Unseen != 0 || stats.Samples != 9 {
		t.Errorf("stats = %+v, want cms, no unseen error, 9 samples", stats)
	}
	if stats.Epsilon != math.E/128 || stats.Envelope != 9*math.E/128 {
		t.Errorf("stats epsilon=%v envelope=%v, want e/128 and 9e/128", stats.Epsilon, stats.Envelope)
	}
}

// overloadWindows feeds windows 0..n-1 with distinct keys far beyond a
// 128-wide sketch, so a self-mending layer measures unseen error and grows.
// Each key is a distinct `src` (shared layer) and a distinct value (per-series layer).
func overloadWindows(t *testing.T, c *Cache, n int) {
	t.Helper()
	series := labels.FromStrings("__name__", "pkts", "host", "h")
	for w := 0; w < n; w++ {
		for i := 0; i < 2000; i++ {
			ts := int64(w*1000 + i%1000)
			src := labels.FromStrings("__name__", "flows", "src", strconv.Itoa(w*10000+i))
			if err := c.InsertOrCreate(src, ts, 1); err != nil {
				t.Fatalf("insert: %v", err)
			}
			if err := c.InsertOrCreate(series, ts, float64(w*10000+i)); err != nil {
				t.Fatalf("insert: %v", err)
			}
		}
	}
}

// layerWidths queries every window of both layers on its own and returns the
// sketch width each window was built at, plus the largest unseen error seen.
func layerWidths(t *testing.T, c *Cache, n int) (topk, overTime []int, unseen float64) {
	t.Helper()
	series := labels.FromStrings("__name__", "pkts", "host", "h")
	q := TopKQuery{Metric: "flows", Func: "sum_over_time", RangeMS: 1000, K: 1, Agg: true, Grouping: []string{"src"}}
	for w := 0; w < n; w++ {
		_, st, ok, err := c.TopK(q, int64(w+1)*1000)
		if err != nil || !ok {
			t.Fatalf("window %d: TopK ok=%v err=%v", w, ok, err)
		}
		_, ot, ok := c.TopKOverTime(series, 1, int64(w)*1000, int64(w)*1000+999)
		if !ok {
			t.Fatalf("window %d: TopKOverTime declined", w)
		}
		topk = append(topk, st.SubCol)
		overTime = append(overTime, int(math.Round(math.E/ot.Epsilon)))
		unseen = math.Max(unseen, math.Max(st.Unseen, ot.Unseen))
	}
	return topk, overTime, unseen
}

// TestFixedCMSWidthNeverChanges: under a load that makes both self-mending
// layers resize, a cms layer keeps its configured width in every window.
func TestFixedCMSWidthNeverChanges(t *testing.T) {
	const windows = 5
	build := func(sketch string) *Cache {
		c, err := New(Config{
			WindowMS: 1000, Retain: 8, InitCol: 128, TargetError: 0.01,
			TopKInitCol: 128, TopKGroupBy: map[string][]string{"flows": {"src"}},
			TopKSketch: sketch, TopKOverTimeSketch: sketch, TopKOverTimeHeavyHitters: 4,
		})
		if err != nil {
			t.Fatalf("New(%s): %v", sketch, err)
		}
		overloadWindows(t, c, windows)
		return c
	}

	smTopK, smOverTime, smUnseen := layerWidths(t, build(SketchSelfMending), windows)
	if smTopK[windows-1] <= smTopK[0] || smOverTime[windows-1] <= smOverTime[0] {
		t.Fatalf("self_mending did not grow: topk %v, topk_over_time %v", smTopK, smOverTime)
	}
	if smUnseen <= 0 {
		t.Errorf("self_mending reported no unseen error under overload")
	}

	cmsTopK, cmsOverTime, cmsUnseen := layerWidths(t, build(SketchCMS), windows)
	for w := 0; w < windows; w++ {
		if cmsTopK[w] != 128 || cmsOverTime[w] != 128 {
			t.Errorf("window %d: cms widths topk=%d topk_over_time=%d, want 128", w, cmsTopK[w], cmsOverTime[w])
		}
	}
	if cmsUnseen != 0 {
		t.Errorf("cms reported unseen error %v", cmsUnseen)
	}
	t.Logf("per-sub-sketch widths: self_mending topk %v topk_over_time %v; cms topk %v topk_over_time %v",
		smTopK, smOverTime, cmsTopK, cmsOverTime)
}

func TestSketchNameValidation(t *testing.T) {
	for _, cfg := range []Config{
		{WindowMS: 1000, TopKSketch: "fixed"},
		{WindowMS: 1000, TopKOverTimeSketch: "CMS", TopKOverTimeHeavyHitters: 4},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v): expected an error for an unknown sketch", cfg)
		}
	}
	for _, name := range []string{"", SketchSelfMending, SketchCMS} {
		if _, err := New(Config{WindowMS: 1000, TopKSketch: name, TopKOverTimeSketch: name, TopKOverTimeHeavyHitters: 4}); err != nil {
			t.Errorf("New(sketch=%q): %v", name, err)
		}
	}
}

func TestLoadYAMLSketchKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "window: 1s\ninit_col: 256\ntopk:\n  init_col: 1024\n  sketch: cms\ntopk_over_time:\n  heavy_hitters: 4\n  sketch: cms\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := LoadYAML(path)
	if err != nil {
		t.Fatalf("LoadYAML: %v", err)
	}
	want := Config{
		WindowMS: 1000, InitCol: 256, TopKInitCol: 1024, TopKSketch: SketchCMS,
		TopKOverTimeHeavyHitters: 4, TopKOverTimeSketch: SketchCMS,
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("cfg = %+v, want %+v", cfg, want)
	}
	if _, err := New(cfg); err != nil {
		t.Errorf("New(cfg): %v", err)
	}
}

// TestFixedCMSWidthAboveMaxRejected: both layers reject a cms width above
// the library's row cap (sm.CM_COL_NO) with an error naming init_col,
// instead of silently clamping it.
func TestFixedCMSWidthAboveMaxRejected(t *testing.T) {
	over := sm.CM_COL_NO + 904
	for name, cfg := range map[string]Config{
		"topk":           {WindowMS: 1000, TopKInitCol: over, TopKSketch: SketchCMS},
		"topk_over_time": {WindowMS: 1000, InitCol: over, TopKOverTimeHeavyHitters: 4, TopKOverTimeSketch: SketchCMS},
	} {
		_, err := New(cfg)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("cms init_col (%d) exceeds %d", over, sm.CM_COL_NO)) {
			t.Errorf("%s: New err = %v, want a cms init_col error", name, err)
		}
	}
}
