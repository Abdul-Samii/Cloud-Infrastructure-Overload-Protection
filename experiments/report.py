"""Generate aggregate comparisons from checked evaluation summaries."""
import argparse
import csv
import json
import random
from collections import defaultdict
from functools import lru_cache
from pathlib import Path
from statistics import mean

from evaluate import FREEZE, SCENARIOS, audit, label, matrix
from calibrate import sha, write

FIELDS = [
    "goodput",
    "success",
    "waste",
    "timeouts",
    "cpu",
    "rss",
    "misses",
    "class_success.cheap",
    "class_success.expensive",
    "queue.p95",
    "wait_error_us.p95",
    "ipc_us.p95",
    "recovery_s",
    *[f"{group}_us.p{p}" for group in ("success", "rejection") for p in (50, 95, 99)],
]
COLORS = dict(A="#265a99", B="#b75200", C="#007760", D="#8041ad")


def get(m, k):
    for part in k.split("."):
        m = m.get(part) if m is not None else None
    return m


@lru_cache(maxsize=12)
def samples(n):
    rng = random.Random(707)
    return [rng.choices(range(n), k=n) for _ in range(10000)]


def paired(pairs):
    valid = [(x, y) for x, y in pairs if x is not None and y is not None]
    n = len(valid)
    if not n:
        return dict(n=0, delta=None, low=None, high=None, relative=None)
    diff = [x - y for x, y in valid]
    base = mean(y for x, y in valid)
    lo = hi = None
    if n > 1:
        if max(diff) == min(diff):
            lo = hi = diff[0]
        else:
            draws = sorted(sum(diff[i] for i in ix) / n for ix in samples(n))
            lo, hi = draws[249], draws[9749]
    return dict(
        n=n,
        delta=mean(diff),
        low=lo,
        high=hi,
        relative=mean(diff) / base if base else None,
    )


def records(root, verify):
    cfg = json.loads(FREEZE.read_text())
    plan = json.loads((root / "plan.json").read_text())
    if json.loads((root / "matrix.json").read_text())["freeze"] != sha(FREEZE):
        raise ValueError("wrong freeze")
    for cell in matrix(cfg):
        p = root / (label(cell) + ".json")
        if not p.exists():
            continue
        saved = json.loads(p.read_text())
        if saved["cell"] != cell:
            raise ValueError("wrong cell")
        if verify and saved["metrics"] != audit(
            root / saved["attempt"], cell, plan["binaries"]
        ):
            raise ValueError("raw audit failed for " + label(cell))
        yield saved


def group(records, pilot=False):
    expected = {label(c): c for c in matrix(json.loads(FREEZE.read_text()))}
    if pilot:
        expected = {k: v for k, v in expected.items() if v["seed"] in (5, 101)}
    grouped = defaultdict(lambda: defaultdict(dict))
    schedules = {}
    for row in records:
        c = row["cell"]
        if pilot and c["seed"] not in (5, 101):
            continue
        if expected.pop(label(c), None) != c:
            raise ValueError("unexpected or repeated cell")
        m = row["metrics"]
        key = c["mode"], c["scenario"], c["seed"]
        if schedules.setdefault(key, m["schedule"]) != m["schedule"]:
            raise ValueError("unpaired runs")
        grouped[key[:2]][c["policy"]][c["seed"]] = m
    return grouped, sorted(expected)


def average(rows, field):
    vals = [get(m, field) for m in rows.values() if get(m, field) is not None]
    return mean(vals) if vals else None


def comparisons(policies):
    for x, y in ("CA", "CB", "DB"):
        a, b = policies[x], policies[y]
        seeds = sorted(a.keys() & b.keys())
        for field in FIELDS:
            yield dict(
                pair=x + y,
                field=field,
                **paired([(get(a[i], field), get(b[i], field)) for i in seeds]),
            )


def fmt(x):
    return "N/A" if x is None else f"{x:.4g}"


def verdict(value, limit, minimum=True):
    if value is None:
        return "undefined"
    return "met" if (value >= limit if minimum else value <= limit) else "missed"


def chart(out, title, series, xlabel):
    points = [p for line in series.values() for p in line if p[1] is not None]
    if not points:
        return
    xmin, xmax = min(x for x, y in points), max(x for x, y in points)
    low = min(0, min(y for x, y in points))
    high = max(0, max(y for x, y in points))
    if high == low:
        high += 1

    def X(x):
        return 90 + 560 * (x - xmin) / max(1, xmax - xmin)

    def Y(y):
        return 265 - 205 * (y - low) / (high - low)

    lines = [
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 720 330" font-family="sans-serif" font-size="12">',
        '<rect width="720" height="330" fill="white"/>',
        f'<text x="20" y="25" font-size="16">{title}</text>',
    ]
    for i in range(5):
        y = low + i * (high - low) / 4
        lines.append(
            f'<path d="M90 {Y(y)}h560" stroke="#ddd"/><text x="10" y="{Y(y)+4}">{fmt(y)}</text>'
        )
    ticks = sorted(set(x for x, y in points))
    for x in ticks if len(ticks) < 10 else ticks[::10] + [ticks[-1]]:
        lines.append(f'<text x="{X(x)}" y="285" text-anchor="middle">{x}</text>')
    for i, (name, line) in enumerate(series.items()):
        color = COLORS[name]
        lines.append(f'<text x="{490+i*47}" y="25" fill="{color}">{name}</text>')
        prev = None
        for x, y in line:
            if y is None:
                prev = None
                continue
            if prev:
                lines.append(
                    f'<path d="M{prev} L{X(x)} {Y(y)}" stroke="{color}" stroke-width="2"/>'
                )
            lines.append(f'<circle cx="{X(x)}" cy="{Y(y)}" r="2.5" fill="{color}"/>')
            prev = f"{X(x)} {Y(y)}"
    lines.append(f'<text x="370" y="314" text-anchor="middle">{xlabel}</text></svg>')
    out.write_text("\n".join(lines))


def plots(out, mode, groups, c0):
    for k, title in [
        ("goodput", "On-time completions/s"),
        ("success_us.p99", "Successful p99 (µs)"),
        ("waste", "Wasted worker fraction"),
        ("wait_error_us.p95", "Signed wait error p95 (µs)"),
        ("class_success.cheap", "Cheap success fraction"),
        ("class_success.expensive", "Expensive success fraction"),
    ]:
        series = {
            p: [
                (
                    round(c0 * load / 100),
                    average(groups[mode, "load" + str(load)][p], k),
                )
                for load in [50, 80, 95, 125, 200]
            ]
            for p in COLORS
        }
        chart(
            out / f"{mode}-{k}.svg", mode + " · " + title, series, "Offered requests/s"
        )
    series = {}
    for p in COLORS:
        runs = groups[mode, "burst"][p]
        series[p] = []
        for t in range(60):
            vals = [m["depth"][t] for m in runs.values() if m["depth"][t] is not None]
            series[p].append((t, mean(vals) if vals else None))
    chart(
        out / f"{mode}-burst.svg",
        mode + " · Mean of one-second median queue depths",
        series,
        "Measured second (burst from 20 to 40)",
    )


def report(rows, out, pilot=False):
    rows = list(rows)
    groups, missing = group(rows, pilot)
    count = 1 if pilot else 10
    out.mkdir(parents=True, exist_ok=True)
    write(out / "missing.json", missing)
    # Portable aggregate sample. Exclude file hashes, attempts and host data.
    summaries_by_cell = []
    for row in rows:
        c = row["cell"]
        if pilot and c["seed"] not in (5, 101):
            continue
        m = {k: v for k, v in row["metrics"].items() if k not in ("manifest", "csv")}
        summaries_by_cell.append(dict(cell=c, metrics=m))
    write(out / "aggregates.json", summaries_by_cell)
    lines = [
        "# One-seed pilot" if pilot else "# Paired evaluation",
        "",
        "A is FIFO, B is the tuned cap, C is Rattle and D adds echo IPC to B. The tables show on-time completions per second. Relative changes are fractions. Empty CSV fields indicate unavailable metrics.",
        "",
        f"Missing cells including pilots: {len(missing)}.",
        "Seed 101 only. These observations cannot establish statistical significance. The remaining 864 measured cells (seeds 102–110) were deferred. Differences are absolute, relative effects use the control as denominator. No confidence intervals are available."
        if pilot
        else "Effects are absolute treatment minus control with paired 95% intervals. Relative changes use the control mean. Thresholds use point estimates. Ten seeds provide limited precision. Undefined observations are omitted pairwise. See comparisons.csv for sample counts and both baselines.",
        "",
    ]
    results = []
    summaries = []
    examples = []
    for w in json.loads(FREEZE.read_text())["selected"]:
        mode = w["mode"]
        lines.extend(
            [
                "",
                "## " + ("Waiting work" if mode == "wait" else "CPU work"),
                "",
                "Scenario | A | B | C | D | C minus strongest native (requests/s) | D minus B",
                "---|---:|---:|---:|---:|---:|---:",
            ]
        )
        findings = []
        for scenario in SCENARIOS:
            g = groups[mode, scenario]
            if any(len(g[p]) != count for p in COLORS):
                lines.append(scenario + " | incomplete | | | | |")
                continue
            scores = {p: average(g[p], "goodput") for p in COLORS}
            best = max("AB", key=scores.get)
            lookup = {}
            for item in comparisons(g):
                results.append(dict(mode=mode, scenario=scenario, **item))
                lookup[item["pair"], item["field"]] = item
            for p in COLORS:
                summaries.append(
                    dict(
                        mode=mode,
                        scenario=scenario,
                        policy=p,
                        **{k: average(g[p], k) for k in FIELDS},
                    )
                )
            pair = "C" + best

            def ci(k):
                s = lookup[k, "goodput"]
                if pilot:
                    return fmt(s["delta"])
                return f'{fmt(s["delta"])} [{fmt(s["low"])}, {fmt(s["high"])}]'

            lines.append(
                " | ".join(
                    [
                        scenario,
                        *map(fmt, scores.values()),
                        best + " → " + ci(pair),
                        ci("DB"),
                    ]
                )
            )
            if scenario in ("load125", "load200"):
                gain = lookup[pair, "goodput"]["relative"]
                waste = lookup[pair, "waste"]["relative"]
                findings.append(
                    f"{scenario} against {best} · goodput change {fmt(gain)} ({verdict(gain,.1)}), waste change {fmt(waste)} ({verdict(waste,-.2,False)})."
                )
            if scenario == "load50":
                for field, measure, limit, minimum in [
                    ("success_us.p95", "relative", 0.05, False),
                    ("success", "delta", -0.01, True),
                    ("cpu", "relative", 0.05, False),
                ]:
                    value = lookup[pair, field][measure]
                    findings.append(
                        f"load50 against {best} · {field} {measure} {fmt(value)} ({verdict(value,limit,minimum)})."
                    )
            if scenario == "burst":
                for p in COLORS:
                    findings.append(
                        f"Burst {p} · {sum(m['censored'] for m in g[p].values())}/{count} censored, observed mean recovery {fmt(average(g[p],'recovery_s'))} s."
                    )
            for ref in "AB":
                for cls in ("cheap", "expensive"):
                    delta = lookup["C" + ref, "class_success." + cls]["delta"]
                    if delta is not None and delta < -0.05:
                        findings.append(
                            f"{scenario} · {cls} success fell by {abs(delta)*100:.2f} points against {ref}."
                        )
            for seed, m in sorted(g["C"].items()):
                diff = m["goodput"] - g[best][seed]["goodput"]
                examples.append((diff, mode, scenario, seed, best))
        lines += [""] + ["- " + s for s in findings] + [""]
        if not any(name.startswith(mode + "-") for name in missing):
            plots(out, mode, groups, w["c0"])
            lines.extend(
                f"![{p.stem}]({p.name})\n" for p in sorted(out.glob(mode + "-*.svg"))
            )
    if examples and min(examples)[0] < 0:
        diff, mode, scenario, seed, best = min(examples)
        lines += [
            "",
            "## Counterexample",
            f"The largest observed single-pair loss was {mode} {scenario}, seed {seed}. C completed {-diff:.3f} fewer on-time requests/s than {best}. This extreme is descriptive only.",
        ]
    for name, data in [("comparisons", results), ("means", summaries)]:
        with (out / (name + ".csv")).open("w", newline="") as f:
            if data:
                writer = csv.DictWriter(f, fieldnames=data[0], lineterminator="\n")
                writer.writeheader()
                writer.writerows(data)
    (out / "README.md").write_text("\n".join(lines) + "\n")
    return missing


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("out", type=Path)
    p.add_argument("--verify", action="store_true")
    p.add_argument("--pilot", action="store_true")
    args = p.parse_args()
    if args.root.is_file():
        if args.verify:
            p.error("raw verification requires a run directory")
        data = json.loads(args.root.read_text())
    else:
        data = records(args.root, args.verify)
    missing = report(data, args.out, args.pilot)
    if missing:
        raise SystemExit(f"{len(missing)} incomplete cells")
