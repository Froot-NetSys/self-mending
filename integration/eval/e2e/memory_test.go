package e2e

import (
	"strings"
	"testing"
)

func TestParseSketchMemory(t *testing.T) {
	text := `# HELP sketchcache_sketch_bytes x
# TYPE sketchcache_sketch_bytes gauge
sketchcache_sketch_bytes{layer="topk",metric="a"} 40960
sketchcache_sketch_bytes{layer="topk",metric="b"} 1024
sketchcache_sketch_bytes{layer="topk_over_time",metric="a"} 7
sketchcache_bookkeeping_bytes{layer="topk",metric="a"} 2.5e+06
sketchcache_windows{layer="topk",metric="a"} 3
process_resident_memory_bytes 1.5e+09
prometheus_tsdb_head_series 12
`
	m, err := ParseSketchMemory(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	if !m.Present || m.SketchBytes != 41984 || m.BookkeepingBytes != 2.5e6 || m.Windows != 3 || m.ResidentBytes != 1.5e9 {
		t.Fatalf("got %+v", m)
	}
	m, err = ParseSketchMemory(strings.NewReader("process_resident_memory_bytes 10\n"))
	if err != nil || m.Present || m.ResidentBytes != 10 {
		t.Fatalf("exact arm: got %+v, %v", m, err)
	}
}
