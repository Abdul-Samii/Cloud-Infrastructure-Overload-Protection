"""Small synthetic fixtures, no measurements or checked child needed."""
import json
import tempfile
import unittest
from pathlib import Path
from evaluate import FREEZE, matrix, label, recovery
from report import group, paired, report


def sample(recover=True):
    return [
        dict(
            scheduled_us=str(t * 1000000),
            received_us=str(t * 1000000 + 100),
            queue_depth="1" if t < 20 or recover and t >= 41 else "8",
            outcome="on_time",
        )
        for t in range(60)
    ]


class Evaluation(unittest.TestCase):
    def test_matrix(self):
        cells = list(matrix(json.loads(FREEZE.read_text())))
        self.assertEqual(len(set(map(label, cells))), 968)
        self.assertEqual(sum(c["seconds"] == 60 for c in cells), 960)
        for i in range(0, len(cells), 4):
            block = cells[i : i + 4]
            self.assertEqual(set(c["policy"] for c in block), set("ABCD"))
            for key in (
                "seed",
                "mode",
                "rate",
                "burst",
                "units",
                "budget",
                "scale",
                "scenario",
            ):
                self.assertEqual(len({c[key] for c in block}), 1)
        self.assertNotEqual(
            [c["policy"] for c in cells[:4]], [c["policy"] for c in cells[4:8]]
        )

    def test_recovery(self):
        self.assertEqual(recovery(sample(), 0)["recovery_s"], 4)
        self.assertTrue(recovery(sample(False), 0)["censored"])
        rows = sample()
        rows[43]["outcome"] = "timeout"
        self.assertEqual(recovery(rows, 0)["recovery_s"], 7)

    def test_pairs(self):
        a = paired([(4, 2), (5, 3), (None, 2)])
        self.assertEqual((a["n"], a["delta"], a["low"], a["high"]), (2, 2, 2, 2))
        self.assertIsNone(paired([(1, 0)])["relative"])
        self.assertIsNone(paired([])["delta"])
        b = paired([(2, 1), (4, 1)])
        self.assertEqual((b["low"], b["high"]), (1, 3))

    def test_incomplete(self):
        cells = list(matrix(json.loads(FREEZE.read_text())))
        rows = [dict(cell=c, metrics={"schedule": "a"}) for c in cells[:2]]
        with tempfile.TemporaryDirectory() as d:
            self.assertEqual(len(report(rows, Path(d))), 966)
        with self.assertRaises(ValueError):
            group(rows + rows)
        rows[1]["metrics"]["schedule"] = "b"
        with self.assertRaises(ValueError):
            group(rows)

    def test_pilot_report(self):
        rows = []
        for c in matrix(json.loads(FREEZE.read_text())):
            if c["seed"] not in (5, 101):
                continue
            metrics = dict(
                schedule="paired",
                goodput=4 if c["policy"] == "A" else 3,
                class_success={"cheap": 1.0, "expensive": 0.5},
                cpu=2,
                success=0.75,
                waste=0.2,
                success_us={"p95": 2, "p99": 3},
            )
            if c["burst"]:
                metrics.update(recovery(sample(), 0))
            rows.append(dict(cell=c, metrics=metrics))
        self.assertEqual(len(rows), 104)
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            self.assertEqual(report(rows, root, True), [])
            self.assertIn("Counterexample", (root / "README.md").read_text())
            self.assertEqual(len(list(root.glob("*.svg"))), 12)
            self.assertEqual(len(group(rows)[1]), 864)
