"""Controller ablation: the paper controller vs one part removed, tau reselected by the same rule (common.select).
Writes results/controller-ablation.md."""
import os, statistics as st
import common as C

ARMS = [("new-fine", "paper controller"), ("abl-nohold", "hold 1"), ("abl-free", "no shrink limits"),
        ("abl-nocap", "no growth cap, no jump"), ("pol-prop", "proportional policy"), ("pol-const", "constant-factor policy")]


def cell(ctrl, ds, T):
    s = C.select(ctrl, ds, T)
    p = s["pick"]
    if not p:
        b = min(s["candidates"], key=lambda d: d["med_over"])
        return f"none (best {b['med_over']:g}/{b['budget']})"
    rows = sorted(s["pick_rows"], key=lambda w: w["window_end"])
    cols = [int(float(w["total_cols"] or 0)) for w in rows]
    changes = sum(a != b for a, b in zip(cols, cols[1:]))
    return f"{p['vs_safe']:.2f}x, {p['med_over']:g}/{p['budget']}, peak {st.median(p['peak_cols']) / s['cms_safe']:.1f}x, {changes} changes"


lines = ["Memory vs CMS (oracle), median over-T windows / budget, peak width vs CMS (oracle), width changes of the median "
         "repeat. The jump alone: results/controller-compare-fine.md (old-fine vs new-fine).", ""]
for ds, name, _ in C.DS:
    lines += [f"## {name}", "", "| T | " + " | ".join(a for _, a in ARMS) + " |", "|---" * (len(ARMS) + 1) + "|"]
    for t in range(1, 6):
        lines.append(f"| {t}% | " + " | ".join(cell(c, ds, t / 100) for c, _ in ARMS) + " |")
    lines.append("")
with open(os.path.join(C.HERE, "..", "results", "controller-ablation.md"), "w") as f:
    f.write("\n".join(lines))
