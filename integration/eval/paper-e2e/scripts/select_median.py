"""Median-of-5 selection of the CMS-MeND config per dataset and T, with every candidate's per-repeat results.

usage: python3 select_median.py [--ctrl new-fine|old-fine|new|old] [--t 1,2,3,4,5] [--data-dir DIR] [--out DIR]
Writes DIR/choice-{ctrl}-{ds}.md (default DIR: ../results/). Rule: common.select()."""
import argparse, os
import common as C


def table(ctrl, key, ts):
    title = next(d[1] for d in C.DS if d[0] == key)
    grid = ", threshold grid in steps of 2^(1/8)" if ctrl.endswith("-fine") else ""
    md = [f"# {title}: CMS-MeND ({C.CTRLS[ctrl]}{grid}) picked on the median of {C.NREP} replays", "",
          "A config passes if the median over its repeats of the 1-minute windows over T is at most floor(5% x counted "
          "windows); its cost is the median of the repeats' mean bytes per window; the cheapest passing config is picked "
          "(passing configs within 0.1% of its cost: the lowest median, then maximum, over-T count).", "",
          "| T | budget (of counted) | CMS worst case: cols (kB) | CMS first part: cols, over T | pick | over T per repeat | median kB, ratio vs worst case | peak cols per repeat |",
          "|---|---|---|---|---|---|---|---|"]
    cells = []
    for t in ts:
        s = C.select(ctrl, key, t / 100); cells.append((t, s)); p = s["pick"]
        md.append(f"| {t}% | {s['budget']} of {s['counted']} | {s['cms_safe']} ({s['safe_bytes']/1e3:,.0f}) | "
                  f"{s['cms_start']}, {s['start_over']} | " + (f"`{C.spec(p)}` | {', '.join(map(str, p['over']))} | "
                  f"{p['med_bytes']/1e3:,.0f}, {p['vs_safe']:.2f}x | {', '.join(map(str, p['peak_cols']))} |" if p else "none passes | | | |"))
    for t, s in cells:
        if s["override"]:
            md += ["", f"T = {t}%: manual pick (common.OVERRIDE, stated in the paper text) instead of the rule's "
                   f"`{C.spec(s['selected'])}`."]
    md += ["", "## Candidates per T (sorted by median memory; at least 8 rows, then up to the first passing config above 1.0x)", ""]
    for t, s in cells:
        md += [f"### T = {t}%", "", "| config | over T per repeat | median | passes | median kB | ratio vs worst case |", "|---|---|---|---|---|---|"]
        seen = False
        for i, d in enumerate(s["candidates"]):
            if i >= 8 and seen and d["vs_safe"] > 1.0:
                break
            md.append(f"| `{C.spec(d)}` | {', '.join(map(str, d['over']))} | {d['med_over']:g} | {'yes' if d['passes'] else 'no'} | "
                      f"{d['med_bytes']/1e3:,.0f} | {d['vs_safe']:.2f} |")
            seen |= d["passes"]
        md.append("")
    return "\n".join(md) + "\n"


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--ctrl", choices=sorted(C.CTRLS), default=C.PAPER)
    ap.add_argument("--t", default="1,2,3,4,5")
    ap.add_argument("--data-dir"); ap.add_argument("--out", default=os.path.join(C.HERE, "..", "results"))
    a = ap.parse_args()
    if a.data_dir:
        C.DATA = a.data_dir
    os.makedirs(a.out, exist_ok=True)
    for key, *_ in C.DS:
        f = os.path.join(a.out, f"choice-{a.ctrl}-{key}.md")
        open(f, "w").write(table(a.ctrl, key, [int(x) for x in a.t.split(",")]))
        print("wrote", f)
