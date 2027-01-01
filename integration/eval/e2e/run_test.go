package e2e

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"

	pcapanomaly "github.com/froot-netsys/self-mending/integration/eval/pcap_anomaly_detection"
)

func TestShardedWriterKeepsEachSeriesInOneRequest(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	seenIn := map[string]int{} // src_ip -> request number
	samples := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		raw, _ := snappy.Decode(nil, body)
		var req prompb.WriteRequest
		if err := req.Unmarshal(raw); err != nil {
			t.Error(err)
		}
		mu.Lock()
		defer mu.Unlock()
		requests++
		for _, ts := range req.Timeseries {
			for _, l := range ts.Labels {
				if l.Name == "src_ip" {
					if n, ok := seenIn[l.Value]; ok && n != requests {
						t.Errorf("series %s split across requests", l.Value)
					}
					seenIn[l.Value] = requests
				}
			}
			samples += len(ts.Samples)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()

	w := newShardedWriter(s.URL, pcapanomaly.LabelsSourceOnly, 4)
	at := time.UnixMilli(1000)
	var ds []pcapanomaly.FlowDelta
	for _, src := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8"} {
		ds = append(ds, pcapanomaly.FlowDelta{Timestamp: at, Key: pcapanomaly.FlowKey{SourceIP: src, DestIP: "a"}, Bytes: 1})
		ds = append(ds, pcapanomaly.FlowDelta{Timestamp: at, Key: pcapanomaly.FlowKey{SourceIP: src, DestIP: "b"}, Bytes: 2})
	}
	accepted, err := w.Write(context.Background(), ds)
	if err != nil {
		t.Fatal(err)
	}
	if accepted != 8 || samples != 8 || len(seenIn) != 8 {
		t.Fatalf("accepted %d, server saw %d samples of %d series", accepted, samples, len(seenIn))
	}
	if requests < 2 || requests > 4 {
		t.Fatalf("%d requests, want 2..4 for 8 sources over 4 shards", requests)
	}
}

func TestSortTopKIsBestFirst(t *testing.T) {
	got := []pcapanomaly.PrometheusTopK{{SourceIP: "b", Bytes: 1}, {SourceIP: "c", Bytes: 5}, {SourceIP: "a", Bytes: 1}}
	SortTopK(got)
	if got[0].SourceIP != "c" || got[1].SourceIP != "a" || got[2].SourceIP != "b" {
		t.Fatalf("SortTopK = %v", got)
	}
}

func TestWaitIngested(t *testing.T) {
	var newest atomic.Int64
	at := t0.Add(time.Minute)
	newest.Store(at.Add(-100 * time.Millisecond).UnixNano())
	go func() {
		time.Sleep(30 * time.Millisecond)
		newest.Store(at.UnixNano())
	}()
	start := time.Now()
	if err := waitIngested(context.Background(), &newest, at, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 25*time.Millisecond {
		t.Fatalf("returned after %s, before the boundary's samples were written", d)
	}
	start = time.Now()
	if err := waitIngested(context.Background(), &newest, t0.Add(2*time.Hour), t0.Add(time.Hour)); err != nil || time.Since(start) > 10*time.Millisecond {
		t.Fatal("must not wait past the trace end")
	}
}

func TestWindowOfIsRightClosed(t *testing.T) {
	if windowOf(t0.Add(time.Minute), time.Minute) != windowOf(t0.Add(time.Millisecond), time.Minute) ||
		windowOf(t0.Add(time.Minute+time.Millisecond), time.Minute) == windowOf(t0.Add(time.Minute), time.Minute) {
		t.Fatal("windows are (kW, (k+1)W]")
	}
}
