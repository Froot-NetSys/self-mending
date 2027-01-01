package pcapanomaly

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectPrometheusResources(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			fmt.Fprintln(w, "process_resident_memory_bytes 100\nprometheus_tsdb_head_series 7\nprometheus_tsdb_head_chunks 9\nprometheus_tsdb_head_chunks_storage_size_bytes 200\nprometheus_tsdb_wal_storage_size_bytes 300\nprometheus_tsdb_head_samples_appended_total 50\nprometheus_tsdb_head_out_of_order_samples_appended_total 2")
			return
		}
		fmt.Fprint(w, `{"data":{"version":"3.14.0"}}`)
	}))
	defer s.Close()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "x"), []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := CollectPrometheusResources(context.Background(), s.URL, d, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.ResidentBytes != 100 || got.HeadSeries != 7 || got.TSDBDiskBytes != 4 || got.PrometheusVersion != "3.14.0" {
		t.Fatalf("%+v", got)
	}
}

func TestCollectPrometheusResourcesReportsCgroupReadFailure(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			fmt.Fprintln(w, "process_resident_memory_bytes 100")
			return
		}
		fmt.Fprint(w, `{"data":{"version":"3.14.0"}}`)
	}))
	defer s.Close()
	if _, err := CollectPrometheusResources(context.Background(), s.URL, "", filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected cgroup read error")
	}
}
