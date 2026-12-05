# Window adaptation: selected experiments

The two opt-in tests in `tests/window_adaptation_comparison_test.go` compare
self-mending, SCREAM, and fixed CMS. Their recorded parameters and results are
in `figures/selected_experiments.json`. Earlier dataset searches and target
sweep runners are not part of this evaluation.

| Parameter | Zipf | MAWI |
| --- | --- | --- |
| Stream | Exponents 2.0, 1.2, 2.0; 16 windows per phase | Continuous segment of the January 1, 2020 samplepoint-F trace |
| Keys | Support 7,000,000 | Packet 5-tuples, original order |
| Insertions per window | 100,000 | 50,000 |
| Windows | 48 for each of seeds 73, 74, 75 | 222 from one packet stream |
| Heavy-hitter count threshold | Strictly greater than 250 | Strictly greater than 20 |
| Self-mending relative-error target | 0.0005 | 0.00008 |
| Fixed CMS | Five rows of 279 counters (1,395 total) | Five rows of 2,130 counters (10,650 total) |

Both adaptive methods start with 5,120 counters and use between 640 and 20,480.
Self-mending uses four cyclic sub-sketches, each with five rows. SCREAM uses five
rows, minimum width 128, precision thresholds 0.80/0.95, and initial resize step
205. The sketch hash seed is `0x10E568975F7EC963`; the splitting seed is
`0xABCDEF`. Self-mending targets were selected through preliminary workload
sweeps. Each fixed CMS matches self-mending's observed mean counter allocation,
rounded to a multiple of five.

Each window starts empty; the completed window determines the next allocation.
Keys become reporting candidates when their own updates raise the estimate
above the threshold, then are checked again at window end. Actual precision is
TP/(TP+FP); a successful window has a nonempty report and precision at least
0.80. Means give each window observation equal weight. Storage entries count
CMS counters plus SCREAM's internal candidate-key records, one entry each;
this is a storage proxy, not a byte count. External reporting and truth maps
are excluded. All selected observations have defined precision and recall.

## Rerun the experiments

Use Go 1.25 or later. Run these PowerShell 7 commands from the repository root:

```powershell
$env:RUN_ZIPF_HH_PRECISION_COMPARE = '1'
go test ./tests -run '^TestZipfHHPrecisionComparison$' -count=1 -v -timeout 10m |
    Tee-Object -FilePath figures/zipf_2p0_1p2_2p0_16_windows_min128_hh_precision_fixed1395_results.txt
Remove-Item Env:RUN_ZIPF_HH_PRECISION_COMPARE

$env:RUN_MAWI_HH_PRECISION_COMPARE = '1'
go test ./tests -run '^TestMawiHHPrecisionComparison$' -count=1 -v -timeout 10m |
    Tee-Object -FilePath figures/mawi20200101_centered11p1m_n50k_hh20_fixed10650_results.txt
Remove-Item Env:RUN_MAWI_HH_PRECISION_COMPARE
```

The MAWI test defaults to
`tmp/mawi-search/mawi-20200101-centered11p1m-keys.txt`. Override it with
`HH_PRECISION_TRACE_KEYS`; an override may be absolute or relative to the
repository root. The test requires exactly 11,100,000 available nonempty keys
and processes only that prefix. No other experiment parameters are overridden
through environment variables.

## Prepare the MAWI input

The packet data is not committed. Download the January 1, 2020 samplepoint-F
capture from [MAWI](https://mawi.nezu.wide.ad.jp/mawi/samplepoint-F/2020/202001011400.html).
The selected input is extracted-key interval `[14,500,000, 25,600,000)`, with
zero-based offsets and the end excluded. Filtering skips packets without a
complete extractable transport 5-tuple; the remaining keys keep packet order.
There is no splicing, resampling, or duplication.

For a local copy named `202001011400.pcap.gz`:

```powershell
New-Item -ItemType Directory -Force tmp/mawi-search | Out-Null
go run ./utils -in 202001011400.pcap.gz -out tmp/mawi-search/prefix-25p6m.keys.txt -fields five_tuple -limit 25600000
```

Copy lines with zero-based indices 14,500,000 through 25,599,999 into the
selected key file, using UTF-8 without a BOM and LF line endings. This Python
snippet streams the prefix without loading it into memory:

```python
from itertools import islice

with open('tmp/mawi-search/prefix-25p6m.keys.txt', encoding='utf-8') as source:
    with open('tmp/mawi-search/mawi-20200101-centered11p1m-keys.txt',
              'w', encoding='utf-8', newline='\n') as selected:
        selected.writelines(islice(source, 14_500_000, 25_600_000))
```

Check the selected file with `Get-FileHash -Algorithm SHA256`. Expected SHA-256:

```text
4e2b7166cc2b9b826d44c583507c71f0ec65bd4cae37d43c1c2e971c21aea8a5
```

The prefix file and raw capture can be removed after the checksum matches.
The timestamp filter is optional and is not used to select this interval;
`-after` is inclusive and preserves the capture's microsecond or nanosecond
timestamp resolution.

## Regenerate figures from the included logs

No packet data or experiment rerun is needed to plot the recorded results.
Install Python 3.10 or later and ReportLab:

```powershell
python -m pip install -r figures/requirements.txt
python figures/plot_window_adaptation.py --log figures/zipf_2p0_1p2_2p0_16_windows_min128_hh_precision_fixed1395_results.txt
python figures/plot_window_adaptation.py --log figures/mawi20200101_centered11p1m_n50k_hh20_fixed10650_results.txt --stream-label 'MAWI 5-tuple'
```

The script validates per-window precision, recall, storage totals, and summaries
before writing PDFs under `output/pdf/`. With Poppler on `PATH`, render PNGs:

```powershell
$zipfPlot = 'output/pdf/zipf_2p0_1p2_2p0_16_windows_hh_precision_self_target_0p0005_min128_fixed1395'
$mawiPlot = 'output/pdf/mawi_20200101_centered11p1m_hh20_self_target_0p00008_min128_fixed10650'
pdftoppm -png -singlefile -r 240 ($zipfPlot + '.pdf') $zipfPlot
pdftoppm -png -singlefile -r 240 ($mawiPlot + '.pdf') $mawiPlot
```

Generated PDFs and PNGs are ignored and are not part of the branch.

## Self-mending versus fixed CMS: controller-matched relative error

`TestZipfWindowErrorComparison` and `TestMawiWindowErrorComparison` reuse the
selected streams, windows, seeds, targets, and counter limits. Both use the
existing relative unseen-error controller: target 0.0005 for Zipf and 0.00008
for MAWI. No EWMA or conversion of the target to count units is used.

The primary evaluation measures the ground-truth counterpart of this signal.
Let `key_t` be the key of insertion `t` within a window. Immediately after that
insertion, let `estimate_t(key_t)` be its estimate and `count_t(key_t)` its exact
prefix frequency. The test accumulates the actual relative errors and reports
their average at window end:

```text
R = (1/N) * sum_t(abs(estimate_t(key_t) - count_t(key_t)) / t)
```

Each insertion contributes once, including repeated occurrences of a key.
Normalization uses the prefix insertion count `t`, exactly as for the
controller's unseen-error samples. Weighting per-sub-sketch actual averages
by their insertion fractions gives this same global average. Thus the
controller's signal estimates the statistic used for evaluation; it need not
equal its ground truth. This reuses the actual-error accumulator from the
self-measurement accuracy tests. It is not conventional per-key relative
error divided by true frequency, and cannot be recovered by querying only
the finished sketch.

The secondary top-20 view selects the twenty keys with the highest exact
window frequencies, breaking ties lexicographically. It averages the same
recorded `error_t / t` observations over insertions of those keys only. The
normalization `t` still counts every insertion in the window; the outer
average counts only occurrences of selected keys. It is a conditional view,
not an objective separately controlled by the controller. The all-insertion
and top-20 views use the same sketches and allocation. Exact frequencies and
per-key error accumulators belong to the external evaluator and never feed
the controller or count toward either method's storage.

A window meets the target when `R <= 1.05 * target`. Results include mean error,
mean absolute distance from the target, target adherence, and mean counters,
with equal weight per window observation. The fixed CMS has 1,395 counters for
Zipf and 10,650 for MAWI, matching self-mending's observed mean rounded to the
nearest multiple of five. Each run verifies the match.

| Dataset / view | Self-mending within target | Fixed CMS within target | Mean counters, self / fixed |
| --- | --- | --- | --- |
| Zipf, all insertions | 141/144 | 96/144 | 1,395.6 / 1,395 |
| Zipf, top-20 occurrences | 141/144 | 96/144 | 1,395.6 / 1,395 |
| MAWI, all insertions | 181/222 | 151/222 | 10,650.5 / 10,650 |
| MAWI, top-20 occurrences | 171/222 | 150/222 | 10,650.5 / 10,650 |

```powershell
$env:RUN_WINDOW_ERROR_COMPARE = '1'
go test ./tests -run '^TestZipfWindowErrorComparison$' -count=1 -v -timeout 10m |
    Tee-Object -FilePath figures/zipf_window_error_results.txt
go test ./tests -run '^TestMawiWindowErrorComparison$' -count=1 -v -timeout 10m |
    Tee-Object -FilePath figures/mawi_window_error_results.txt
Remove-Item Env:RUN_WINDOW_ERROR_COMPARE
```

The same MAWI input path and `HH_PRECISION_TRACE_KEYS` override apply. The two
result logs include both query groups. Their overall summaries are recorded
under `window_error_evaluation` in `figures/selected_experiments.json`, with
`results` for all insertions and `heavy_results` for top-20 occurrences. This key
selection does not change the frequency thresholds in the separate SCREAM
precision experiments.

Generate the combined figures using the existing ReportLab dependency:

```powershell
python figures/plot_window_error.py --log figures/zipf_window_error_results.txt
python figures/plot_window_error.py --log figures/mawi_window_error_results.txt
```

The PDFs under `output/pdf/` use the same palette, fonts, column width, phase
shading, and lower memory panel as the SCREAM figures. Color identifies the
method; solid lines identify all insertions, and dashed lines with open markers
identify occurrences of the top twenty keys. Memory is shared by both views
because evaluation does not affect allocation. The lower panel reports that shared counter budget
and separate adherence counts for both groups.
Zipf curves average the three seeds at each window position; adherence counts
refer to all 144 individual seed-window observations. MAWI has 222 observations.
Render PNGs with the same `pdftoppm` command shown above, using the generated
PDF's filename as the output stem.

### Superseded final-query exploration

Earlier versions queried the finished sketch once per distinct key and divided
the mean error by the final window length. That is a different statistic from
the relative controller's historical, insertion-weighted signal. The previous
MAWI feedback sweep is retained under `superseded_final_query_sensitivity` in
the manifest, explicitly marked as using that old metric. Its results and EWMA
selection are not used in the corrected experiments or figures. The separate
SCREAM precision comparison is unchanged.
