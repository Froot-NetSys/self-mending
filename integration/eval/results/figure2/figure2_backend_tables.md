# Figure 2d -- the fallback path, summary tables

Every (backend, windows, keys) point from `figure2_backends.csv`, in full (not averaged -- each row is already a 10-repetition reduction).

**These are wall-clock system numbers, not algorithm costs.** Each one includes the TCP and HTTP round trip, JSON serialisation on both sides, and the backend's own query execution against its own storage engine, measured through `internal/fallback` -- the same forwarder `smi` uses when its warm tier cannot answer a query in process. The in-process columns do no I/O at all. The ratio between them is the value of answering in the warm tier, **not** evidence that self-mending's algorithm beats Prometheus's.

There is no `width_diff` column, deliberately: sketch width has no analog in how a real TSDB answers a query. See `eval/query/backend`'s package doc.

## Per-backend measurements

| backend | windows | keys | min_total_ns | min (ms) | mean_total_ns | max_total_ns | series matched | range (s) | checksum |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| prometheus | 1 | 1 | 1637157 | 1.637 | 2654818 | 4265924 | 1 | 40 | 623 |
| prometheus | 1 | 64 | 5432163 | 5.432 | 6615503 | 8173991 | 64 | 40 | 2566 |
| prometheus | 1 | 512 | 13226029 | 13.226 | 17688547 | 22779306 | 389 | 40 | 3370 |
| prometheus | 4 | 1 | 1608110 | 1.608 | 3244539 | 5053136 | 1 | 160 | 2558 |
| prometheus | 4 | 64 | 11287565 | 11.288 | 12132480 | 13659625 | 64 | 160 | 10271 |
| prometheus | 4 | 512 | 28683878 | 28.684 | 31724998 | 35465484 | 506 | 160 | 13423 |
| prometheus | 16 | 1 | 8354049 | 8.354 | 9857507 | 12661787 | 1 | 640 | 10268 |
| prometheus | 16 | 64 | 31771910 | 31.772 | 33322304 | 36259763 | 64 | 640 | 40852 |
| prometheus | 16 | 512 | 60899915 | 60.900 | 62118582 | 64759049 | 512 | 640 | 53692 |
| victoriametrics | 1 | 1 | 384330 | 0.384 | 2200898 | 7763358 | 1 | 40 | 623 |
| victoriametrics | 1 | 64 | 1995863 | 1.996 | 4367959 | 11734990 | 64 | 40 | 2566 |
| victoriametrics | 1 | 512 | 15151362 | 15.151 | 21176884 | 25334178 | 389 | 40 | 3370 |
| victoriametrics | 4 | 1 | 275812 | 0.276 | 490046 | 1074161 | 1 | 160 | 2558 |
| victoriametrics | 4 | 64 | 4238603 | 4.239 | 6926245 | 12359388 | 64 | 160 | 10271 |
| victoriametrics | 4 | 512 | 12880811 | 12.881 | 20095092 | 24908457 | 506 | 160 | 13423 |
| victoriametrics | 16 | 1 | 815376 | 0.815 | 1081220 | 3000848 | 1 | 640 | 10268 |
| victoriametrics | 16 | 64 | 3671458 | 3.671 | 4850075 | 6796621 | 64 | 640 | 40852 |
| victoriametrics | 16 | 512 | 19394676 | 19.395 | 23061019 | 31184635 | 512 | 640 | 53692 |

## In-process warm tier vs. HTTP fallback

`smi in-process best` is the fastest of the four in-process baselines at that point (`width_diff = 0`), taken straight from `figure2.csv` -- the same `min_total_ns` fig2a and fig2b plot. The ratio columns are how much wall clock a fallback costs over answering in the warm tier, at the same query.

| windows | keys | smi in-process best | (which baseline) | prometheus | victoriametrics | prom / smi | vm / smi |
|---:|---:|---:|---|---:|---:|---:|---:|
| 1 | 1 | 273 ns (0.000273 ms) | range-estimate | 1.637 ms | 0.384 ms | 5997x | 1408x |
| 1 | 64 | 11612 ns (0.01161 ms) | range-estimate | 5.432 ms | 1.996 ms | 468x | 172x |
| 1 | 512 | 88417 ns (0.08842 ms) | range-estimate | 13.226 ms | 15.151 ms | 150x | 171x |
| 4 | 1 | 583 ns (0.000583 ms) | range-estimate | 1.608 ms | 0.276 ms | 2758x | 473x |
| 4 | 64 | 34933 ns (0.03493 ms) | range-estimate | 11.288 ms | 4.239 ms | 323x | 121x |
| 4 | 512 | 119804 ns (0.1198 ms) | virtual-expansion | 28.684 ms | 12.881 ms | 239x | 108x |
| 16 | 1 | 2005 ns (0.002005 ms) | range-estimate | 8.354 ms | 0.815 ms | 4167x | 407x |
| 16 | 64 | 126085 ns (0.1261 ms) | range-estimate | 31.772 ms | 3.671 ms | 252x | 29x |
| 16 | 512 | 187980 ns (0.188 ms) | virtual-expansion | 60.900 ms | 19.395 ms | 324x | 103x |

## Checksum cross-check: exact counts vs. the sketch's upper bound

The backends' `count_over_time` is the **exact** number of stored samples; a Count-Min sketch returns an **upper bound** on it. So these two columns must never be equal by construction, and the sketch column must never fall below the exact one. That both backends independently return the identical exact count, and that the sketch upper-bounds it at every point, is what verifies both halves of Figure 2 ingested the same synthetic draws.

| windows | keys | exact (prometheus) | exact (victoriametrics) | sketch upper bound | overestimate |
|---:|---:|---:|---:|---:|---:|
| 1 | 1 | 623 | 623 | 625 | +0.3% |
| 1 | 64 | 2566 | 2566 | 2629 | +2.5% |
| 1 | 512 | 3370 | 3370 | 3752 | +11.3% |
| 4 | 1 | 2558 | 2558 | 2567 | +0.4% |
| 4 | 64 | 10271 | 10271 | 10573 | +2.9% |
| 4 | 512 | 13423 | 13423 | 15652 | +16.6% |
| 16 | 1 | 10268 | 10268 | 10299 | +0.3% |
| 16 | 64 | 40852 | 40852 | 42223 | +3.4% |
| 16 | 512 | 53692 | 53692 | 63529 | +18.3% |
