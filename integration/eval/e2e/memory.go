package e2e

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// SketchMemory is one scrape of a patched Prometheus's /metrics: the sketch
// cache's own memory gauges for the shared topk layer (summed over metrics)
// and the process RSS. Present is false when the gauges are absent: the exact
// arm, or a binary without them.
type SketchMemory struct {
	Present          bool
	SketchBytes      float64 // sketchcache_sketch_bytes{layer="topk"}: retained windows' counters
	BookkeepingBytes float64 // sketchcache_bookkeeping_bytes{layer="topk"}: candidate keys or heaps
	Windows          float64 // sketchcache_windows{layer="topk"}
	ResidentBytes    float64 // process_resident_memory_bytes
}

// ScrapeSketchMemory reads url's /metrics.
func ScrapeSketchMemory(ctx context.Context, url string) (SketchMemory, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/metrics", nil)
	if err != nil {
		return SketchMemory{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return SketchMemory{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return SketchMemory{}, fmt.Errorf("GET /metrics: HTTP %d", resp.StatusCode)
	}
	return ParseSketchMemory(resp.Body)
}

// ParseSketchMemory parses the Prometheus text exposition format.
func ParseSketchMemory(r io.Reader) (SketchMemory, error) {
	var m SketchMemory
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		name, labels, value, ok := splitSample(line)
		if !ok {
			continue
		}
		var dst *float64
		switch name {
		case "sketchcache_sketch_bytes":
			dst = &m.SketchBytes
		case "sketchcache_bookkeeping_bytes":
			dst = &m.BookkeepingBytes
		case "sketchcache_windows":
			dst = &m.Windows
		case "process_resident_memory_bytes":
			m.ResidentBytes = value
			continue
		default:
			continue
		}
		if !strings.Contains(labels, `layer="topk"`) {
			continue
		}
		m.Present = true
		*dst += value
	}
	return m, sc.Err()
}

// splitSample splits `name{labels} value [timestamp]`.
func splitSample(line string) (name, labels string, value float64, ok bool) {
	rest := line
	if i := strings.IndexByte(line, '{'); i >= 0 {
		j := strings.LastIndexByte(line, '}')
		if j < i {
			return "", "", 0, false
		}
		name, labels, rest = line[:i], line[i+1:j], line[j+1:]
	} else {
		i := strings.IndexByte(line, ' ')
		if i < 0 {
			return "", "", 0, false
		}
		name, rest = line[:i], line[i:]
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", "", 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return "", "", 0, false
	}
	return name, labels, v, true
}
