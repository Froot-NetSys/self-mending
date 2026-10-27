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
