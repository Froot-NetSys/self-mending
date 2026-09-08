# IMC21 batch error-estimation baseline

This package implements Algorithm 1 for Count-Min Sketch from:

> Peiqing Chen, Yuhan Wu, Tong Yang, Junchen Jiang, Zaoxing Liu.
> **Precise Error Estimation for Sketch-based Flow Measurement.** IMC 2021.
> <https://doi.org/10.1145/3487552.3487856>

For a sketch with `r` rows and `w` columns and requested confidence
`1-delta`, the estimator computes `p = delta^(1/r)` and returns the
`ceil(w*p)`-th largest value in one counter row. `BatchErrorBound` first sums
corresponding counters from compatible fixed-size window sketches, so it
estimates the error of the same merged range that `BatchEstimate` queries.

The estimator runs after ingestion and scans/sorts a complete row. It is a
posterior, workload-aware error bound, not a resizing controller and not an
insertion-time accuracy signal.

```go
bound, err := imc21.BatchErrorBound(windows, 0.05)
// bound has confidence 95%.
```
