# Admission stream v1

The [adapter](../policy/wire/src/lib.rt) reads snapshots from stdin.
It flushes one response per record on stdout and keeps no queue state.
The caller owns reservations and supplies a fresh snapshot each time.

## Run on Linux

Complete the [toolchain setup](bootstrap.md) and set `RATTLE` to the
absolute path of the bootstrapped checkout's `rattle` directory. From
the project root, run

```bash
(cd policy && bazel build --override_module="rattle=${RATTLE:?set RATTLE first}" //stream:stream)
printf '41 3 4 19 9 7 3\n42 3 4 18 9 7 3\n' | policy/bazel-bin/stream/stream
python3 tests/stream.py policy/bazel-bin/stream/stream
```

The example prints `41 ACCEPT` and `42 LATE`. The two snapshots differ by
one microsecond. The Python 3.9+ harness checks two replies before EOF,
then measures 10,000 sequential exchanges with one outstanding request
and a two-second response deadline. It checks every ID and reason, exit
status, malformed records and the exact output of [the batch](../tests/protocol.in).

## Wire format

The stream and echo programs share the same decoder, ID formatting and
flush path. The stream calls the admission function. For control D, the
echo program returns `id ECHO` on a syntactically valid numeric record.
Only the [static control](live.md) may use ECHO. It is never a policy decision.


Use unsigned ASCII decimal integers in the range 0 through 2⁶⁴−1.
Separate fields with one space. End each line with LF. The 160-byte limit
includes LF. Leading zeros are allowed. Responses use canonical decimal IDs.

    id queued capacity remaining_us wait_us service_us margin_us
    id reason

| First matching condition | Reason | Next modeled depth |
|---|---|---|
| Invalid record, zero capacity or queued above capacity | INVALID | unchanged |
| Queue full | FULL | unchanged |
| No remaining budget | EXPIRED | unchanged |
| Wait + service + margin exceeds remaining budget | LATE | unchanged |
| Otherwise, including positive exact fit | ACCEPT | queued + 1 |

A readable ID survives a malformed later field. The adapter drains an
overlong line through LF using fixed storage and resumes at the next
record. An unreadable ID emits `0 INVALID` and terminates with exit 1.
EOF between records exits 0. EOF inside a record emits INVALID and exits
1, even for an otherwise valid record. Treat any unexpected exit, I/O
failure, mismatch, malformed response or timeout as a failed run.

## Evidence and limits

The [pure decision](../policy/admission/src/lib.rt) uses guarded subtraction.
Its total contracts classify invalid and valid snapshots separately.
Acceptance implies free capacity, positive time and a fitting
[unbounded sum](../policy/admission/specs/Lib.antt). The converse and
positive exact fit are also checked. Acceptance increments depth by one
within capacity. Every other result leaves depth unchanged, even for an
invalid snapshot. Changing the final margin comparison from `>` to `>=`
in an isolated copy caused the checker to reject both acceptance and
exact-fit obligations.

The executable uses Rattle's Rust dialect for I/O and calls the same
checked decision. Parser behavior, termination on bad input and flushing
are tested properties. The contracts do not prove the wire format, Go
queue behavior, estimate accuracy or actual completion times.

The checked stream target received a verdict without project-defined
axioms, foreign dependencies or proof exclusions. Upstream core, alloc
and std declare partial theorem exclusions via `unproved`. The pinned
[build rules](https://github.com/anthropics/rattle/blob/3237c1496bb7566637d2bacf51c67d8c984d4e56/rattle/bazel/proofs.bzl)
require coverage for code needed by the verdict. This does not certify
every upstream module. Trust includes AnTT, the compiler and driver,
library contracts, machine models, Bazel and caches. See the upstream
[threat model](https://github.com/anthropics/rattle/blob/3237c1496bb7566637d2bacf51c67d8c984d4e56/rattle/docs/THREAT_MODEL.md).

One Linux x86-64 VM run (16 vCPUs, 62 GiB visible) measured 12.650 µs
median, 14.288 µs p95 and 19.344 µs p99. Nearest-rank timings include
Python pipe handling and reply validation and exclude process startup.
These are local smoke measurements. They cannot predict HTTP performance.
