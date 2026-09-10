# self-mending

## Method evaluation

Run the reproducible accuracy, live-memory, and unseen-error calibration sweep:

```bash
RUN_METHOD_EVAL=1 go test -run '^TestMethodEvaluation$' -v -count=1
```

The workload size, Zipf support/skew, tested column counts, and output directory
can be changed with `EVAL_N`, `EVAL_SUPPORT`, `EVAL_ZIPF_S`, `EVAL_COLUMNS`,
`EVAL_SUBSKETCHES`, and `EVAL_OUTPUT_DIR`. `EVAL_COLUMNS` is the total column
budget across all sub-sketches. The checked-in results and figures are in
[`docs/evaluation`](docs/evaluation/README.md).
