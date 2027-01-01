package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// reader sends instant queries to a backend over the Prometheus HTTP query
// API. Prometheus and VictoriaMetrics both serve `/api/v1/query`, so one
// reader serves both -- the same reason one writer writes to both.
type reader struct {
	name    string
	baseURL string
	client  *http.Client
}

func newReader(t Target, timeout time.Duration) *reader {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &reader{name: t.Name, baseURL: t.BaseURL, client: &http.Client{Timeout: timeout}}
}

// queryResponse is the Prometheus HTTP API envelope; Data is decoded by the
// caller.
type queryResponse struct {
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data"`
	ErrorType string          `json:"errorType"`
	Error     string          `json:"error"`
}

// instantQuery evaluates expr at atMS.
func (r *reader) instantQuery(ctx context.Context, expr string, atMS int64) (*queryResponse, error) {
	v := url.Values{}
	v.Set("query", expr)
	v.Set("time", strconv.FormatFloat(float64(atMS)/1000.0, 'f', -1, 64))
	u := r.baseURL + "/api/v1/query?" + v.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %w", r.name, err)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: query %s: %w", r.name, r.baseURL, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: read response: %w", r.name, err)
	}
	var out queryResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("%s: decode response (HTTP %d): %w", r.name, resp.StatusCode, err)
	}
	return &out, nil
}
