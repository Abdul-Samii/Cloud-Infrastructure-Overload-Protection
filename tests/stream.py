"""Black-box checks for the checked Linux stream binary (Python 3.9+)."""
import argparse
import os
from pathlib import Path
import select
import subprocess
import time

HERE = Path(__file__).resolve().parent
CASES = (
    ("0 1 1 0 0 1", "ACCEPT"),
    ("2 2 0 1 1 1", "FULL"),
    ("0 1 0 0 0 0", "EXPIRED"),
    ("1 2 8 4 4 1", "LATE"),
    ("0 0 5 1 1 1", "INVALID"),
)


def batch(exe, data, expected, status):
    run = subprocess.run([exe], input=data, stdout=subprocess.PIPE, timeout=5)
    if run.returncode != status or run.stdout != expected:
        raise AssertionError((data[:80], run.returncode, run.stdout[:200], expected))


def malformed(exe):
    batch(exe, (HERE / "protocol.in").read_bytes(),
          (HERE / "protocol.out").read_bytes(), 1)
    batch(exe, b"", b"", 0)
    batch(exe, b"13 0 1 1 0 0 0", b"13 INVALID\n", 1)
    batch(exe, b"18446744073709551615 0 1 1 0 0 0\n",
          b"18446744073709551615 ACCEPT\n", 0)
    for bad in (b"", b" ", b"-1", b"7x", b"18446744073709551616"):
        batch(exe, bad + b"\n9 0 1 1 0 0 0\n", b"0 INVALID\n", 1)
    short = b"8 0 1 1 0 0 0\n"
    limit = b"0" * (160 - len(short)) + short
    batch(exe, limit, b"8 ACCEPT\n", 0)
    for bad in (b"0" + limit, b"8 " + b"9" * 65536 + b"\n",
                b"8\n", b"8 0 1 1 0 0 0 \n", b"8 0 1 1 0 0 0\r\n",
                b"8 0 1 1\t0 0 0\n", b"8 0 1 1 0 0 \xff\n"):
        batch(exe, bad + short, b"8 INVALID\n8 ACCEPT\n", 0)
    print("Record boundaries, malformed input, recovery and terminal errors passed")


def exchange(child, request, expected):
    start = time.perf_counter_ns()
    child.stdin.write(request)
    child.stdin.flush()
    reply = bytearray()
    while not reply.endswith(b"\n"):
        left = 2 - (time.perf_counter_ns() - start) / 1e9
        if left <= 0 or not select.select([child.stdout], [], [], left)[0]:
            raise TimeoutError(request)
        chunk = os.read(child.stdout.fileno(), 161 - len(reply))
        reply.extend(chunk)
        if not chunk or len(reply) > 160 or not expected.startswith(reply):
            raise AssertionError((request, bytes(reply), expected))
    if reply != expected:
        raise AssertionError((request, bytes(reply), expected))
    return time.perf_counter_ns() - start


def ordered(exe):
    with subprocess.Popen([exe], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          bufsize=0) as child:
        try:
            child.stdin.write(b"41 0 1 ")
            exchange(child, b"1 0 0 0\n", b"41 ACCEPT\n")
            exchange(child, b"42 1 1 0 0 0 0\n", b"42 FULL\n")
            print("Two ordered replies before EOF", flush=True)
            samples = []
            for seq in range(10000):
                fields, reason = CASES[seq % len(CASES)]
                ident = seq + 43
                samples.append(exchange(child, f"{ident} {fields}\n".encode(),
                                        f"{ident} {reason}\n".encode()))
            child.stdin.close()
            if child.wait(timeout=2) != 0 or child.stdout.read(1):
                raise AssertionError("unexpected exit or trailing output")
        finally:
            if child.poll() is None:
                child.kill()
                child.wait()
    samples.sort()
    print("10000 ordered exchanges, round trip in us (nearest rank)")
    for p in (50, 95, 99, 100):
        print(f"p{p} {samples[p * 100 - 1] / 1000:.3f}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("executable", type=Path)
    exe = parser.parse_args().executable.resolve()
    ordered(exe)
    malformed(exe)
