# Method evaluation

Reproduce from the repository root:

```bash
RUN_METHOD_EVAL=1 EVAL_N=1000000 EVAL_SUPPORT=1000000 EVAL_ZIPF_S=1.5 EVAL_COLUMNS=512,1024,2048,4096 EVAL_OUTPUT_DIR=docs/evaluation go test -run '^TestMethodEvaluation$' -v -count=1
```

The workload is a deterministic Zipf stream (seed 645235432), with four sub-sketches and identical hash/split seeds. Heap values are average live-heap deltas over 32 simultaneously live sketches after two garbage collections. They are useful for relative comparison and can vary by Go version and host.

![Accuracy versus memory](accuracy-memory.svg)

![Unseen-error calibration](unseen-error.svg)

Raw data: [results.csv](results.csv).

The sub-sketch methods have the same point-estimate accuracy at a fixed total column count because probing changes only the error signal, not the routed update. `scaled-cyclic` likewise has the same point-estimate path as `cyclic-next`; it differs only in unseen-error aggregation. In this run, the closest multiplicative unseen-error calibration was `scaled-cyclic` at 512 columns (estimate/actual 1.0103).
