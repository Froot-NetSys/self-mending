package pcapanomaly

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type PrometheusResources struct {
	CapturedAt                             time.Time `json:"captured_at"`
	ResidentBytes, HeadSeries, HeadChunks  float64
	HeadChunkStorageBytes, WALStorageBytes float64
	HeadSamplesAppended, OutOfOrderSamples float64
	TSDBDiskBytes, CgroupMemoryLimitBytes  uint64
	PrometheusVersion                      string
	Missing                                []string
}

func CollectPrometheusResources(ctx context.Context, baseURL, storagePath, cgroupPath string) (PrometheusResources, error) {
	r := PrometheusResources{CapturedAt: time.Now().UTC()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/metrics", nil)
	if err != nil {
		return r, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return r, fmt.Errorf("Prometheus metrics HTTP %d", resp.StatusCode)
	}
	values := map[string]float64{}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		if i := strings.IndexByte(name, '{'); i >= 0 {
			name = name[:i]
		}
		v, e := strconv.ParseFloat(fields[1], 64)
		if e == nil {
			values[name] += v
		}
	}
	if err := scanner.Err(); err != nil {
		return r, err
	}
	get := func(dst *float64, names ...string) {
		for _, n := range names {
			if v, ok := values[n]; ok {
				*dst = v
				return
			}
		}
		r.Missing = append(r.Missing, names[0])
	}
	get(&r.ResidentBytes, "process_resident_memory_bytes")
	get(&r.HeadSeries, "prometheus_tsdb_head_series")
	get(&r.HeadChunks, "prometheus_tsdb_head_chunks")
	get(&r.HeadChunkStorageBytes, "prometheus_tsdb_head_chunks_storage_size_bytes")
	get(&r.WALStorageBytes, "prometheus_tsdb_wal_storage_size_bytes")
	get(&r.HeadSamplesAppended, "prometheus_tsdb_head_samples_appended_total")
	get(&r.OutOfOrderSamples, "prometheus_tsdb_head_out_of_order_samples_appended_total")
	if storagePath != "" {
		r.TSDBDiskBytes, err = directoryBytes(storagePath)
		if err != nil {
			return r, err
		}
	}
	if cgroupPath != "" {
		r.CgroupMemoryLimitBytes, err = readLimit(cgroupPath)
		if err != nil {
			return r, fmt.Errorf("read cgroup memory limit: %w", err)
		}
	}
	r.PrometheusVersion = prometheusVersion(ctx, baseURL)
	return r, nil
}
func directoryBytes(root string) (uint64, error) {
	var total uint64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, e := d.Info()
			if e != nil {
				return e
			}
			total += uint64(info.Size())
		}
		return nil
	})
	return total, err
}
func readLimit(path string) (uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(string(b))
	if s == "max" {
		return 0, nil
	}
	return strconv.ParseUint(s, 10, 64)
}
func prometheusVersion(ctx context.Context, baseURL string) string {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v1/status/buildinfo", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var v struct {
		Data struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if json.NewDecoder(resp.Body).Decode(&v) != nil {
		return ""
	}
	return v.Data.Version
}
