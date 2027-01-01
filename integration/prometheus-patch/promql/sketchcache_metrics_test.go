// Copyright The Prometheus Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package promql_test

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/stretchr/testify/require"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql"
)

// TestSketchCacheCollectorOnMetricsPage: the sketch cache's memory gauges
// appear on a /metrics page, per layer and metric, read at scrape time.
func TestSketchCacheCollectorOnMetricsPage(t *testing.T) {
	cache := newGroupKeyedSketchCache(t, 1000, "reqs", []string{"path"})
	reg := prometheus.NewRegistry()
	reg.MustRegister(promql.NewSketchCacheCollector(cache))
	srv := httptest.NewServer(promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	defer srv.Close()
	scrape := func() string {
		resp, err := srv.Client().Get(srv.URL)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}

	require.NotContains(t, scrape(), `sketchcache_sketch_bytes{`, "no metric ingested yet")
	require.NoError(t, cache.InsertOrCreate(labels.FromStrings("__name__", "reqs", "path", "/a"), 100, 1))
	page := scrape()
	for _, want := range []string{
		`sketchcache_sketch_bytes{layer="topk",metric="reqs"} 40960`, // one window of 5 x 1024 counters (the default topk width)
		`sketchcache_windows{layer="topk",metric="reqs"} 1`,
		`sketchcache_bookkeeping_bytes{layer="topk",metric="reqs"} `,
	} {
		require.True(t, strings.Contains(page, want), "missing %q in:\n%s", want, page)
	}
}
