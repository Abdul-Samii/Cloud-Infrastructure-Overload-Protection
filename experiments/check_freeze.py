"""Recompute the aggregate selection without access to private run data."""
import json
import math
import sys
from pathlib import Path
from statistics import mean


def triple(values, low=-math.inf, high=math.inf):
    if len(values) != 3 or not all(math.isfinite(x) and low <= x <= high for x in values):
        raise ValueError("expected three finite calibration measurements in range")
    return values


def check(selection):
    grid = selection["grid"]
    passing = []
    for rate, row in grid.items():
        success = triple(row["success"], 0, 1)
        growth = triple(row["depth_growth"], -128, 128)
        passed = min(success) >= .99 and max(growth) <= 2
        if row["passed"] != passed:
            raise ValueError(f"inconsistent FIFO verdict at {rate}")
        if passed:
            passing.append(int(rate))
    c0 = max(passing)
    if c0 != selection["c0"] or str(c0 + 1) not in grid:
        raise ValueError("incomplete or inconsistent capacity bracket")
    if (selection["normal"], selection["overload"]) != (max(1, round(c0 * .5)), round(c0 * 1.25)):
        raise ValueError("incorrect tuning rates")
    eligible = []
    for cap in (1, 4, 8, 16, 32, 64, 128):
        scores = selection["scores"][str(cap)]
        goodput = mean(triple(scores["overload"], 0, selection["overload"]))
        if min(triple(scores["normal"], 0, 1)) >= .99:
            eligible.append((goodput, -cap))
    if -max(eligible)[1] != selection["static_cap"]:
        raise ValueError("incorrect cap selection")


if __name__ == "__main__":
    config = json.loads(Path(sys.argv[1]).read_text())
    if [s["mode"] for s in config["selected"]] != ["wait", "cpu"]:
        raise ValueError("expected waiting and CPU calibrations")
    for selection in config["selected"]:
        check(selection)
        print(selection["mode"], selection["c0"], "requests/s, cap", selection["static_cap"])
