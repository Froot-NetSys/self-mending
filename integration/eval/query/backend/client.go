package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"
)

// writer pushes samples into a backend over Prometheus remote_write.
//
// The protocol is snappy-compressed prompb.WriteRequest. Prometheus (started
// with --web.enable-remote-write-receiver) and VictoriaMetrics both accept it
// at the same path, so one writer serves both -- the same reason one reader
// reads from both.
//
// Ingestion is NOT part of any measurement; it only has to be correct and
// finished before the timed queries start.
type writer struct {
	url    string
	client *http.Client
}

func newWriter(baseURL string, timeout time.Duration) *writer {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &writer{url: baseURL + "/api/v1/write", client: &http.Client{Timeout: timeout}}
}

// ingest writes every sample of one shape, in batches of at most batchSamples.
//
// Batches are cut across the key-sorted series list and each series' samples
// stay in ascending order, so no series ever receives an out-of-order append --
// which both backends reject outright.
func (w *writer) ingest(ctx context.Context, d *Dataset, batchSamples int) error {
	var (
		batch   []prompb.TimeSeries
		pending int
	)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := w.send(ctx, batch); err != nil {
			return err
		}
		batch, pending = batch[:0], 0
		return nil
	}

	for _, s := range d.Series {
		for start := 0; start < len(s.TimestampsMS); {
			room := batchSamples - pending
			if room <= 0 {
				if err := flush(); err != nil {
					return err
				}
				continue
			}
			end := min(start+room, len(s.TimestampsMS))
			samples := make([]prompb.Sample, 0, end-start)
			for _, ts := range s.TimestampsMS[start:end] {
				// Value 1 per occurrence: the drawn value is carried by the
				// `key` label (see Dataset's doc), so what a sample says is
				// "this key occurred here", and count_over_time counts them.
				samples = append(samples, prompb.Sample{Value: 1, Timestamp: ts})
			}
			batch = append(batch, prompb.TimeSeries{
				Labels:  w.labelsFor(d, s.Key),
				Samples: samples,
			})
			pending += end - start
			start = end
		}
	}
	return flush()
}

func (w *writer) labelsFor(d *Dataset, key string) []prompb.Label {
	return []prompb.Label{
		{Name: "__name__", Value: d.Metric},
		{Name: "key", Value: key},
		{Name: "run", Value: d.Run},
		{Name: "shape", Value: d.Shape},
	}
}

func (w *writer) send(ctx context.Context, tss []prompb.TimeSeries) error {
	raw, err := (&prompb.WriteRequest{Timeseries: tss}).Marshal()
	if err != nil {
		return fmt.Errorf("marshal WriteRequest: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url,
		bytes.NewReader(snappy.Encode(nil, raw)))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Encoding", "snappy")
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("X-Prometheus-Remote-Write-Version", "0.1.0")

	resp, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf("POST %s: %w", w.url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("POST %s: HTTP %d: %s", w.url, resp.StatusCode, bytes.TrimSpace(body))
	}
	return nil
}

// waitQueryable blocks until the backend returns every sample of this shape, or
// the deadline passes.
//
// This is a poll on a condition rather than a fixed sleep on purpose: how long
// a backend takes to make a write visible to search is not deterministic (it
// depends on flush intervals, in-memory part rotation, and in VictoriaMetrics'
// case on -search.latencyOffset), and a sleep long enough to be safe would be
// mostly waste while still being occasionally wrong. Timing a query against a
// half-ingested range would silently measure a smaller range than the row
// claims.
func waitQueryable(ctx context.Context, rd *reader, cfg Config, d *Dataset) error {
	expr := d.TotalExpr()
	deadline := time.Now().Add(cfg.ReadyTimeout)
	want := float64(d.Samples)

	var last float64
	for attempt := 0; ; attempt++ {
		got, _, err := instant(ctx, rd, expr, d.EndMS)
		if err == nil {
			last = got
			if got >= want {
				if got > want {
					return fmt.Errorf("backend reports %.0f samples in range, more than the %.0f written: "+
						"the run id did not isolate this run's series", got, want)
				}
				return nil
			}
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("after %s and %d attempts, last error: %w", cfg.ReadyTimeout, attempt+1, err)
			}
			return fmt.Errorf("after %s and %d attempts the backend still reports only %.0f of %.0f samples",
				cfg.ReadyTimeout, attempt+1, last, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(cfg.ReadyPoll):
		}
	}
}

// instant sends one instant query and reduces the returned vector to (sum of
// values, number of series).
//
// The sum is inside the timed section on purpose. The in-process baselines time
// their own per-key accumulation as the "score" phase, so excluding decoding
// and summing here would compare a partial cost against a whole one.
func instant(ctx context.Context, rd *reader, expr string, atMS int64) (float64, int, error) {
	res, err := rd.instantQuery(ctx, expr, atMS)
	if err != nil {
		return 0, 0, err
	}
	if res.Status != "success" {
		return 0, 0, fmt.Errorf("backend returned status %q (%s): %s", res.Status, res.ErrorType, res.Error)
	}
	return sumVector(res.Data)
}

// sumVector adds up an instant-vector payload. Prometheus and VictoriaMetrics
// both render a sample value as a JSON STRING (so NaN and Inf survive the round
// trip), which is why this parses rather than reading a float directly.
func sumVector(data json.RawMessage) (float64, int, error) {
	var payload struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Value [2]json.RawMessage `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0, 0, fmt.Errorf("decode instant-vector payload: %w", err)
	}
	if payload.ResultType != "" && payload.ResultType != "vector" {
		return 0, 0, fmt.Errorf("expected an instant vector, got resultType %q", payload.ResultType)
	}

	var sum float64
	for i, r := range payload.Result {
		var s string
		if err := json.Unmarshal(r.Value[1], &s); err != nil {
			return 0, 0, fmt.Errorf("decode value of series %d: %w", i, err)
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("parse value %q of series %d: %w", s, i, err)
		}
		if math.IsNaN(v) {
			continue
		}
		sum += v
	}
	return sum, len(payload.Result), nil
}
