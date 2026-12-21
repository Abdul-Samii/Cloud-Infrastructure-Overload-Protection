"""Linux-only checks with real checked children. Run via tests/live.sh."""
import csv
import hashlib
import http.client
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import time
from contextlib import contextmanager

ROOT = Path(sys.argv[1])
PORT = int(os.environ.get("PORT", "18081"))
ADDR = f"127.0.0.1:{PORT}"
BIN = Path("policy/bazel-bin")


def request(method, path, headers=None):
    conn = http.client.HTTPConnection("127.0.0.1", PORT, timeout=4)
    try:
        conn.request(method, path, headers=headers or {})
        response = conn.getresponse()
        return response.status, response.read()
    finally:
        conn.close()


def work(ident, budget=250000):
    return request("POST", "/work", {"X-ID": str(ident), "X-Class": "cheap",
                                     "X-Budget-Us": str(budget)})[0]


def report():
    until = time.monotonic() + 6
    while time.monotonic() < until:
        status, body = request("GET", "/report")
        if status == 200:
            return json.loads(body)
        assert status == 409, status
        time.sleep(0.01)
    raise TimeoutError("server did not drain")


def children(pid):
    result = set()
    for task in Path(f"/proc/{pid}/task").iterdir():
        try:
            result.update(map(int, (task / "children").read_text().split()))
        except FileNotFoundError:
            pass
    return result


@contextmanager
def server(policy, cap, workers=8, prior=60000):
    name = "stream" if policy == "C" else "echo"
    child = BIN / name / name
    cmd = [ROOT / "server", "-addr", ADDR, "-policy", policy, "-cap", str(cap),
           "-workers", str(workers), "-prior-us", str(prior), "-child", child]
    proc = subprocess.Popen(cmd, env=dict(os.environ, GOMAXPROCS="2"),
                            stderr=subprocess.PIPE, text=True)
    try:
        import select
        if not select.select([proc.stderr], [], [], 5)[0]:
            raise TimeoutError("server startup")
        line = proc.stderr.readline()
        assert "listening on" in line, line
        pid, = children(proc.pid)
        initial = report()
        assert initial["PolicyDigest"] == hashlib.sha256(child.read_bytes()).hexdigest()
        assert not initial["BridgeError"]
        yield pid
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
            raise
        assert proc.returncode == 0, proc.stderr.read()
        proc.stderr.close()
    assert not Path(f"/proc/{pid}").exists(), "orphan child"


def burst(policy, cap):
    # Hold the only worker with expensive jobs. Use a small prior to force
    # pressure on the waiting bound independently of prediction quality.
    with server(policy, cap, workers=1, prior=1) as pid:
        sockets = []
        try:
            for i in range(160):
                s = socket.create_connection(("127.0.0.1", PORT), timeout=7)
                sockets.append(s)
                s.sendall((f"POST /work HTTP/1.1\r\nHost: {ADDR}\r\nX-ID: {i+1}\r\n"
                           "X-Class: expensive\r\nX-Budget-Us: 3000000\r\n"
                           "Content-Length: 0\r\nConnection: close\r\n\r\n").encode())
            for s in sockets:
                reply = http.client.HTTPResponse(s)
                reply.begin()
                assert reply.status in (204, 408, 429)
                reply.read()
        finally:
            for s in sockets:
                s.close()
        r = report()
        events = r["Events"]
        assert not r["BridgeError"] and r["PeakRunning"] == 1
        assert r["PeakWaiting"] == cap, r["PeakWaiting"]
        assert len(events) == 160 and {e["ID"] for e in events} == set(range(1,161))
        assert any(e["Reason"] == "FULL" for e in events)
        for e in events:
            assert 0 <= e["Depth"] <= cap
            assert e["Decision"] in (("ACCEPT","FULL","LATE","EXPIRED") if policy=="C" else ("ECHO",))
        assert Path(f"/proc/{pid}").exists()
        print(policy, "160-request burst, peak waiting", cap)


def smoke(policy, cap):
    with server(policy, cap):
        out = ROOT / policy
        subprocess.run([ROOT / "load", "-addr", ADDR, "-out", out, "-seed", "1",
                        "-rate", "200", "-seconds", "3", "-warmup", "1"], check=True, timeout=20)
        m = json.loads((out / "manifest.json").read_text())
        assert not m["invalid_reasons"] and m["offered"] == 800
        assert m["binary_digests"]["child"] == report()["PolicyDigest"]
        with (out / "requests.csv").open(newline="") as f:
            rows = list(csv.DictReader(f))
        assert len(rows)==800 and {int(r["id"]) for r in rows}==set(range(1,801))
        for r in rows:
            if r["outcome"]=="generator_miss":
                continue
            assert r["policy_reply"] in (("ACCEPT","FULL","LATE","EXPIRED") if policy=="C" else ("ECHO",))
            assert int(r["ipc_us"]) >= 0 and int(r["service_estimate_us"]) > 0
            if r["start_us"]:
                assert int(r["wait_error_us"]) == int(r["start_us"])-int(r["admitted_us"])-int(r["wait_estimate_us"])
        return [(r["class"],r["scheduled_us"]) for r in rows]


with server("C",128) as pid:
    assert work("-1")==400
    assert work(41,10000)==429 and work(42)==204
    r=report()
    assert [(e["ID"],e["Decision"]) for e in r["Events"]]==[(41,"LATE"),(42,"ACCEPT")]
    print("C HTTP -> Rattle -> HTTP: 41 LATE, 42 ACCEPT")
    os.kill(pid,signal.SIGKILL)
    assert work(43)==502 and work(44)==502
    r=report()
    assert r["BridgeError"] and all(e["Admitted"]==-1 for e in r["Events"][-2:])
    print("Child termination latched, no fallback")
with server("C",128) as pid:
    os.kill(pid, signal.SIGSTOP)
    assert work(45, 1000000) == 502
    failure = report()
    assert failure["BridgeError"] and failure["Events"][0]["Admitted"] == -1
    assert work(46) == 502
    print("Stopped child timed out and failed closed")
burst("C",128)
burst("D",4)
assert smoke("C",128)==smoke("D",4)
print("Live smoke passed, paired arrivals and child cleanup verified")
