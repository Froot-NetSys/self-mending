"""Plot controller-matched relative-error GT for both key groups."""

from __future__ import annotations

import argparse
from decimal import Decimal
import math
from pathlib import Path
import re
from statistics import fmean

from reportlab.lib.colors import HexColor
from reportlab.pdfgen import canvas

OUT = Path(__file__).resolve().parent.parent / "output" / "pdf"
METHODS = (("self_mending", "Self-mending", "#0072B2"),
           ("fixed_cms", "Fixed CMS", "#595959"))
GROUPS = ("all", "heavy")


def fields(line):
    return dict(re.findall(r"(\w+)=(\S+)", line))


def read_error_log(path):
    lines = path.read_text(encoding="utf-8-sig").splitlines()
    headers = {}
    for kind in ("STREAM", "ERROR_CONFIG"):
        matching = [line for line in lines if f": {kind} " in line]
        if len(matching) != 1:
            raise ValueError(f"expected one {kind} header")
        headers[kind] = matching[0]
    stream, cfg = fields(headers["STREAM"]), fields(headers["ERROR_CONFIG"])
    seeds = tuple(map(int, re.search(r"seeds=\[([^]]+)\]", headers["ERROR_CONFIG"])[1].split()))
    exponents = re.search(r"exponents=\[([^]]+)\]", headers["STREAM"])
    if exponents:
        exponents = tuple(map(float, exponents[1].split()))
        phase_windows = int(stream["windows_per_phase"])
        windows = len(exponents) * phase_windows
        stream_id = "zipf_" + "_".join(str(v).replace(".", "p") for v in exponents)
        stream_id += f"_{phase_windows}_windows"
        label = "Zipf"
    else:
        if stream.get("dataset") != "packet_trace" or stream.get("order") != "original":
            raise ValueError("expected an original-order packet trace")
        keys, inserts = int(stream["keys"]), int(cfg["inserts_per_window"])
        if keys % inserts:
            raise ValueError("trace must contain complete windows")
        windows = phase_windows = keys // inserts
        trace = re.search(r"trace=(.+?) keys=", headers["STREAM"])[1]
        stream_id = Path(trace.replace("\\", "/")).stem.removesuffix("-keys").replace("-", "_")
        exponents, label = (), "MAWI 5-tuple"
    target, tolerance = float(cfg["target"]), float(cfg["tolerance"])
    top_k = int(cfg["heavy_top_k"])
    if target <= 0 or top_k <= 0 or tolerance != 0.05 or cfg.get("queries") != "all,heavy":
        raise ValueError("unexpected target or query-group configuration")
    if (cfg.get("metric") != "arrival_relative" or cfg.get("observation") != "after_insertion"
            or cfg.get("feedback") != "relative" or float(cfg["feedback_target"]) != target):
        raise ValueError("evaluation must match the relative controller; old final-query logs are unsupported")
    records = {group: {} for group in GROUPS}
    summaries = {}
    for line in lines:
        row = fields(line)
        if ": ERROR_WINDOW " in line:
            group = row["group"]
            identity = int(row["seed"]), int(row["window"])
            if group not in records or identity in records[group]:
                raise ValueError("unexpected or duplicate window group")
            if int(row["phase"]) != identity[1] // phase_windows:
                raise ValueError("incorrect phase index")
            if not 0 < int(row["queried"]) <= int(row["distinct"]):
                raise ValueError("this figure requires a nonempty query group in every window")
            if group == "all" and row["queried"] != row["distinct"]:
                raise ValueError("all-keys group omitted distinct keys")
            if group == "heavy" and int(row["queried"]) != min(top_k, int(row["distinct"])):
                raise ValueError("top-key group has the wrong number of keys")
            observations, inserts = int(row["observations"]), int(cfg["inserts_per_window"])
            if not int(row["queried"]) <= observations <= inserts or (group == "all" and observations != inserts):
                raise ValueError("incorrect number of insertion-error observations")
            for key in ("self_error", "fixed_error"):
                if not math.isfinite(float(row[key])) or float(row[key]) < 0:
                    raise ValueError("invalid window error")
            if int(row["fixed_cells"]) != int(cfg["fixed_cells"]):
                raise ValueError("fixed CMS changed allocation")
            if not int(cfg["min_cells"]) <= int(row["self_cells"]) <= int(cfg["max_cells"]):
                raise ValueError("self-mending allocation outside bounds")
            if identity[1] == 0 and row["self_cells"] != cfg["initial_cells"]:
                raise ValueError("incorrect initial allocation")
            records[group][identity] = row
        elif ": ERROR_SUMMARY " in line:
            identity = row["group"], row["phase"], row["algorithm"]
            if identity in summaries:
                raise ValueError("duplicate summary")
            summaries[identity] = row
    expected = {(seed, window) for seed in seeds for window in range(windows)}
    for group in GROUPS:
        if set(records[group]) != expected:
            raise ValueError("incomplete seed/window observations")
    for identity in expected:
        for key in ("self_cells", "fixed_cells", "self_signal", "distinct", "phase"):
            if records["all"][identity][key] != records["heavy"][identity][key]:
                raise ValueError("query groups used different sketches")
    metrics, curves = {}, {}
    for (group, phase, algorithm), summary in summaries.items():
        prefix = "self" if algorithm == "self_mending" else "fixed"
        observations = list(records[group].values())
        if phase != "overall":
            observations = [r for r in observations if int(r["phase"]) == int(phase.split("_")[0])]
        values = [float(row[f"{prefix}_error"]) for row in observations]
        result = {"mean_error": fmean(values),
                  "mean_abs_gap": fmean(abs(value - target) for value in values),
                  "mean_cells": fmean(int(row[f"{prefix}_cells"]) for row in observations),
                  "within": sum(value <= target * (1 + tolerance) for value in values),
                  "windows": len(values)}
        for key in ("mean_error", "mean_abs_gap", "mean_cells"):
            if not math.isclose(result[key], float(summary[key]), rel_tol=1e-8, abs_tol=1e-12):
                raise ValueError(f"summary mismatch: {group}/{phase}/{algorithm}/{key}")
        if summary["within_target_5pct"] != f'{result["within"]}/{result["windows"]}' or int(summary["undefined_windows"]):
            raise ValueError("incorrect adherence or undefined-window count")
        if phase == "overall":
            metrics[group, algorithm] = result
            curves[group, algorithm] = [fmean(float(records[group][seed, window][f"{prefix}_error"]) for seed in seeds)
                                        for window in range(windows)]
    if len(metrics) != 4:
        raise ValueError("missing overall group/method summaries")
    for algorithm, _, _ in METHODS:
        if metrics["all", algorithm]["mean_cells"] != metrics["heavy", algorithm]["mean_cells"]:
            raise ValueError("memory differs between query groups")
    fixed_cells = int(cfg["fixed_cells"])
    if 5 * math.floor(metrics["all", "self_mending"]["mean_cells"] / 5 + 0.5) != fixed_cells:
        raise ValueError("fixed CMS does not match the mean adaptive allocation")
    target_id = format(Decimal(cfg["target"]), "f").replace(".", "p")
    config = {"windows": windows, "phase_windows": phase_windows, "seeds": seeds,
              "exponents": exponents, "stream_label": label, "target": target,
              "top_k": top_k, "fixed_cells": fixed_cells, "feedback": "relative",
              "prefix": f"{stream_id}_relative_error_all_and_top{top_k}_target_{target_id}"}
    return curves, metrics, config


def nice_step(value):
    power = 10 ** math.floor(math.log10(value))
    return next(scale * power for scale in (1, 2, 2.5, 5, 10) if scale * power >= value)


def draw(curves, metrics, cfg, destination):
    # Same column width, palette, fonts, phase shading and lower memory panel
    # as the SCREAM comparison. Color identifies methods; dashes identify keys.
    width, height = 252, 390
    pdf = canvas.Canvas(str(destination), pagesize=(width, height), pageCompression=1)
    pdf.setTitle(cfg["stream_label"] + f': relative-error ground truth, all insertions and top {cfg["top_k"]} keys')
    left, right, bottom, top = 39, 244, 207, 315
    windows = cfg["windows"]
    x = lambda window: left + (window - 0.5) / windows * (right - left)
    maximum = max(cfg["target"] * 1.05, max(v for values in curves.values() for v in values))
    step = nice_step(maximum / 5)
    error_limit = math.ceil(maximum * 1.05 / step) * step
    y = lambda value: bottom + value / error_limit * (top - bottom)

    def text(value, xx, yy, font="Helvetica", size=7.5, color="#263545", align="left"):
        pdf.setFillColor(HexColor(color))
        pdf.setFont(font, size)
        {"left": pdf.drawString, "center": pdf.drawCentredString, "right": pdf.drawRightString}[align](xx, yy, value)

    def key(xx, yy, label, color, dash=()):
        pdf.setStrokeColor(HexColor(color))
        pdf.setLineWidth(1.2)
        pdf.setDash(dash)
        pdf.line(xx, yy + 2, xx + 16, yy + 2)
        pdf.setDash()
        text(label, xx + 22, yy)

    key(14, 377, "Self-mending", METHODS[0][2])
    key(135, 377, f'Fixed CMS ({cfg["fixed_cells"]:,})', METHODS[1][2])
    key(14, 364, "All insertions", "#263545")
    key(135, 364, f'Top {cfg["top_k"]} keys', "#263545", (4, 2))
    pdf.setFillColor(HexColor("#FFFFFF"))
    pdf.setStrokeColor(HexColor("#263545"))
    pdf.circle(143, 366, 1, stroke=1, fill=1)
    key(14, 351, f'Target = {cfg["target"]:g}', "#141C24", (2, 2))
    text("(a) Relative-error ground truth", left, 338, "Helvetica-Bold", 8.5)
    text("(b) Shared memory and target adherence", left, 153, "Helvetica-Bold", 8.5)
    text("Same allocation for both key groups", left, 140, size=7, color="#526171")
    text("Counts below: windows with error <= 1.05 target", left, 129, size=6.5, color="#526171")
    if cfg["exponents"]:
        phase_windows = cfg["phase_windows"]
        pdf.setFillColor(HexColor("#F1F4F7"))
        pdf.rect(x(phase_windows + 0.5), bottom, x(2 * phase_windows + 0.5) - x(phase_windows + 0.5), top - bottom, stroke=0, fill=1)
    axis_power = math.floor(math.log10(step))
    text("x10", left - 5, top + 5, size=6.5, color="#526171", align="right")
    text(str(axis_power), left - 3, top + 8, size=5.5, color="#526171")
    for i in range(round(error_limit / step) + 1):
        value = i * step
        label = f"{value / 10 ** axis_power:g}"
        pdf.setStrokeColor(HexColor("#DCE2E8"))
        pdf.setLineWidth(0.4)
        pdf.line(left, y(value), right, y(value))
        text(label, left - 5, y(value) - 2.5, size=7, color="#526171", align="right")
    pdf.setStrokeColor(HexColor("#ABB6C2"))
    pdf.setLineWidth(0.6)
    pdf.rect(left, bottom, right - left, top - bottom, stroke=1, fill=0)
    if cfg["exponents"]:
        pdf.setDash(3, 3)
        for boundary in (phase_windows + 0.5, 2 * phase_windows + 0.5):
            pdf.line(x(boundary), bottom, x(boundary), top)
        pdf.setDash()
        for phase, exponent in enumerate(cfg["exponents"]):
            center = phase * phase_windows + (phase_windows + 1) / 2
            text(f"Zipf {exponent}", x(center), top + 8, "Helvetica-Bold", 7.5, "#526171", "center")
    else:
        text(cfg["stream_label"], (left + right) / 2, top + 8, "Helvetica-Bold", 7.5, "#526171", "center")
    pdf.setStrokeColor(HexColor("#141C24"))
    pdf.setLineWidth(0.7)
    pdf.setDash(2, 2)
    pdf.line(left, y(cfg["target"]), right, y(cfg["target"]))
    pdf.setDash()
    for algorithm, _, color in reversed(METHODS):
        for group in GROUPS:
            pdf.setStrokeColor(HexColor(color))
            pdf.setLineWidth(1.15 if group == "all" else 1.05)
            pdf.setDash(() if group == "all" else (4, 2))
            path = pdf.beginPath()
            for window, value in enumerate(curves[group, algorithm], 1):
                if window == 1:
                    path.moveTo(x(window), y(value))
                else:
                    path.lineTo(x(window), y(value))
            pdf.drawPath(path)
            if group == "heavy":
                pdf.setDash()
                pdf.setFillColor(HexColor("#FFFFFF"))
                marker_stride = max(1, math.ceil(windows / 24))
                for window, value in enumerate(curves[group, algorithm], 1):
                    if (window - 1) % marker_stride == 0:
                        pdf.circle(x(window), y(value), 1, stroke=1, fill=1)
    pdf.setDash()
    stride = max(1, math.ceil(windows / 6))
    for tick in sorted({1, windows, *range(stride, windows + 1, stride)}):
        text(str(tick), x(tick), bottom - 13, size=7.5, color="#526171", align="center")
    text("Window", (left + right) / 2, bottom - 26, size=8, align="center")
    pdf.saveState()
    pdf.translate(9, (bottom + top) / 2)
    pdf.rotate(90)
    text("Mean relative error", 0, 0, size=8, align="center")
    pdf.restoreState()
    memory_bottom, memory_top = 55, 124
    maximum_memory = max(metrics["all", algorithm]["mean_cells"] for algorithm, _, _ in METHODS)
    memory_limit = 2500 if maximum_memory <= 2100 else math.ceil(maximum_memory * 1.15 / 1000) * 1000
    memory_step = 1000 if memory_limit == 2500 else math.ceil(memory_limit / 4000) * 1000
    memory_y = lambda value: memory_bottom + value / memory_limit * (memory_top - memory_bottom)
    for tick in range(0, memory_limit + 1, memory_step):
        pdf.setStrokeColor(HexColor("#DCE2E8"))
        pdf.setLineWidth(0.4)
        pdf.line(left, memory_y(tick), right, memory_y(tick))
        text(f"{tick:,}", left - 5, memory_y(tick) - 2.5, size=7, color="#526171", align="right")
    for index, (algorithm, label, color) in enumerate(METHODS):
        center = left + (index + 0.5) / 2 * (right - left)
        cells = metrics["all", algorithm]["mean_cells"]
        pdf.setFillColor(HexColor(color))
        pdf.rect(center - 16, memory_bottom, 32, memory_y(cells) - memory_bottom, stroke=0, fill=1)
        value = f"{cells:,.1f}" if algorithm == "self_mending" else f"{cells:,.0f}"
        text(value, center, memory_y(cells) + 4, "Helvetica-Bold", 7.5, align="center")
        text(label, center, 42, size=7.5, align="center")
        for group, yy in (("all", 26), ("heavy", 13)):
            result = metrics[group, algorithm]
            text(f'{result["within"]}/{result["windows"]}', center, yy, "Helvetica-Bold", 8, align="center")
    text("All", 14, 26, size=7)
    text(f'Top {cfg["top_k"]}', 14, 13, size=7)
    pdf.saveState()
    pdf.translate(9, (memory_bottom + memory_top) / 2)
    pdf.rotate(90)
    text("Mean counters", 0, 0, size=8, align="center")
    pdf.restoreState()
    pdf.showPage()
    pdf.save()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path, required=True)
    args = parser.parse_args()
    curves, metrics, config = read_error_log(args.log)
    OUT.mkdir(parents=True, exist_ok=True)
    destination = OUT / f'{config["prefix"]}.pdf'
    draw(curves, metrics, config, destination)
    for identity, result in metrics.items():
        print(identity, result)
    print(destination)


if __name__ == "__main__":
    main()
