"""Analyze a scheduled run. Client and server offsets never share an origin."""
import argparse
import csv
import json
import math
from collections import Counter
from pathlib import Path
from statistics import mean

OUTCOMES = {"on_time", "late", "timeout", "rejected", "canceled", "invalid",
            "generator_miss", "bridge_error", "transport_error"}


def ratio(n, d):
    return n / d if d else None


def quantiles(values):
    data = sorted(values)
    return {f"p{p}": data[math.ceil(len(data) * p / 100) - 1] if data else None
            for p in (50, 95, 99)}


def summarize(rows, seconds):
    if not rows or seconds <= 0:
        raise ValueError("empty measurement")
    counts = Counter()
    busy = wasted = 0
    latency, rejected, lag, depths, errors = [], [], [], [], []
    classes, wins, reasons = Counter(), Counter(), Counter()
    for r in rows:
        result = r["outcome"]
        if result not in OUTCOMES:
            raise ValueError("missing or unknown outcome")
        code = int(r["http_status"] or 0)
        if 200 <= code < 300:
            receipt = int(r["received_us"])
            deadline = int(r["deadline_us"])
            # The generator compares nanoseconds before exporting truncated us.
            # A late result can therefore round down to the deadline.
            if receipt == deadline and result == "late":
                pass
            elif result != ("on_time" if receipt <= deadline else "late"):
                raise ValueError("deadline and outcome disagree")
        elif result in ("on_time", "late"):
            raise ValueError("success without a 2xx response")
        counts[result] += 1
        classes[r["class"]] += 1
        cost = int(r["busy_us"] or 0)
        busy += cost
        if result == "on_time":
            wins[r["class"]] += 1
            latency.append(int(r["received_us"]) - int(r["scheduled_us"]))
        else:
            wasted += cost
        if result == "rejected":
            reasons[r["reason"]] += 1
            rejected.append(int(r["received_us"]) - int(r["scheduled_us"]))
        if r["sent_us"]:
            lag.append(int(r["sent_us"]) - int(r["scheduled_us"]))
        if r["queue_depth"]:
            depths.append(int(r["queue_depth"]))
        if r["wait_error_us"]:
            errors.append(int(r["wait_error_us"]))
    # Equal-sized arrival windows, with 10 seconds at each end of a 60s run.
    n = max(1, len(depths) // 6)
    return dict(offered=len(rows), outcomes=dict(counts), goodput=counts["on_time"]/seconds,
                success=counts["on_time"]/len(rows), waste=ratio(wasted, busy),
                timeouts=counts["timeout"]/len(rows), misses=counts["generator_miss"]/len(rows),
                class_success={k: ratio(wins[k], classes[k]) for k in ("cheap","expensive")},
                success_us=quantiles(latency), rejection_us=quantiles(rejected),
                rejection_reasons=dict(reasons), send_lag_us=quantiles(lag),
                queue=quantiles(depths), wait_error_us=quantiles(errors),
                backlog_delta=mean(depths[-n:])-mean(depths[:n]) if depths else None)


def analyze(directory):
    m = json.loads((directory / "manifest.json").read_text())
    if m["exit_state"] != "complete" or m["invalid_reasons"]:
        raise ValueError("invalid run: " + str(m["invalid_reasons"]))
    with (directory / "requests.csv").open(newline="") as f:
        rows = list(csv.DictReader(f))
    rate = m["rate_schedule"]["measure"]
    burst = m.get("burst_rate") or rate
    first = rate*(m["warmup_us"]//1000000+20)
    end = first+20*burst
    expected = rate*(m["warmup_us"]+m["measured_us"])//1000000 + (burst-rate)*20
    if len(rows) != expected or m["offered"] != expected:
        raise ValueError("missing requests")
    for i,r in enumerate(rows):
        offset = i*1000000//rate
        if first <= i < end:
            offset = m["warmup_us"]+20000000+(i-first)*1000000//burst
        elif i >= end:
            offset = m["warmup_us"]+40000000+(i-end)*1000000//rate
        if (int(r["id"]) != i+1 or int(r["scheduled_us"]) != offset or
                r["phase"] != ("warmup" if offset < m["warmup_us"] else "measure")):
            raise ValueError("unexpected ID, phase or schedule")
        if r["outcome"] not in OUTCOMES or r["outcome"] in ("bridge_error","invalid","transport_error"):
            raise ValueError("invalid observation")
    if Counter(r["outcome"] for r in rows) != m["outcomes"]:
        raise ValueError("outcome counts disagree")
    measured = [r for r in rows if r["phase"] == "measure"]
    result = summarize(measured, m["measured_us"]/1000000)
    if result["outcomes"] != m["measured_outcomes"] or result["misses"] > .01:
        raise ValueError("measurement counts or generator invalid")
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    print(json.dumps(analyze(parser.parse_args().directory), indent=2))
