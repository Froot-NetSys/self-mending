#!/usr/bin/env python3
"""Merge per-host live e2e.csv files and write summary.md.
usage: TREL=0.03 live_summary.py OUT_DIR HOSTS_TXT e2e.csv...   (HOSTS_TXT: lines 'arm host')"""
import csv, math, os, sys, statistics as st, collections
TREL = float(os.environ.get("TREL", "0.03"))
out_dir, hosts_txt, paths = sys.argv[1], sys.argv[2], sys.argv[3:]
rows, hdr = [], None
for p in paths:
    with open(p) as fh:
        r = csv.DictReader(fh)
        if hdr is None: hdr = r.fieldnames
        assert r.fieldnames == hdr, p
        rows += list(r)
with open(f"{out_dir}/e2e.csv", "w") as o:
    w = csv.DictWriter(o, fieldnames=hdr); w.writeheader(); w.writerows(rows)
# true-key mean relative error per query (the calibration's metric): mean over the oracle's heavy keys of
# |estimate - true| / true, from answers.jsonl next to each e2e.csv; queries without a true heavy key are skipped.
import json, os
oracle, ans = {}, {}
for p in paths:
    a = os.path.join(os.path.dirname(p), "answers.jsonl")
    if not os.path.exists(a) and os.path.exists(a + ".gz"): a += ".gz"  # controller-t45 copy: read gzipped answers too
    if not os.path.exists(a): continue
    import gzip
    for l in (gzip.open(a, "rt") if a.endswith(".gz") else open(a)):
        d = json.loads(l); k = (d["range"], d["eval"])
        if d["arm"] == "oracle": oracle[k] = {e["key"]: e["value"] for e in d["topk"]}
        else: ans[(d["arm"],) + k] = {e["key"]: e["value"] for e in d["topk"]}
def truekey(arm, W, ev):
    o = oracle.get((W, ev)); a = ans.get((arm, W, ev))
    if not o or a is None: return math.nan
    v = [abs(a[k] - t) / t for k, t in o.items() if k in a and t > 0]
    return st.mean(v) if v else math.nan
hosts = dict(l.split() for l in open(hosts_txt) if l.strip())
f = lambda x: float(x) if x not in ("", "+Inf", "NaN", "-Inf") else math.nan
q = lambda v, p: sorted(v)[min(len(v) - 1, int(math.ceil(p * len(v))) - 1)] if v else math.nan
fin = lambda v: [x for x in v if not math.isnan(x)]
arms = list(dict.fromkeys(r["arm"] for r in rows))
g = collections.defaultdict(list)
for r in rows: g[(r["arm"], r["range"])].append(r)
md = ["True-key rel. error = per query, mean over the oracle heavy keys of |estimate - true| / true (the calibration metric; from answers.jsonl). The e2e.csv column vs_oracle_mean_rel_error also averages over false positives, whose tiny true values make it huge; only its median is shown.", "", "| arm | config | host | preload samples/s |", "|---|---|---|---|"]
for a in arms:
    r0 = g[(a, next(r["range"] for r in rows if r["arm"] == a))][0]
    cfg = r0["init_col"] if "cms" in a else f"{r0['controller']}" + (f":min={r0['controller_min_cols']}" if r0['controller_min_cols'] not in ("", "0") else "") + f"@{r0['target_error']}"
    md.append(f"| {a} | {'' if a == 'exact' else cfg} | {hosts.get(a, '?')} | {f(r0['preload_samples_per_second']):,.0f} |")
md += ["", "| arm | W | queries | B/window | mean overestimate (B) | true-key rel. error mean / p95 | queries with true-key error > T | median rel. error, returned keys | precision | recall | FP/query | true HH/query | from cache | p50 ms | p99 ms |",
       "|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|"]
stats = {}
for W in ("1m0s", "5m0s", "10m0s", "30m0s"):
    for a in arms:
        rs = [r for r in g[(a, W)] if r["query_eval_time"]]
        if a == "exact" or not rs: continue
        tk = fin([truekey(a, W, r["query_trace_time"]) for r in rs])
        rel = fin([f(r["vs_oracle_mean_rel_error"]) for r in rs])
        s = dict(n=len(rs), b=st.mean(fin([f(r["window_sketch_bytes"]) for r in rs])), e=st.mean(fin([f(r["vs_oracle_mean_signed_error_bytes"]) for r in rs])),
                 rel=st.median(rel), rel95=q(rel, .95), over=sum(x > TREL for x in tk), nrel=len(tk), tk=st.mean(tk) if tk else math.nan, tk95=q(tk, .95), prec=st.mean(fin([f(r["vs_oracle_precision"]) for r in rs])),
                 rec=st.mean(fin([f(r["vs_oracle_recall"]) for r in rs])), fp=st.mean(fin([f(r["false_positives"]) for r in rs])),
                 hh=st.mean(fin([f(r["true_heavy_hitters"]) for r in rs])), cache=sum(r["answer_source"] not in ("", "engine") for r in rs),
                 p50=q(fin([f(r["latency_ns"]) for r in rs]), .5) / 1e6, p99=q(fin([f(r["latency_ns"]) for r in rs]), .99) / 1e6)
        stats[(a, W)] = s
        md.append(f"| {a} | {W.replace('m0s','m')} | {s['n']} | {s['b']:,.0f} | {s['e']:,.0f} | {s['tk']:.4f} / {s['tk95']:.4f} | {s['over']}/{s['nrel']} | {s['rel']:.4g} | {s['prec']:.3f} | {s['rec']:.3f} | {s['fp']:.1f} | {s['hh']:.1f} | {s['cache']} | {s['p50']:.1f} | {s['p99']:.1f} |")
md += ["", "Ratios vs cms_safe_thr (same W):", "", "| arm | W | memory | mean overestimate | true-key rel. error | precision | p50 latency | p99 latency |", "|---|---|---|---|---|---|---|---|"]
for W in ("1m0s", "5m0s", "10m0s", "30m0s"):
    b = stats.get(("cms_safe_thr", W))
    if not b: continue
    for a in arms:
        s = stats.get((a, W))
        if not s or a == "cms_safe_thr": continue
        md.append(f"| {a} | {W.replace('m0s','m')} | {s['b']/b['b']:.3f} | {s['e']/b['e']:.2f} | {s['tk']/b['tk']:.2f} | {s['prec']/b['prec']:.3f} | {s['p50']/b['p50']:.2f} | {s['p99']/b['p99']:.2f} |")
late = sum(int(f(r["reported_late_samples_dropped"]) or 0) for r in rows if r["reported_late_samples_dropped"] not in ("", "NaN"))
md += ["", f"Late samples dropped (sum of reported values): {late}."]
open(f"{out_dir}/summary.md", "w").write("\n".join(md) + "\n")
print("\n".join(md))
