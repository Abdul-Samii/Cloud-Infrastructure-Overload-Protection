import csv
import json
import tempfile
import unittest
from pathlib import Path
from metrics import analyze, summarize


def row(result, status, receipt, busy):
    return dict(id="1",phase="measure",scheduled_us="0",sent_us="0",deadline_us="100",
                received_us=str(receipt),busy_us=str(busy),http_status=str(status),
                outcome=result,reason="FULL" if result=="rejected" else "OK",
                queue_depth="0",wait_error_us="",**{"class":"cheap"})


class Metrics(unittest.TestCase):
    def test_exact_late_and_rejected(self):
        r=summarize([row("on_time",200,100,60),row("late",200,101,40),
                     row("rejected",429,10,0),row("generator_miss","","",0)],2)
        self.assertEqual((r["goodput"],r["success"],r["waste"]),(.5,.25,.4))
        self.assertEqual(r["success_us"]["p99"],100)
        self.assertEqual(r["rejection_us"]["p95"],10)
        self.assertIsNone(r["class_success"]["expensive"])

    def test_no_success(self):
        r=summarize([row("rejected",429,2,0)],1)
        self.assertIsNone(r["success_us"]["p50"])
        self.assertIsNone(r["waste"])
        self.assertEqual(r["goodput"],0)

    def test_contradiction(self):
        with self.assertRaises(ValueError):
            summarize([row("on_time",200,101,1)],1)

    def test_missing_and_duplicate(self):
        with tempfile.TemporaryDirectory() as tmp:
            d=Path(tmp)
            (d/"manifest.json").write_text(json.dumps(dict(exit_state="complete",invalid_reasons=[],
                offered=2,rate_schedule={"measure":2},measured_us=1000000,warmup_us=0)))
            r=row("on_time",204,10,5)
            for rows in ([r],[r,r]):
                with (d/"requests.csv").open("w") as f:
                    writer=csv.DictWriter(f,fieldnames=r)
                    writer.writeheader()
                    writer.writerows(rows)
                with self.assertRaises(ValueError):
                    analyze(d)


class Calibration(unittest.TestCase):
    def test_capacity(self):
        from calibrate import capacity
        for mode,limit in (("wait",129),("cpu",13)):
            tested=[]
            def run(rate):
                tested.append(rate)
                return rate<=limit
            self.assertEqual(capacity(run,mode),limit)
            self.assertIn(limit+1,tested)

    def test_cap_qualification_and_tie(self):
        from calibrate import CAPS,choose
        scores={cap:dict(normal=[.99]*3,overload=[42]*3) for cap in CAPS}
        scores[1]=dict(normal=[1,1,.98],overload=[100]*3)
        self.assertEqual(choose(scores),4)
        scores[8]["overload"]=[41,42,45]
        self.assertEqual(choose(scores),8)
