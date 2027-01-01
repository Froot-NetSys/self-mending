"""Reduce the raw e2e / e2e-calibrate outputs to the per-window and per-query aggregates in data/.

The committed data/ directory was written by this script. It keeps only the columns the figures and tables read
(window and query statistics: errors, bytes, widths, latencies, ingest rates). It never copies keys, answers, hashes
or any other per-key content of the traces.

usage: python3 extract.py --runs-dir RUNS [--out DATA_DIR] [--ctrls new-fine,old-fine] [--fixed-live-from new]
  --ctrls: extract only these controllers' replays, tradeoff and live runs; fixed/ and tradeoff/fixed/ are left as they are.
  --fixed-live-from CTRL: a live run directory holding only the CMS-MeND arm takes the fixed arms' rows and summary from
    DATA_DIR/live/CTRL (the fixed widths do not depend on the controller's threshold grid).

RUNS is the directory that holds the raw outputs in the layout below (see README.md, "Regenerating the inputs"):

  fixed/{ds}/calibration.csv              e2e-calibrate rows of the fixed CMS widths (sketch == cms)
  replays/{ctrl}/{ds}/rep-{1..5}/calibration.csv[.gz]
                                          e2e-calibrate -metric replay rows of the CMS-MeND configs, one dir per repeat
  tradeoff/{ds}/ranges.csv                fixed CMS range rows (-ranges 1m,5m,10m,30m), plus excluded.txt (windows to skip)
  tradeoff/{ctrl}/{ds}/ranges.csv[.gz]    CMS-MeND range rows of repeat 1
  ranges/fixed/{ds}/ranges.csv[.gz]       optional: fixed CMS range rows at the selected widths (worst case and first
                                          part of every T), one -metric replay -ranges 1m,5m,10m,30m -reference <widths>
  live/{ctrl}/{ds}/T{n}/e2e.csv           live e2e rows of all arms; summary.md next to it (scripts/live_summary.py output);
                                          the exact arm's preload rate in e2e.csv, summary.md or out.txt

ds is src (DITL heavy senders), tw49 (Twitter cache cluster 49), step (synthetic S1), ramp (synthetic S2);
ctrl is new-fine (aligned_ewma:hold=6:grow=2:jump=4:jumpexp=0.5) or old-fine (aligned_ewma:hold=6:grow=2), both on the
2^(1/8) threshold grid.
A repeat's shards (for example floor 0 and floor 1024) are concatenated into one calibration.csv, and the CMS-MeND tradeoff
shards into one ranges.csv, before extraction.
"""
import argparse, csv, glob, gzip, os, re

DS = ("src", "tw49", "step", "ramp")
CTRL = {"new-fine": ":hold=6:grow=2:jump=4:jumpexp=0.5", "old-fine": ":hold=6:grow=2"}
FIXED_COLS = ["col", "window_end", "first_capture", "excluded", "true_heavy_hitters", "true_key_mean_rel_error",
              "window_sketch_bytes"]
REP_COLS = ["controller", "target_error", "window_end", "excluded", "true_heavy_hitters", "true_key_mean_rel_error",
            "window_sketch_bytes", "total_cols"]
RANGE_COLS = ["arm", "range", "window_end", "true_key_mean_rel_error", "window_sketch_bytes"]
LIVE_ARMS = ("exact", "cms_start_thr", "cms_safe_thr", "self_mending_ewma_thr")
LIVE_COLS = ["arm", "range", "query_trace_time", "query_eval_time", "latency_ns", "window_sketch_bytes",
             "preload_samples_per_second", "controller", "controller_min_cols", "target_error", "init_col"]
SUMMARY_COLS = ["arm", "range", "queries", "bytes_per_window", "true_key_err_mean", "true_key_err_p95", "over_T",
                "scored", "precision", "recall", "p50_ms", "p99_ms", "preload_samples_per_second"]


def read(path):
    return csv.DictReader(gzip.open(path, "rt") if path.endswith(".gz") else open(path))


def first(*paths):
    return next((p for p in paths if os.path.exists(p)), None)


def write(path, cols, rows):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    op = (lambda p: gzip.GzipFile(p, "wb", mtime=0)) if path.endswith(".gz") else (lambda p: open(p, "wb"))
    import io
    with op(path) as raw, io.TextIOWrapper(raw, newline="") as fh:
        w = csv.DictWriter(fh, fieldnames=cols, extrasaction="ignore", lineterminator="\n")
        w.writeheader()
        n = 0
        for r in rows:
            w.writerow(r); n += 1
    print(f"{path}: {n} rows")


def family_ok(arm, suffix):
    """Tradeoff rows the figure shows: fixed CMS, and CMS-MeND EWMA with floor 0 of this controller."""
    if arm.startswith("cms_"):
        return True
    ctl = arm[len("self_mending_"):].split("@")[0]
    return ctl.startswith("aligned_ewma") and "min=" not in ctl and ctl.endswith(suffix)


def exact_ingest(d, rows):
    v = [r["preload_samples_per_second"] for r in rows if r["arm"] == "exact" and r.get("preload_samples_per_second")]
    if v:
        return v[0]
    for f in [os.path.join(d, "out.txt")] + sorted(glob.glob(os.path.join(d, "hosts", "*", "out.txt"))):
        if os.path.exists(f):
            m = re.search(r"exact\s+preload only: (\d+) samples/s", open(f).read())
            if m:
                return m.group(1)
    s = os.path.join(d, "summary.md")
    for line in open(s) if os.path.exists(s) else []:
        if line.startswith("| exact"):
            return line.split("|")[4].strip().replace(",", "")
    return ""


def live_summary(d, exact):
    """Per (arm, W) aggregates from summary.md (true-key error needs the answers, which are not committed)."""
    out = []
    pre = {}
    for line in open(os.path.join(d, "summary.md")):
        c = [x.strip() for x in line.strip().strip("|").split("|")]
        if len(c) == 4 and c[0] in LIVE_ARMS:
            pre[c[0]] = c[3].replace(",", "")
        if len(c) == 15 and c[0] in LIVE_ARMS and c[1].endswith("m"):
            over, scored = c[6].split("/")
            mean, p95 = (x.strip() for x in c[5].split("/"))
            out.append(dict(arm=c[0], range=c[1].replace("m", "m0s"), queries=c[2], bytes_per_window=c[3].replace(",", ""),
                            true_key_err_mean=mean, true_key_err_p95=p95, over_T=over, scored=scored, precision=c[8],
                            recall=c[9], p50_ms=c[13], p99_ms=c[14]))
    # one row per arm with its preload ingest rate (range "preload"); exact runs the preload only
    out.append(dict(arm="exact", range="preload", preload_samples_per_second=exact))
    for a, v in pre.items():
        out.append(dict(arm=a, range="preload", preload_samples_per_second=v))
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--runs-dir", required=True)
    ap.add_argument("--out", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "data"))
    ap.add_argument("--ctrls"); ap.add_argument("--fixed-live-from")
    a = ap.parse_args()
    R, O = a.runs_dir, a.out
    ctrls = a.ctrls.split(",") if a.ctrls else list(CTRL)
    for ds in DS:
        ex = f"{R}/tradeoff/{ds}/excluded.txt"
        excl = set(open(ex).read().split()) if os.path.exists(ex) else set()
        if not a.ctrls:
            write(f"{O}/fixed/{ds}.csv.gz", FIXED_COLS,
                  (r for r in read(f"{R}/fixed/{ds}/calibration.csv") if r["sketch"] == "cms"))
            write(f"{O}/tradeoff/fixed/{ds}.csv.gz", RANGE_COLS,
                  (r for r in read(f"{R}/tradeoff/{ds}/ranges.csv") if r["arm"].startswith("cms_") and r["window_end"] not in excl))
        f = first(*(f"{R}/ranges/fixed/{ds}/ranges.csv{x}" for x in (".gz", "")))
        if f:  # range rows of the selected fixed widths (worst case, first part), for e2e_error_vs_windows
            write(f"{O}/ranges/fixed/{ds}.csv.gz", RANGE_COLS,
                  (r for r in read(f) if r["arm"].startswith("cms_") and r["window_end"] not in excl))
        for ctrl in ctrls:
            suf = CTRL[ctrl]
            for n in range(1, 6):
                f = first(*(f"{R}/replays/{ctrl}/{ds}/rep-{n}/calibration.csv{x}" for x in (".gz", "")))
                if f is None:
                    print(f"missing: replays/{ctrl}/{ds}/rep-{n}"); continue
                write(f"{O}/replays/{ctrl}/{ds}/rep-{n}.csv.gz", REP_COLS,
                      (r for r in read(f) if r["sketch"] != "cms" and r["controller"].endswith(suf)))
            f = first(*(f"{R}/tradeoff/{ctrl}/{ds}/ranges.csv{x}" for x in (".gz", "")))
            if f:
                write(f"{O}/tradeoff/{ctrl}/{ds}.csv.gz", RANGE_COLS,
                      (r for r in read(f) if r["arm"].startswith("self_mending_") and family_ok(r["arm"], suf)
                       and r["window_end"] not in excl))
            for t in range(1, 6):
                d = f"{R}/live/{ctrl}/{ds}/T{t}"
                if not os.path.exists(f"{d}/e2e.csv"):
                    continue
                rows = [r for r in read(f"{d}/e2e.csv") if r["arm"] in LIVE_ARMS]
                summary = live_summary(d, exact_ingest(d, rows))
                if a.fixed_live_from and not any(r["arm"] == "cms_safe_thr" for r in rows):  # CMS-MeND arm only
                    src = f"{O}/live/{a.fixed_live_from}/{ds}/T{t}"
                    rows = [r for r in read(f"{src}.csv.gz") if r["arm"] != "self_mending_ewma_thr"] + rows
                    summary = ([r for r in read(f"{src}-summary.csv") if r["arm"] != "self_mending_ewma_thr"]
                               + [r for r in summary if r["arm"] == "self_mending_ewma_thr"])
                write(f"{O}/live/{ctrl}/{ds}/T{t}.csv.gz", LIVE_COLS, (r for r in rows if r["arm"] != "exact"))
                write(f"{O}/live/{ctrl}/{ds}/T{t}-summary.csv", SUMMARY_COLS, summary)


if __name__ == "__main__":
    main()
