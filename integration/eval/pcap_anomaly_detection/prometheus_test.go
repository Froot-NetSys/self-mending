package pcapanomaly

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"
)

func TestRemoteWriterAggregatesSourceOnlyDeltas(t *testing.T) {
	var got prompb.WriteRequest
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		raw, err := snappy.Decode(nil, body)
		if err != nil {
			t.Fatal(err)
		}
		if err := got.Unmarshal(raw); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	w := NewRemoteWriter(s.URL, LabelsSourceOnly)
	t0 := time.Unix(10, 0)
	d := []FlowDelta{{t0, FlowKey{SourceIP: "a", DestIP: "x"}, 7}, {t0, FlowKey{SourceIP: "a", DestIP: "y"}, 5}}
	if err := w.Write(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if len(got.Timeseries) != 1 || len(got.Timeseries[0].Samples) != 1 || got.Timeseries[0].Samples[0].Value != 12 {
		t.Fatalf("got %+v", got.Timeseries)
	}
}

func TestRemoteWriterKeepsOneSamplePerSeriesAndTimestamp(t *testing.T) {
	var got prompb.WriteRequest
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		raw, _ := snappy.Decode(nil, body)
		_ = got.Unmarshal(raw)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer s.Close()
	w := NewRemoteWriter(s.URL, LabelsSourceOnly)
	t1, t2 := time.UnixMilli(1100), time.UnixMilli(1200) // 100 ms flush intervals
	d := []FlowDelta{{t2, FlowKey{SourceIP: "a", DestIP: "x"}, 1}, {t1, FlowKey{SourceIP: "a", DestIP: "y"}, 2}, {t1, FlowKey{SourceIP: "a", DestIP: "z"}, 3}}
	if err := w.Write(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if len(got.Timeseries) != 1 {
		t.Fatalf("got %d series", len(got.Timeseries))
	}
	ss := got.Timeseries[0].Samples
	if len(ss) != 2 || ss[0].Timestamp != 1100 || ss[0].Value != 5 || ss[1].Timestamp != 1200 || ss[1].Value != 1 {
		t.Fatalf("samples = %+v, want 1100=>5, 1200=>1", ss)
	}
	if w.Stats.AcceptedSamples != 2 {
		t.Fatalf("accepted samples = %d", w.Stats.AcceptedSamples)
	}
}

func TestSourceOnlyKeysBySource(t *testing.T) {
	w := NewRemoteWriter("http://unused", LabelsSourceOnly)
	ls := w.labels(FlowKey{SourceIP: "10.0.0.1", DestIP: "x"})
	if len(ls) != 2 || ls[1].Name != "src_ip" || ls[1].Value != "10.0.0.1" {
		t.Fatalf("src-only labels %v", ls)
	}
	if q := ThresholdQuery("m", "src_ip", 5e6, time.Minute); q != "sum by (src_ip) (sum_over_time(m[1m])) > 5e+06" {
		t.Fatalf("query %q", q)
	}
}
