package e2e

import (
	"math"
	"strings"
	"testing"
	"time"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

func TestSketchCacheYAMLEnablesOnlyTheSharedLayer(t *testing.T) {
	c := SketchCacheConfig{Metric: "network_flow_bytes_observed", GroupBy: []string{"src_ip"}, Window: 10 * time.Minute, Retain: 5, InitCol: 512, TargetError: 0.05}
	cms, err := SketchCacheYAML(ArmCMS, c)
	if err != nil {
		t.Fatal(err)
	}
	want := `window: 10m0s
retain: 5
target_error: 0.05
topk:
  rollup: sum_over_time
  init_col: 512
  sketch: cms
  group_by:
    network_flow_bytes_observed: [src_ip]
`
	if cms != want {
		t.Fatalf("cms YAML:\n%s\nwant:\n%s", cms, want)
	}
	sm, err := SketchCacheYAML(ArmSelfMending, c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sm, "sketch:") || strings.Contains(sm, "topk_over_time") || !strings.Contains(sm, "init_col: 512") {
		t.Fatalf("self_mending YAML must rely on the default sketch and leave the per-series layer off:\n%s", sm)
	}
	if _, err := SketchCacheYAML(ArmExact, c); err == nil {
		t.Fatal("the exact arm must have no sketch-cache config")
	}
	if strings.Contains(cms, "heavy_hitters") || strings.Contains(sm, "heavy_hitters") {
		t.Fatal("only the heap arms set heavy_hitters")
	}
	if _, err := SketchCacheYAML(ArmCMSSafeHeap, c); err == nil {
		t.Fatal("a heap arm without heavy_hitters must be rejected")
	}
	c.HeavyHitters = 100
	cmsHeap, err := SketchCacheYAML(ArmCMSSafeHeap, c)
	if err != nil || !strings.Contains(cmsHeap, "  sketch: cms\n  heavy_hitters: 100\n  heavy_hitters_ranges: true\n") {
		t.Fatalf("cms_safe_heap YAML (%v):\n%s", err, cmsHeap)
	}
	smHeap, err := SketchCacheYAML(ArmSelfMendingHeap, c)
	if err != nil || strings.Contains(smHeap, "sketch:") || !strings.Contains(smHeap, "  heavy_hitters: 100\n") {
		t.Fatalf("self_mending_heap YAML (%v):\n%s", err, smHeap)
	}
}

func TestParseArms(t *testing.T) {
	arms, err := ParseArms("exact, self_mending_ewma_thr")
	if err != nil || len(arms) != 2 || arms[1] != ArmSMEWMAThr {
		t.Fatalf("ParseArms = %v, %v", arms, err)
	}
	for _, bad := range []string{"exact,exact", "hll", "self_mending", "cms_safe", "self_mending_heap"} {
		if _, err := ParseArms(bad); err == nil {
			t.Errorf("ParseArms(%q) accepted", bad)
		}
	}
}

func TestParseCacheInfo(t *testing.T) {
	info := ParseCacheInfo([]string{
		"PromQL info: something else",
		"PromQL info: answered from sketch cache (layer=topk unseen_error=0.0123 epsilon=0.00265 error_envelope=1.5e+06 late_samples_dropped=0)",
	})
	want := CacheInfo{Present: true, Layer: "topk", UnseenError: "0.0123", Epsilon: "0.00265", ErrorEnvelope: "1.5e+06", LateSamplesDropped: "0"}
	if info != want {
		t.Fatalf("ParseCacheInfo = %+v, want %+v", info, want)
	}
	if got := ParseCacheInfo([]string{"PromQL info: answered from the sketch cache (unseen_error=1, new_key=2)"}); !got.Present || got.UnseenError != "1" {
		t.Fatalf("tolerant parse = %+v", got)
	}
	if got := ParseCacheInfo(nil); got.Present {
		t.Fatalf("no infos parsed as present: %+v", got)
	}
}

func TestScoreAnswer(t *testing.T) {
	ref := []pcapanomaly.PrometheusTopK{{SourceIP: "a", Bytes: 100}, {SourceIP: "b", Bytes: 50}}
	got := []pcapanomaly.PrometheusTopK{{SourceIP: "a", Bytes: 110}, {SourceIP: "c", Bytes: 60}}
	truth := map[string]float64{"a": 100, "b": 50, "c": 40}
	s := ScoreAnswer(got, ref, func(k string) (float64, bool) { v, ok := truth[k]; return v, ok })
	if s.Precision != 0.5 || s.Recall != 0.5 || s.ScoredKeys != 2 || s.MaxAbsError != 20 || s.MeanAbsError != 15 {
		t.Fatalf("score = %+v", s)
	}
	if math.Abs(s.MeanRelativeError-0.3) > 1e-12 || math.Abs(s.MaxRelativeError-0.5) > 1e-12 {
		t.Fatalf("relative errors = %+v", s)
	}
	// Against an exact arm only its own top-k values are known.
	s = ScoreAnswer(got, ref, func(k string) (float64, bool) { v, ok := map[string]float64{"a": 100, "b": 50}[k]; return v, ok })
	if s.ScoredKeys != 1 || s.MeanAbsError != 10 {
		t.Fatalf("exact-arm score = %+v", s)
	}
	if s := ScoreAnswer(nil, nil, func(string) (float64, bool) { return 0, false }); s.Precision != 1 || s.Recall != 1 {
		t.Fatalf("empty vs empty = %+v", s)
	}
}

func TestPercentile(t *testing.T) {
	ds := []time.Duration{5, 1, 3, 2, 4}
	if Percentile(ds, 0.5) != 3 || Percentile(ds, 0.99) != 5 || Percentile(nil, 0.5) != 0 {
		t.Fatal("nearest-rank percentile")
	}
}

func TestParseControllerAndYAML(t *testing.T) {
	spec, err := ParseSMSpec("aligned_ewma:min=2048@4e5")
	if err != nil {
		t.Fatal(err)
	}
	base, opts, err := ParseController(spec.Controller)
	if err != nil || base != "aligned_ewma" || opts != (ControllerOptions{MinCols: 2048}) || spec.TargetError != 4e5 {
		t.Fatalf("ParseController(%q) = %q, %+v, %v", spec.Controller, base, opts, err)
	}
	if base, opts, err := ParseController("aligned_ewma"); err != nil || base != "aligned_ewma" || opts != (ControllerOptions{}) {
		t.Fatalf("no options: %q, %+v, %v", base, opts, err)
	}
	base, opts, err = ParseController("aligned_ewma:grow=2:min=4096:hold=6")
	if err != nil || base != "aligned_ewma" || opts != (ControllerOptions{MinCols: 4096, ShrinkHold: 6, GrowCap: 2}) || opts.String() != ":min=4096:hold=6:grow=2" {
		t.Fatalf("all options: %q, %+v (%s), %v", base, opts, opts, err)
	}
	base, opts, err = ParseController("aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5")
	if err != nil || base != "aligned_ewma" || opts != (ControllerOptions{ShrinkHold: 6, GrowCap: 2, Jump: 4, JumpExp: 0.5}) || opts.String() != ":hold=6:grow=2:jump=4:jumpexp=0.5" {
		t.Fatalf("jump options: %q, %+v (%s), %v", base, opts, opts, err)
	}
	// The paper's spec round-trips.
	paper := "aligned_ewma:min=1024:hold=6:grow=2:jump=4:jumpexp=0.5@1601"
	if spec, err := ParseSMSpec(paper); err != nil || spec.String() != paper {
		t.Fatalf("ParseSMSpec(%q) = %s, %v", paper, spec, err)
	} else if base, opts, err := ParseController(spec.Controller); err != nil || base+opts.String() != spec.Controller {
		t.Fatalf("ParseController(%q) = %q, %s, %v", spec.Controller, base, opts, err)
	}
	for _, bad := range []string{"aligned_ewma:hold=0", "aligned_ewma:grow=1", "aligned_ewma:min=x", "aligned_ewma:wide=2", "aligned_ewma:hold", "aligned_ewma:jump=0", "aligned_ewma:jumpx=1.2", "aligned_ewma:settle=0.95"} {
		if _, _, err := ParseController(bad); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
	var c SketchCacheConfig
	if err := c.SetController("aligned_ewma:min=2048:hold=6:grow=2"); err != nil {
		t.Fatal(err)
	}
	c.Metric, c.GroupBy, c.Window, c.Retain, c.InitCol = "network_flow_bytes_observed", []string{"src_ip"}, time.Minute, 3, 1024
	y, err := SketchCacheYAML(ArmSelfMending, c)
	if err != nil || !strings.Contains(y, "  controller: aligned_ewma\n  controller_min_cols: 2048\n  controller_shrink_hold: 6\n  controller_grow_cap: 2\n") {
		t.Fatalf("YAML (%v):\n%s", err, y)
	}
	if err := c.SetController("aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5"); err != nil {
		t.Fatal(err)
	}
	if y, err := SketchCacheYAML(ArmSelfMending, c); err != nil || !strings.Contains(y, "  controller_grow_cap: 2\n  controller_jump: 4\n  controller_jump_exp: 0.5\n") {
		t.Fatalf("jump YAML (%v):\n%s", err, y)
	}
	if err := c.SetController("aligned_ewma:min=2048"); err != nil {
		t.Fatal(err)
	}
	if y, _ := SketchCacheYAML(ArmSelfMending, c); strings.Contains(y, "shrink_hold") || strings.Contains(y, "grow_cap") || strings.Contains(y, "jump") {
		t.Fatalf("options off must not be written:\n%s", y)
	}
}

func TestThresholdArmYAML(t *testing.T) {
	c := SketchCacheConfig{Metric: "network_flow_bytes_observed", GroupBy: []string{"src_ip"}, Window: time.Minute, Retain: 32, InitCol: 1024,
		Controller: "aligned_ewma", ControllerMinCols: 1024, TargetError: 4e5, SubSketches: 4, Threshold: 2.5e7}
	y, err := SketchCacheYAML(ArmSMEWMAThr, c)
	if err != nil || !strings.Contains(y, "  controller: aligned_ewma\n  controller_min_cols: 1024\n  sub_sketches: 4\n  threshold_min: 2.5e+07\n") || strings.Contains(y, "heavy_hitters") {
		t.Fatalf("self_mending_ewma_thr YAML (%v):\n%s", err, y)
	}
	cms, err := SketchCacheYAML(ArmCMSSafeThr, SketchCacheConfig{Metric: "network_flow_bytes_observed", GroupBy: []string{"src_ip"}, Window: time.Minute, Retain: 32, InitCol: 1396, SubSketches: 4, Threshold: 2.5e7})
	if err != nil || !strings.Contains(cms, "  sketch: cms\n  threshold_min: 2.5e+07\n") || strings.Contains(cms, "sub_sketches") {
		t.Fatalf("cms_safe_thr YAML (%v):\n%s", err, cms)
	}
	if _, err := SketchCacheYAML(ArmCMSSafeThr, SketchCacheConfig{Metric: "network_flow_bytes_observed", GroupBy: []string{"src_ip"}, Window: time.Minute, Retain: 32, InitCol: 1396}); err == nil {
		t.Fatal("a threshold arm without a threshold must be rejected")
	}
	if ArmSMEWMAThr.Controller() != "aligned_ewma" || !ArmCMSStartThr.Threshold() || ArmExact.Threshold() {
		t.Fatal("arm properties")
	}
}

func TestAboveOfAndTheta(t *testing.T) {
	sums := map[string]uint64{"a": 10, "b": 30, "c": 20, "d": 5}
	got := AboveOf(sums, 10)
	if len(got) != 2 || got[0].SourceIP != "b" || got[1].SourceIP != "c" {
		t.Fatalf("AboveOf = %v", got)
	}
	wins := []map[string]uint64{{"a": 100, "b": 50, "c": 10}, {"a": 80, "b": 70, "c": 60, "d": 5}}
	th := ThetaForMeanCount(wins, 2) // the 4 largest values: 100, 80, 70, 60
	n := 0
	for _, w := range wins {
		n += len(AboveOf(w, th))
	}
	if n != 4 {
		t.Fatalf("theta %g keeps %d values above it, want 4 (mean 2 per window)", th, n)
	}
	if ThetaW(1e6, 5*time.Minute, time.Minute) != 5e6 {
		t.Fatal("ThetaW")
	}
}
