package sketchcache

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := `
window: 1s
retain: 8
row: 5
init_col: 64
target_error: 1.0
adapt: proportional
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := LoadYAML(path)
	if err != nil {
		t.Fatalf("LoadYAML: %v", err)
	}
	want := Config{WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0, Adapt: "proportional"}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("cfg = %+v, want %+v", cfg, want)
	}
	// The loaded config must actually be usable.
	if _, err := New(cfg); err != nil {
		t.Errorf("New(cfg): %v", err)
	}
}

func TestLoadYAMLTopKBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := `
window: 1s
retain: 8
row: 5
init_col: 64
target_error: 1.0
topk:
  init_col: 1024
  rollup: sum_over_time
  group_by:
    http_requests_total: [path]
  heavy_hitters: 8
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := LoadYAML(path)
	if err != nil {
		t.Fatalf("LoadYAML: %v", err)
	}
	want := Config{
		WindowMS: 1000, Retain: 8, Row: 5, InitCol: 64, TargetError: 1.0,
		TopKInitCol: 1024, TopKRollup: "sum_over_time",
		TopKGroupBy:      map[string][]string{"http_requests_total": {"path"}},
		TopKHeavyHitters: 8,
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("cfg = %+v, want %+v", cfg, want)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New(cfg): %v", err)
	}
	if !c.TopKConfigured() {
		t.Error("expected the shared topk sketches to be enabled")
	}
	names, ok := c.TopKGroupKey("http_requests_total")
	if !ok || len(names) != 1 || names[0] != "path" {
		t.Errorf("TopKGroupKey = %v, %v, want [path], true", names, ok)
	}
}

func TestLoadYAMLTopKDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "window: 1s\ntopk:\n  disabled: true\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := LoadYAML(path)
	if err != nil {
		t.Fatalf("LoadYAML: %v", err)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New(cfg): %v", err)
	}
	if c.TopKConfigured() {
		t.Error("expected the shared topk sketches to be disabled")
	}
}

func TestLoadYAMLTopKOverTimeBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "window: 1s\nretain: 8\ntopk_over_time:\n  heavy_hitters: 4\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := LoadYAML(path)
	if err != nil {
		t.Fatalf("LoadYAML: %v", err)
	}
	if want := (Config{WindowMS: 1000, Retain: 8, TopKOverTimeHeavyHitters: 4}); !reflect.DeepEqual(cfg, want) {
		t.Errorf("cfg = %+v, want %+v", cfg, want)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New(cfg): %v", err)
	}
	if !c.TopKOverTimeCanAnswer(4, 1000) {
		t.Error("expected the per-series topk_over_time sketches to be built")
	}
}

func TestLoadYAMLRejectsNonPositiveWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("retain: 8\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := LoadYAML(path); err == nil {
		t.Error("expected an error for a missing/zero window")
	}
}

func TestLoadYAMLRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	body := "window: 1s\nnot_a_real_field: 1\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := LoadYAML(path); err == nil {
		t.Error("expected UnmarshalStrict to reject an unknown field")
	}
}

func TestLoadYAMLMissingFile(t *testing.T) {
	if _, err := LoadYAML(filepath.Join(t.TempDir(), "does-not-exist.yaml")); err == nil {
		t.Error("expected an error for a missing file")
	}
}
