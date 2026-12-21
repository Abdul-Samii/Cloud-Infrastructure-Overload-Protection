"""One Linux host, sequential paired runs, immutable calibration."""
import argparse
import csv
import hashlib
import json
import random
import time
from pathlib import Path
from statistics import median

from calibrate import PLAN, Study, sha, write
from metrics import analyze, quantiles
from check_freeze import check

HERE = Path(__file__).parent
FREEZE = HERE / "frozen.json"
SCENARIOS = {
    "load50": 50,
    "load80": 80,
    "load95": 95,
    "load125": 125,
    "load200": 200,
    "burst": 50,
    "slowdown": 80,
    "mixed": 125,
    "deadline100": 125,
    "deadline500": 125,
    "half": 125,
    "double": 125,
}


def matrix(cfg):
    for w in cfg["selected"]:
        for seed in [5, *PLAN["evaluation_seeds"]]:
            rng = random.Random(w["mode"] + str(seed))
            for scenario in ["smoke"] if seed == 5 else SCENARIOS:
                rate = round(w["c0"] * SCENARIOS.get(scenario, 50) / 100)
                order = list("ABCD")
                rng.shuffle(order)
                for policy in order:
                    yield dict(
                        mode=w["mode"],
                        scenario=scenario,
                        seed=seed,
                        policy=policy,
                        cap=128 if policy in "AC" else w["static_cap"],
                        rate=rate,
                        burst=w["c0"] * 2 if scenario == "burst" else 0,
                        budget={"deadline100": 100, "deadline500": 500}.get(
                            scenario, 250
                        ),
                        scale={"half": 50, "double": 200}.get(scenario, 100),
                        units=w["cpu_units"],
                        prior=w["prior_us"],
                        margin=w["margin_us"],
                        warmup=1 if seed == 5 else 15,
                        seconds=3 if seed == 5 else 60,
                    )


def label(c):
    return "{mode}-{scenario}-{seed}-{policy}".format(**c)


def recovery(rows, warm):
    depths = [[] for _ in range(60)]
    wins = [0] * 60
    for r in rows:
        t = (int(r["scheduled_us"]) - warm) // 1000000
        if r["queue_depth"]:
            depths[t].append(int(r["queue_depth"]))
        if r["outcome"] == "on_time":
            received = (int(r["received_us"]) - warm) // 1000000
            if 0 <= received < 60:
                wins[received] += 1
    before = [x for group in depths[:20] for x in group]
    target = 0.95 * sum(wins[:20]) / 20
    trace = [median(g) if g else None for g in depths]
    streak = 0
    elapsed = None
    for t in range(40, 60):
        ok = (
            before
            and target > 0
            and wins[t] >= target
            and trace[t] is not None
            and abs(trace[t] - median(before)) <= 2
        )
        streak = streak + 1 if ok else 0
        if streak == 3:
            elapsed = t - 39
            break
    return dict(recovery_s=elapsed, censored=elapsed is None, depth=trace, wins=wins)


def audit(d, c, binaries):
    m = json.loads((d / "manifest.json").read_text())
    limits = m["limits"]
    if (
        m["policy"],
        m["work_mode"],
        m["scenario"],
        m["seed"],
        m["rate_schedule"]["measure"],
        m["burst_rate"],
        m["mixed"],
        m["slowdown"],
        m["warmup_us"],
        m["measured_us"],
    ) != (
        c["policy"],
        c["mode"],
        c["scenario"],
        c["seed"],
        c["rate"],
        c["burst"],
        c["scenario"] == "mixed",
        c["scenario"] == "slowdown",
        c["warmup"] * 1000000,
        c["seconds"] * 1000000,
    ):
        raise ValueError("unexpected workload")
    expected = dict(
        workers=8,
        capacity=c["cap"],
        clients=128,
        budget_ms=c["budget"],
        server_gomaxprocs=2,
        cpu_units=c["units"],
        lag_limit_us=5000,
    )
    hashes = {k: binaries[k] for k in ("load", "server")}
    if c["policy"] in "CD":
        expected["ipc_timeout_us"] = PLAN["ipc_us"]
        hashes["child"] = binaries["stream" if c["policy"] == "C" else "echo"]
        if m["estimator"] != dict(
            mode="class_ewma",
            alpha=0.2,
            prior_us=c["prior"],
            margin_us=c["margin"],
            scale_percent=c["scale"],
        ):
            raise ValueError("estimator mismatch")
    if (
        any(limits[k] != v for k, v in expected.items())
        or m["binary_digests"] != hashes
    ):
        raise ValueError("settings or binary mismatch")
    if (
        sha(d / "requests.csv") != m["requests_sha256"]
        or m["server_exit"]
        or m["generator_exit"]
    ):
        raise ValueError("invalid file or process status")
    result = analyze(d)
    schedule = hashlib.sha256()
    with (d / "requests.csv").open() as f:
        rows = list(csv.DictReader(f))
    for r in rows:
        if int(r["deadline_us"]) - int(r["scheduled_us"]) != 1000 * c["budget"]:
            raise ValueError("deadline mismatch")
        schedule.update(f'{r["scheduled_us"]},{r["class"]}\n'.encode())
    rows = [r for r in rows if r["phase"] == "measure"]
    if c["burst"]:
        result.update(recovery(rows, m["warmup_us"]))
    result.update(
        ipc_us=quantiles([int(r["ipc_us"]) for r in rows if r["ipc_us"]]),
        cpu=m["service_cpu_seconds"],
        rss=m["service_peak_rss_kib"],
        canceled=sum(r["canceled"] == "true" for r in rows),
        schedule=schedule.hexdigest(),
        csv=m["requests_sha256"],
        manifest=sha(d / "manifest.json"),
    )
    return result


def run(args):
    cfg = json.loads(FREEZE.read_text())
    if cfg["plan"] != PLAN or [w["mode"] for w in cfg["selected"]] != ["wait", "cpu"]:
        raise ValueError("unexpected freeze")
    for w in cfg["selected"]:
        check(w)
    cells = list(matrix(cfg))
    root = args.out
    study = Study(root, time.monotonic() + args.minutes * 60, args.revision)
    if study.host != cfg["host"] or any(
        study.binaries[k] != cfg["binaries"][k] for k in ("stream", "echo")
    ):
        raise ValueError("host or checked child changed")
    path = root / "matrix.json"
    plan = dict(freeze=sha(FREEZE), runner=sha(Path(__file__)), cells=cells)
    if path.exists() and json.loads(path.read_text()) != plan:
        raise ValueError("matrix changed")
    write(path, plan)
    # Keep the complete plan so a pilot can be extended without rerunning pairs.
    if args.pilot:
        cells = [c for c in cells if c["seed"] in (5, 101)]
    schedules = {}
    for i, c in enumerate(cells):
        name = label(c)
        record = root / (name + ".json")
        if record.exists():
            saved = json.loads(record.read_text())
            d = root / saved["attempt"]
            if saved["cell"] != c or any(
                saved["metrics"][key] != sha(d / file)
                for key, file in [
                    ("csv", "requests.csv"),
                    ("manifest", "manifest.json"),
                ]
            ):
                raise ValueError("saved run modified")
            result = saved["metrics"]
        else:
            if time.monotonic() + c["warmup"] + c["seconds"] + 40 > study.stop:
                print("PAUSED", i, name, flush=True)
                return
            study.mode = c["mode"]
            study.units = c["units"]
            for j in range(1, 4):
                d = root / f"{name}-{j}"
                if d.exists():
                    continue
                print("START", i + 1, d.name, flush=True)
                try:
                    study.attempt(
                        d, **{k: c[k] for k in c if k not in ("mode", "units")}
                    )
                    result = audit(d, c, study.binaries)
                except Exception as exc:
                    write(root / (d.name + "-failure.json"), dict(error=str(exc)))
                    raise
                break
            else:
                raise RuntimeError("attempt limit " + name)
        key = (c["mode"], c["seed"], c["rate"], c["burst"], c["scenario"] == "mixed")
        if schedules.setdefault(key, result["schedule"]) != result["schedule"]:
            raise ValueError("unpaired schedule")
        if not record.exists():
            saved = dict(cell=c, attempt=d.name, metrics=result)
            write(record, saved)
            print("RESULT", json.dumps(saved, separators=(",", ":")), flush=True)
    print("COMPLETE", len(cells), flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--revision", required=True)
    p.add_argument(
        "--minutes", type=int, required=True, choices=range(1, 1441), metavar="1..1440"
    )
    p.add_argument("--pilot", action="store_true", help="only smoke and seed 101")
    run(p.parse_args())
