"""Synthetic selection cases with no VM or policy binary required."""
import unittest

from calibrate import CAPS, capacity, choose
from check_freeze import check


class SelectionTests(unittest.TestCase):
    def test_capacity_brackets(self):
        for mode, threshold in (("wait", 117), ("cpu", 9)):
            observed = set()

            def probe(rate):
                observed.add(rate)
                return rate <= threshold

            self.assertEqual(capacity(probe, mode), threshold)
            self.assertIn(threshold + 1, observed)
        with self.assertRaises(RuntimeError):
            capacity(lambda rate: False, "cpu")

    def test_eligibility_and_tie(self):
        scores = {cap: {"normal": [1, 1, .99], "overload": [8, 8, 8]} for cap in CAPS}
        scores[1] = {"normal": [1, 1, .98], "overload": [10, 10, 10]}
        self.assertEqual(choose(scores), 4)
        selection = dict(c0=8, normal=4, overload=10, static_cap=4,
                         scores={str(k): v for k, v in scores.items()},
                         grid={"8": dict(passed=True, success=[1]*3, depth_growth=[2]*3),
                               "9": dict(passed=False, success=[1]*3, depth_growth=[2, 2, 3])})
        check(selection)
        selection["static_cap"] = 8
        with self.assertRaises(ValueError):
            check(selection)
        selection["static_cap"] = 4
        selection["grid"]["9"]["depth_growth"] = [0]*3
        with self.assertRaises(ValueError):
            check(selection)
