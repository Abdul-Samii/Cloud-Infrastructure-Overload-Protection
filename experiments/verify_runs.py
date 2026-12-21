"""Recompute the aggregate evidence from private CSVs after evaluation."""
import argparse
import hashlib
import json
from pathlib import Path
from report import records, group
from calibrate import sha


def verify(root, pilot=False):
    plan = json.loads((root / "plan.json").read_text())
    for name, digest in plan["scripts"].items():
        if sha(Path(__file__).with_name(name)) != digest:
            raise ValueError("calibration or analysis source changed")
    if json.loads((root / "matrix.json").read_text())["runner"] != sha(
        Path(__file__).with_name("evaluate.py")
    ):
        raise ValueError("runner source changed")
    rows = list(records(root, True))
    _, missing = group(rows, pilot)
    digest = hashlib.sha256(
        json.dumps(rows, sort_keys=True, allow_nan=False).encode()
    ).hexdigest()
    print("verified", len(rows), "missing", len(missing), "summary_sha256", digest)
    if missing:
        raise SystemExit(1)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--pilot", action="store_true")
    args = p.parse_args()
    verify(args.root, args.pilot)
