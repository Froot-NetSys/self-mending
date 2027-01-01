package pcapanomaly

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/golang/snappy"
	"github.com/prometheus/prometheus/prompb"
)

type LabelMode string

const (
	LabelsSourceOnly LabelMode = "src-only"
	LabelsFiveTuple  LabelMode = "five-tuple"
	// LabelsCacheKey keys series by the cache key of a cache request trace
	// (ReadCacheTrace): cache_request_bytes{key=...}.
	LabelsCacheKey LabelMode = "cache-key"
)

// SingleKey reports whether m keys every series by one label (KeyLabel).
func (m LabelMode) SingleKey() bool {
	return m == LabelsSourceOnly || m == LabelsCacheKey
}

// KeyLabel is the label a single-key mode keys its series by: key for
// cache-key, src_ip otherwise.
func (m LabelMode) KeyLabel() string {
	if m == LabelsCacheKey {
		return "key"
	}
	return "src_ip"
}

// MetricName is the byte-delta metric of the mode's trace:
// cache_request_bytes for cache-key, network_flow_bytes_observed otherwise.
func (m LabelMode) MetricName() string {
	if m == LabelsCacheKey {
		return "cache_request_bytes"
	}
	return "network_flow_bytes_observed"
}

// RemoteWriter writes one byte-delta gauge sample per flow and flush interval.
// A delta gauge is deliberate: sparse cumulative counters cannot be recovered
// exactly with increase() when a flow has fewer than two samples in a query
// range. sum_over_time() over these deltas exactly matches the packet-byte
// oracle for aligned flush boundaries.
type RemoteWriter struct {
	URL, Metric string
	Mode        LabelMode
	Client      *http.Client
	Stats       RemoteWriteStats
}

type RemoteWriteStats struct {
	Requests, FailedRequests          uint64
	AttemptedSeries, AttemptedSamples uint64
	AcceptedSeries, AcceptedSamples   uint64
}

func NewRemoteWriter(baseURL string, mode LabelMode) *RemoteWriter {
	return &RemoteWriter{URL: baseURL + "/api/v1/write", Metric: mode.MetricName(), Mode: mode, Client: &http.Client{Timeout: 30 * time.Second}}
}

// Write sends deltas in one request. Deltas of the same series (after label
// mode projection) and timestamp are summed into one sample, so no series
// carries a duplicate timestamp; one series' samples are sent in time order.
func (w *RemoteWriter) Write(ctx context.Context, deltas []FlowDelta) error {
	type sampleKey struct {
		key FlowKey
		t   int64
	}
	combined := make(map[sampleKey]uint64, len(deltas))
	for _, d := range deltas {
		key := d.Key
		if w.Mode.SingleKey() {
			key = FlowKey{SourceIP: key.SourceIP} // the key (KeyLabel)
		}
		combined[sampleKey{key, d.Timestamp.UnixMilli()}] += d.Bytes
	}
	samples := make(map[FlowKey][]prompb.Sample, len(combined))
	for k, bytes := range combined {
		samples[k.key] = append(samples[k.key], prompb.Sample{Timestamp: k.t, Value: float64(bytes)})
	}
	series := make([]prompb.TimeSeries, 0, len(samples))
	for key, ss := range samples {
		sort.Slice(ss, func(i, j int) bool { return ss[i].Timestamp < ss[j].Timestamp })
		series = append(series, prompb.TimeSeries{Labels: w.labels(key), Samples: ss})
	}
	if len(series) == 0 {
		return nil
	}
	w.Stats.Requests++
	w.Stats.AttemptedSeries += uint64(len(series))
	for _, ts := range series {
		w.Stats.AttemptedSamples += uint64(len(ts.Samples))
	}
	request := prompb.WriteRequest{Timeseries: series}
	raw, err := request.Marshal()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(snappy.Encode(nil, raw)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Encoding", "snappy")
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("X-Prometheus-Remote-Write-Version", "0.1.0")
	resp, err := w.Client.Do(req)
	if err != nil {
		w.Stats.FailedRequests++
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		w.Stats.FailedRequests++
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("remote write HTTP %d: %s", resp.StatusCode, body)
	}
	w.Stats.AcceptedSeries += uint64(len(series))
	for _, ts := range series {
		w.Stats.AcceptedSamples += uint64(len(ts.Samples))
	}
	return nil
}

func (w *RemoteWriter) labels(k FlowKey) []prompb.Label {
	labels := []prompb.Label{{Name: "__name__", Value: w.Metric}, {Name: w.Mode.KeyLabel(), Value: k.SourceIP}}
	if w.Mode == LabelsFiveTuple {
		labels = append(labels, prompb.Label{Name: "dst_ip", Value: k.DestIP}, prompb.Label{Name: "src_port", Value: strconv.Itoa(int(k.SourcePort))}, prompb.Label{Name: "dst_port", Value: strconv.Itoa(int(k.DestPort))}, prompb.Label{Name: "protocol", Value: k.Protocol})
	}
	sort.Slice(labels[1:], func(i, j int) bool { return labels[1+i].Name < labels[1+j].Name })
	return labels
}

type PrometheusTopK struct {
	SourceIP string
	Bytes    float64
}

func QueryPrometheusTopK(ctx context.Context, baseURL, metric string, k int, at time.Time, lookback time.Duration) ([]PrometheusTopK, time.Duration, error) {
	answer, latency, err := QueryPrometheusTopKAnswer(ctx, baseURL, metric, k, at, lookback)
	return answer.TopK, latency, err
}

// PrometheusTopKAnswer is one canonical-query response: the ranked groups plus
// the response's annotations. The patched engine reports a sketch-cache answer
// in Infos; Warnings carries both engine and sketch-cache warnings.
type PrometheusTopKAnswer struct {
	TopK            []PrometheusTopK
	Infos, Warnings []string
}

// QueryPrometheusTopKAnswer runs the canonical query and keeps the response's
// infos and warnings next to the result.
func QueryPrometheusTopKAnswer(ctx context.Context, baseURL, metric string, k int, at time.Time, lookback time.Duration) (PrometheusTopKAnswer, time.Duration, error) {
	return QueryPrometheusVector(ctx, baseURL, fmt.Sprintf("topk(%d, sum by (src_ip) (sum_over_time(%s[%s])))", k, metric, prometheusDuration(lookback)), "src_ip", at)
}

// ThresholdQuery is the threshold heavy-hitter query (P6): every key
// (label, e.g. src_ip or key) whose bytes over lookback exceed theta.
func ThresholdQuery(metric, label string, theta float64, lookback time.Duration) string {
	return fmt.Sprintf("sum by (%s) (sum_over_time(%s[%s])) > %s", label, metric, prometheusDuration(lookback), strconv.FormatFloat(theta, 'g', -1, 64))
}

// QueryPrometheusVector runs an instant query whose result is a vector of
// series keyed by label (src_ip, key) and keeps the response's infos and
// warnings.
func QueryPrometheusVector(ctx context.Context, baseURL, expr, label string, at time.Time) (PrometheusTopKAnswer, time.Duration, error) {
	var answer PrometheusTopKAnswer
	v := url.Values{"query": {expr}, "time": {strconv.FormatFloat(float64(at.UnixNano())/1e9, 'f', -1, 64)}}
	start := time.Now()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v1/query?"+v.Encode(), nil)
	resp, err := http.DefaultClient.Do(req)
	latency := time.Since(start)
	if err != nil {
		return answer, latency, err
	}
	defer resp.Body.Close()
	var result struct {
		Status   string   `json:"status"`
		Error    string   `json:"error"`
		Infos    []string `json:"infos"`
		Warnings []string `json:"warnings"`
		Data     struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Value  []json.RawMessage `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return answer, latency, err
	}
	if resp.StatusCode/100 != 2 || result.Status != "success" {
		return answer, latency, fmt.Errorf("Prometheus query failed: %s", result.Error)
	}
	answer.Infos, answer.Warnings = result.Infos, result.Warnings
	out := make([]PrometheusTopK, 0, len(result.Data.Result))
	for _, item := range result.Data.Result {
		if len(item.Value) != 2 {
			continue
		}
		var s string
		if err := json.Unmarshal(item.Value[1], &s); err != nil {
			continue
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		out = append(out, PrometheusTopK{item.Metric[label], n})
	}
	answer.TopK = out
	return answer, latency, nil
}

func prometheusDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", int64(d/time.Hour))
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int64(d/time.Minute))
	}
	return fmt.Sprintf("%ds", int64(d/time.Second))
}
