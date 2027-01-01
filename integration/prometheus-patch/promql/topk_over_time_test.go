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
	"testing"

	"github.com/prometheus/prometheus/promql/promqltest"
)

// TestTopKOverTime exercises topk_over_time end to end through the real
// engine: raw samples come from teststorage's TSDB-backed queryable via the
// normal matrix-selector iterator path (checkAndExpandSeriesSet,
// matrixIterSlice), ranked exactly (no sketch) by funcTopKOverTime, and
// reported through evalAggregationOverTime's per-step label-hash fan-out.
//
// series samples 1 2 2 3 3 3 at t=0,1m,2m,3m,4m,5m. At t=5m the 5m window is
// (0,5m], excluding t=0 (range boundaries are exclusive on the left): the
// five samples in range are 2,2,3,3,3, so value 3 occurs 3 times and value 2
// occurs 2 times.
func TestTopKOverTime(t *testing.T) {
	engine := promqltest.NewTestEngine(t, false, 0, promqltest.DefaultMaxSamplesPerQuery)

	promqltest.RunTest(t, `
load 1m
	series 1 2 2 3 3 3

# Exact evaluation carries no sketch-cache info.
eval instant at 5m topk_over_time(2, series[5m])
	expect no_info
	{value="3", rank="1"} 3
	{value="2", rank="2"} 2

# k larger than the number of distinct values reports as many as exist.
eval instant at 5m topk_over_time(5, series[5m])
	{value="3", rank="1"} 3
	{value="2", rank="2"} 2

# k=1 is MetricsQL's mode_over_time: the single most frequent value.
eval instant at 1m topk_over_time(1, series[5m])
	{value="1", rank="1"} 1

# Ranking legitimately shifts step to step as the window admits samples 3 and
# 4 minutes in: at 4m, values 2 and 3 are tied at count 2 each, broken by
# value ascending (2 before 3); by 5m value 3 has pulled ahead outright. Each
# output series has exactly one populated point and one gap, proving output
# series are tracked by label hash across steps rather than a fixed identity.
eval range from 4m to 5m step 1m topk_over_time(2, series[5m])
	{value="2", rank="1"} 2 _
	{value="3", rank="2"} 2 _
	{value="3", rank="1"} _ 3
	{value="2", rank="2"} _ 2

# A non-positive or non-integer k is refused with a warning, not a crash.
eval_warn instant at 5m topk_over_time(0, series[5m])

eval_warn instant at 5m topk_over_time(1.5, series[5m])
`, engine)
}
