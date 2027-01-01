#!/bin/bash
# make_all.sh [PYTHON] : regenerate every figure and table of this directory from data/.
#   figures/new-fine-controller/T{1..5}/e2e_{overtime,tradeoff,latency,ingest}.{pdf,png} and T3/e2e_error_vs_windows,
#   results/choice-{new-fine,old-fine}-{ds}.md (median-of-5 selection),
#   results/controller-compare-fine.md (old vs new controller), results/oracle.md (per-window oracle),
#   results/controller-ablation.md (controller ablation)
set -eu
PY=${1:-python3}
cd "$(dirname "$0")"
for t in 1 2 3 4 5; do "$PY" plot_e2e.py --t $t; done
"$PY" plot_e2e.py --t 3 --figs error_vs_windows   # T = 3% only: every dataset's pick there has floor 0 (tradeoff rows)
for c in new-fine old-fine; do "$PY" select_median.py --ctrl $c; done
"$PY" compare.py > ../results/controller-compare-fine.md
"$PY" oracle.py > ../results/oracle.md
"$PY" controller_ablation.py
echo "wrote ../results/{controller-compare-fine,oracle,controller-ablation}.md"
