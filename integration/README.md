# Prometheus integration

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

[`self-mending`](../) tumbling-window
sketches compiled directly into **Prometheus** as an in-process sketch cache
underneath the engine's own query evaluation.

A query shape the cache supports is answered from in-memory sketches, with a
*self-measured* error estimate; every other query, and every supported query
the cache cannot cover, falls through to the engine's normal per-sample
evaluation in the same process.

```
┌─ one patched Prometheus binary — a single OS process ───────────────────┐
│                                                                         │
│                  PromQL query                                           │
│                            │                                            │
│                            ▼                                            │
│         the engine's own evaluation (unmodified otherwise)              │
│              ┌───────────────────────────────┐                          │
│              │  supported shape (see table)? │                          │
│              │  covered by retained windows? │                          │
│              └───────────────┬───────────────┘                          │
│                ┌─────────────┴──────────────┐                           │
│                ▼ yes                        ▼ no                        │
│      ┌────────────────────┐        ┌────────────────────┐               │
│      │ answer from        │        │ the engine's own   │               │
│      │ sketchcache.Cache  │        │ exact per-sample   │               │
│      │ (in RAM)           │        │ evaluation         │               │
│      └────────────────────┘        └────────────────────┘               │
│                                                                         │
│  writes: the storage append path mirrors every sample into the same     │
│  in-process Cache as it lands, so the cache is always warm              │
└─────────────────────────────────────────────────────────────────────────┘
```

[`sketchcache/`](sketchcache/) is a small package with no HTTP or PromQL
dependency that wraps the `self-mending` sketches. `prometheus-patch/` is an
overlay staged onto the `prometheus` submodule that calls it from the
engine's evaluation and append paths. `sketchcache.Cache` is a Go struct held
by the engine process (`ev.sketchCache`); a decline is just the absence of a
shortcut inside one function call.

## Supported query patterns

`G` is the set of labels a metric's shared sketch is keyed by, configured per
metric in `topk.group_by`.

| # | Query pattern | How it is answered | Exact or approximate | Status |
|---|---|---|---|---|
| P1 | `topk(k, sum by (G) (sum_over_time(m[W])))` — the main evaluation query, e.g. MAWI's `sum by (src_ip)` | One shared sketch per metric, keyed by the values of `G`, with each sample's value inserted. Each window keeps a candidate set; a query merges every window `W` covers, estimates each candidate, and ranks. | approximate | supported |
| P2 | `topk(k, sum by (G) (count_over_time(m[W])))` | As P1, inserting `1` per sample. A deployment chooses one of P1/P2 (`topk.rollup`). | approximate | supported |
| P3 | Variants: `sum without (…)`, `sum (…)` (one group), unaggregated `topk(k, sum_over_time(m[W]))` | As P1, with the sketch keyed by full series identity. | approximate | supported |
| P4 | `topk_over_time(k, m[W])` | When `topk_over_time.heavy_hitters > 0`: one sketch per series, keyed by sample value, plus a heavy-hitters heap per window. Otherwise not answered from the cache; the engine evaluates it exactly. | approximate (sketched), or exact (engine) | supported |
| P5 | Single-key sum or count: `sum by (G) (sum_over_time(m{G="v"}[W]))`, its `count_over_time` form, and `sum (…)` with no `by` | One Count-Min point query on P1's shared sketch, merged over the windows `W` covers. See [Single-key queries (P5)](#single-key-queries-p5). | approximate | supported |
| P6 | Threshold heavy hitters: `sum by (G) (sum_over_time(m[W])) > θ` with `θ` a number literal, e.g. MAWI's `sum by (src_ip)` with θ_W = θ_1m × W/1m | P1's shared sketch with threshold-admitted candidate sets (`topk.threshold_min`): each window keeps every key whose running estimate reached `threshold_min` at one of its inserts. A query over `N` windows estimates the union of their sets on the merged sketch and returns every group above `θ`. It answers only when `θ / N ≥ threshold_min`: a key whose sum exceeds `θ` exceeds `θ / N` in some window, where its estimate (a Count-Min estimate never undershoots) reached the admission threshold, so the answer is complete. Same `W` rules as P1. | approximate (complete; values overestimate) | supported (Prometheus) |
| — | Plain `count_over_time(m[W])` / `sum_over_time(m[W])` | Not answered from the cache; the engine evaluates them exactly. | exact | removed from the cache |

Every pattern additionally requires:

- the range `W` to be a whole number of tumbling windows, and the evaluation
  timestamp to be on the window grid, so the range is exactly a run of whole
  windows;
- the query range to be covered by retained windows;
- no `offset`, `@`, or anchored/smoothed selector;
- `k`, where the pattern has one, to be a literal.

Anything else — `rate`, `avg/min/max_over_time`, `quantile_over_time`,
`bottomk`, a pre-grouped `topk by (l) (k, x)`, a `topk` over a rollup the
shared sketch did not accumulate — is evaluated exactly by the engine.

> **Tumbling vs. sliding.** Range vectors slide; tumbling windows are fixed
> `(k·W, (k+1)·W]` buckets, left-open like a PromQL range
> `(t-W, t]`, so a sample stamped exactly on a boundary belongs to the window
> ending there. When `t` is on the window grid and `W` is a whole number of
> windows, the range is exactly a run of whole windows and the cache answers
> over exactly the engine's samples (with the sketch's own error). A range off
> the grid would take in samples of the windows it straddles that lie outside
> it, so the cache declines it and the engine evaluates it exactly. A range
> query is answered from the cache only when every step is on the grid.

## How `topk(k, sum by (G) (…))` is sketched

All series of a metric share one sketch per window, whose **keys are group
signatures** and whose inserted value is the sample value:

```
sum_over_time(m[W])   for group g   ->   estimate(key(g))   delta = value
count_over_time(m[W]) for group g   ->   estimate(key(g))   delta = 1
```

A sketch accumulates exactly one thing, chosen by the delta it is fed, so
`topk.rollup` names what the shared sketches accumulate, and a `topk` over the
other rollup is evaluated by the engine. Building both up front would cost a
second sketch, heap, hash and unseen-error probe on every sample.

### Choosing the key

`topk.group_by` names, per metric, the labels the key is built from:

```yaml
topk:
  group_by:
    network_bytes_total: [src_ip]
```

With `[src_ip]`, every sample's key is just `{src_ip="…"}`, so
`sum by (src_ip)` is **one probe per group** and its error is the bare
Count-Min bound `eps · ‖a‖₁`.

A metric left out of the map is keyed by **full series identity**. That key
serves any `by`/`without` clause and the unaggregated form (P3), but a group of
`m` series then sums `m` estimates, so their errors add: `m · eps · ‖a‖₁`.

A query is answerable from a configured key only when every label it needs —
its `by` labels *and* its matcher labels — is part of that key. With
`group_by: {m: [path]}`:

| query | answered from the sketch? |
|---|---|
| `topk(5, sum by (path) (sum_over_time(m[24h])))` | ✅ one probe per group |
| `topk(5, sum by (path) (sum_over_time(m{job="api"}[24h])))` | ✅ only if `job` is in the key too |
| `topk(5, sum by (instance) (sum_over_time(m[24h])))` | ❌ `instance` not in the key |
| `topk(5, sum without (path) (sum_over_time(m[24h])))` | ❌ needs the full label set |

### Candidate keys: registry or heavy-hitters heap

A Count-Min sketch answers point queries but cannot enumerate its keys, so a
`topk` needs a candidate set:

- **Registry** (default): each window remembers every key it has seen, and
  a query's candidates are the keys of the windows it covers. Exact
  candidate set. Each key is stored once per metric while any retained
  window holds it, and each window adds a pointer per key it saw, so keys
  that recur in every window cost about the same as keys seen once; a key
  is dropped when the last retained window holding it is evicted.
- **Heavy-hitters heap** (`topk.heavy_hitters: N`): each window keeps a bounded
  min-heap of its top `N` keys, updated on insert from the sketch estimate.
  `O(N)` per window regardless of cardinality.

A heap only ever holds each window's heaviest keys, so it answers only a query
that ranks exactly those keys. The cache declines (and the engine evaluates)
when the `by` labels are coarser than the key (a heavy group of many medium
keys could have every key evicted), when a matcher filters the series set,
when the range spans more than one tumbling window, or when `k > N`.

### Error

Count-Min never undershoots for non-negative samples: every estimate is an
upper bound, and only groups closer together than `m · eps · ‖a‖₁` may swap
places. `‖a‖₁` is the mass of **all** series of the metric, including ones a
matcher filtered out, because they all collide into the same cells.

### Ingest ordering

Each metric's shared sketch keeps one tumbling-window cursor for the whole
metric. A sample older than the cursor's window is dropped (late drop), so
writes must arrive roughly in time order across series.

## Single-key queries (P5)

```promql
sum by (src_ip) (sum_over_time(network_flow_bytes_observed{src_ip="10.0.0.1"}[10m]))
```

How many bytes one source sent: the series it selects are exactly the ones
folded into one key of the metric's shared sketch, so the answer is that key's
Count-Min estimate, merged over the windows `W` covers, returned as one series.
With `group_by: {m: [K…]}` the cache answers `sum by (B…) (F(m{…}[W]))` when:

- `F` is the configured `topk.rollup` (`sum_over_time` or `count_over_time`);
- every key label in `K` has exactly one equality matcher with a non-empty
  value, and there is no other matcher (besides the metric name), so the
  selected series are exactly one key's;
- every `by` label is a key label (`B ⊆ K`, possibly empty: `sum (…)`), so the
  matchers fix the one output series' labels: `{B="v"…}`;
- `W` is a whole number of windows covered by retained windows, the
  evaluation timestamp is on the window grid, and there is no `offset`, `@`
  or subquery.

Anything else — a regex or `!=` matcher, a matcher on a non-key label, a `by`
label outside the key, `sum without`, a metric with no `group_by` entry — is
evaluated by the engine. The error is the bare Count-Min bound
`eps · ‖a‖₁` of one probe.

**A key the queried windows never inserted.** The engine returns no series
for it.

- With a key registry (the default), each window knows every key it
  inserted, so a key no queried window inserted gets the same empty answer,
  including a key seen only in other windows.
- With a heavy-hitters heap (`topk.heavy_hitters > 0`), every sample still
  updates the sketch, so its estimate of any key is valid; but the heap holds
  only each window's top keys and cannot tell an evicted key from a
  never-seen one. The cache answers a key that is in a covered window's heap
  and declines any other, which the engine evaluates. Heavy keys, the
  expensive ones to scan, are the ones answered.

## `topk_over_time(k, m[W])`

Per series, the **k sample values that occur most often** in the range — the
heavy hitters of the series' value distribution:

```promql
topk_over_time(5, demo_requests[1m])
```

```
{__name__="demo_requests", job="demo", value="0", rank="1"}  =>  268
{__name__="demo_requests", job="demo", value="1", rank="2"}  =>   64
{__name__="demo_requests", job="demo", value="2", rank="3"}  =>   59
```

A series' `k` results are distinguished by the `value` and `rank` labels; the
sample is how many times that value occurred. PromQL does not define this
function, so `prometheus-patch/promql/parser` registers it.

| `topk_over_time.heavy_hitters` | how it is answered | cost |
|---|---|---|
| `0` (default) | not from the cache: the engine evaluates it exactly from raw samples | none (no per-series sketch is built) |
| `N > 0` | the per-series sketch plus a bounded top-`N` heap; `k ≤ N` and `W` equal to one window | `O(N)` per window, plus the sketch |

## Unseen error (no ground truth needed)

The self-mending sketch continuously estimates its own **unseen error** — the
error contributed by keys it has not observed — without computing the true
answer. `sketchcache` computes it for every sketch answer (`TopKStats.Unseen`, also
returned by `Cache.Point`, and `TopKOverTimeStats.Unseen`) and the width controller uses it to resize the
next window toward `target_error`.

A query answered from the cache (P1–P5) reports this estimate in its HTTP
response, so a caller can read it without ground truth and compare it with
the true error. The numbers are the worst case over every step of the query
(and, for `topk_over_time`, every series):

| field | meaning |
|---|---|
| layer | the sketch layer that answered: `topk` (P1–P3, and the P5 point sum, which reads the same shared sketch), `threshold` (P6, same sketch) or `topk_over_time` (P4) |
| unseen error | the measured unseen error (`Unseen`); always 0 for a `sketch: cms` layer, which does not measure it |
| epsilon | the theoretical relative error factor (`Epsilon`) |
| error envelope | the absolute overshoot bound of a returned value, `Epsilon × ‖a‖₁` per sketch key: for `topk`, `TopKStats.Envelope` of the widest returned group (a group summing `n` series-keyed estimates can overshoot by `n × Epsilon × ‖a‖₁`); for a P5 point sum, `TopKStats.Envelope` of its one key; for `topk_over_time`, `TopKOverTimeStats.Envelope` |
| late samples dropped | `topk` only: the bucket's lifetime count of late samples that never reached the sketch (`DroppedLate`); non-zero means estimates may undershoot. The `topk_over_time` layer does not count them, so the field is absent there. |

**Prometheus** adds one info annotation, in the response's `infos` array:

```
PromQL info: answered from sketch cache (layer=topk unseen_error=0 epsilon=0.0053091441962090724 error_envelope=5.048996130594828 late_samples_dropped=0)
PromQL info: answered from sketch cache (layer=topk_over_time unseen_error=0 epsilon=0.04247315356967258 error_envelope=0.2548389214180355)
```

Numbers use Go's `strconv.FormatFloat(f, 'g', -1, 64)`. Each part of a query
answered from the cache adds its own info (identical ones are merged); a
query the cache declined carries none. The negative-sample warnings are
unchanged.

## Configuration

`sketchcache.FileConfig` (`sketchcache/config.go`). Each sketch layer is built
only when configured, so a sample pays only for the layers a deployment
queries: the shared `topk` sketches unless `topk.disabled`, and the per-series
`topk_over_time` sketches only when `topk_over_time.heavy_hitters > 0`.

```yaml
# sketch-cache.yaml
window: 5m             # tumbling-window length
retain: 12             # closed windows kept queryable
row: 5                 # sketch hash rows (row..adapt size the per-series sketches)
init_col: 256          # initial sketch width
target_error: 1.0      # target weighted unseen error for the width controller
adapt: target          # or proportional
topk:
  disabled: false      # true turns the shared sketches off
  rollup: sum_over_time   # or count_over_time
  group_by:
    http_requests_total: [path]
  heavy_hitters: 0     # >0: heavy-hitters heap instead of a key registry
  sketch: self_mending # or cms: plain Count-Min fixed at topk.init_col (default 1024)
  controller: default  # or aligned_ewma (self_mending only)
topk_over_time:
  heavy_hitters: 0     # >0: build per-series sketches + top-N heap; 0: engine evaluates exactly
  sketch: self_mending # or cms: plain Count-Min fixed at the top-level init_col
```

`sketch` picks each layer's sketch independently. `cms` keeps that layer's
width at its init_col in every window and ignores `target_error`, `adapt` and
the layer's `min_col`/`max_col`; windows, retention, late drops, candidate keys
and the query paths are unchanged, so a `cms` arm differs from a
`self_mending` arm only in the sketch. An init_col above 4096 is rejected. A fixed CMS
reports no unseen error: `Unseen` is 0 and the stats' `Sketch` field is `cms`,
while `Epsilon` and the envelope still come from the fixed width.

`topk.controller` picks the shared self-mending sketches' width controller:

- `default`: the next window's width doubles when the closed window's
  weighted EWMA unseen error is above `target_error` and halves below half
  of it.
- `aligned_ewma`: self-mending's aligned EWMA controller. Windows use the
  aligned hashing scheme: row widths are min_col/2 x 2^k per sub-sketch, and
  the layout grows one doubled row at a time. The next layout is sized from
  the closed window's scaled EWMA unseen error, in sample units like
  `target_error`:
  - above the target, it grows to about error/target times the counters in
    one window;
  - between 0.8 x target and the target, it holds;
  - below 0.8 x target, it shrinks by at most 40% of the counters (50%
    below a quarter of the target), and by one row step while the error is
    at least half the target.

  `init_col` must be min_col x 2^k.

In the aligned layout rows differ in width. `TopKStats.Cells` (with `Row`)
gives a window's exact counters, and the memory gauges count those counters.

### Memory gauges

Both patched engines export the cache's own memory on `/metrics`, per layer
and metric, read at scrape time (`Cache.MemoryUsage`):

- `sketchcache_sketch_bytes{layer, metric}`: the Count-Min counters of the
  retained windows, 8 bytes each. It follows the adapted width (in the
  aligned layout, the exact mixed-row counter count), or stays constant per
  window for a `sketch: cms` layer or a fixed width.
- `sketchcache_bookkeeping_bytes{layer, metric}`: an estimate of what the
  candidate keys cost (key registry with its free-id list, per-window key
  lists and P5's per-window key-id bitsets, or the heavy-hitters heaps).
- `sketchcache_windows{layer, metric}`: retained windows, the open one
  included.

Only the shared `topk` layer is reported; self-mending does not expose the
per-series `topk_over_time` sketches' sizes.

## Building and running

From this directory, check out the submodule and stage the overlay:

```bash
git submodule update --init
./restore_prometheus_patches.sh
```

```bash
(cd prometheus && go build ./cmd/prometheus)
./prometheus/prometheus --sketch-cache.config-file=sketch-cache.yaml ...
```

`backup_prometheus_patches.sh` copies edited submodule files back into the
overlay directory.

## Repository layout

```
sketchcache/            # engine-independent sketch cache (wraps self-mending)
prometheus-patch/       # overlay onto ./prometheus: read hooks, append mirror, flag
eval/                   # evaluation harnesses and results (see eval/README.md)
```

## Evaluation

See [`eval/README.md`](eval/README.md): the Figure 1 accuracy–memory harness,
the Figure 2 multi-window query-latency harness, and the MAWI anomaly-detection
workload.

## Roadmap

- `bottomk` (needs a lower bound; Count-Min's error is one-sided the wrong way).

## License

MIT — see [LICENSE](../LICENSE).
