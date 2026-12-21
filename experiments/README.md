# Calibration

Use a dedicated Linux x86-64 VM with cgroup v2, Go 1.22 or later,
Python 3.10+ and the [pinned Rattle toolchain](../docs/bootstrap.md).
Run from the repository root. Calibration takes several hours. It uses
one server and one independent load process at a time on 127.0.0.1:18106.

## Build and run

Set RATTLE to the absolute path of the bootstrapped rattle directory.
Build both children using the checked targets. Keep the same binaries
throughout calibration and evaluation.

```bash
python3 -m unittest discover -s experiments
go test -race ./...
mkdir -p bin
go build -o bin/server ./cmd/server
go build -o bin/load ./cmd/load
(cd policy && bazel build --override_module="rattle=$RATTLE" //stream:stream //echo:echo)
cp policy/bazel-bin/stream/stream policy/bazel-bin/echo/echo bin/
python3 experiments/calibrate.py --out runs/calibration --revision "$(git -C . rev-parse HEAD)" --minutes 270
```

Use a clean checkout for revision labels. The runner also records binary
hashes, host characteristics and local script hashes. Use a fresh directory
for any change in host, boot, scripts, revision or binary. If a batch stops,
review its last error and check that no server remains on the port. Repeat
the invocation on the same host to reuse complete cells after checking
their CSV hashes. The minute limit applies to each invocation. A missing
freeze file means calibration has not finished.

## Selection rules

1. Run timer work first, then calibrate CPU work independently. Timer
   classes wait for 20 or 100 ms. For CPU work, time seven isolated
   1,024-chunk loops, take their median duration and choose a whole chunk
   count targeting 20 ms. Expensive work uses five times that count. Each
   chunk performs 16,384 dependent unsigned arithmetic iterations.
   Cancellation is checked between chunks. Measured jobs always use fixed
   iteration counts regardless of scheduling delays.
2. Run two short smoke passes per control using seeds 4 and 5, one second
   of warm-up and three seconds of measurement. All subsequent cells use
   15 seconds of warm-up and 60 seconds of measurement. Each starts a new
   server with eight workers, GOMAXPROCS=2 and a 250 ms budget.
3. Estimate capacity using only A. Start at 100 requests/s for timer work
   or 16 for CPU, step up by 20 or 8, then bisect at integer rates until
   the passing and failing rates are adjacent. Each rate must pass all
   three seeds 1–3. Each needs at least 99% on-time success with mean
   sampled queue depth in the final sixth at most two slots above the
   first sixth. This tolerance allows short-lived fluctuations. The result
   is the largest passing rate tested within a monotone bracket.
4. For B, shuffle the seven caps per seed (1–3). Require 99% on-time
   success for every seed at 50% of capacity. Select the eligible cap
   with highest mean on-time goodput at 125%, breaking ties toward the
   smaller cap. D uses the same limit. Round rates to the nearest integer
   with ties to even.
5. Set the shared initial class estimate to the mean worker busy time for
   completed FIFO jobs at capacity. For C use seed 4 at 125% with a
   provisional 5 ms margin. Set the final margin to the nonnegative part
   of the 95th percentile of signed wait error among started jobs.
   Canceled or rejected requests without a start have no observed wait.
   This calibration can be biased by censoring. Validate all four policies
   on seed 5 at 125%. Reserve seeds 101–110 for evaluation.

## Audit an individual run

```bash
python3 experiments/metrics.py runs/calibration/wait-capacity-A-128-1-100-1
```

See the [data schema](schema.md). Success includes only a 2xx received by
the client deadline. Goodput divides that count by measured seconds. The
success denominator includes every offered arrival. Nearest-rank successful
and rejected latencies start at scheduled arrival. Wasted work divides
worker time on all unsuccessful or late requests by total worker time.
Undefined ratios and quantiles are null. The analysis checks IDs, schedule,
phase, outcome totals and generator misses. Invalid attempts remain on
disk. Repeated invalid measurements stop the sweep, as do generator
saturation and bridge errors.

The raw directory includes the plan, capacity grids, selection records,
individual manifests, request CSVs and metric summaries. Keep it private.
Only the aggregate frozen settings and selection evidence belong in the
public tree. A freeze defines the next experiment, not evidence that the
predictive policy outperforms either baseline.

## Verify the selection

After both workloads finish, recompute the capacity bracket, normal-load
eligibility and static cap from the aggregate data.

```bash
python3 experiments/check_freeze.py runs/calibration/frozen.json
```

This check cannot establish raw row integrity or reconstruct the fitted
prior and margin. Keep the run directory for those checks. A policy timeout
invalidates a run even when the reply is correct. Inspect the failed
manifest before resuming. Keep the invalid attempt and report it alongside
any successful retry.

## IPC timeout amendment

During initial CPU calibration at 32 requests/s, the checked controller
exceeded the default 50 ms IPC watchdog twice on seed 4 during warm-up.
The first failing exchanges took 60.808 and 80.846 ms. These durations
include Go scheduling and pipe I/O. They cannot isolate child compute
time. Both runs failed closed and remain invalid.

The revised calibration explicitly sets a 250 ms watchdog for both C
and D, equal to the standard client budget. Client deadlines, cancellation,
the admission decision and the server default remain unchanged. A longer
watchdog can allow head-of-line blocking and more client timeouts before
a bridge failure. Count these costs in full. Use the same watchdog for
both IPC controls in subsequent comparisons.

For the amendment we retained the 133 distinct native runs from the same
boot after checking the plan, binary identities, work units and CSV hashes.
The runner rechecks schedules and outcomes, and repeats all C and D cells
in a separate directory. A fresh run uses the revised settings directly.
Count distinct run directories. The runner reads three FIFO results per
workload twice to fit the service prior.

## Frozen calibration

The [aggregate configuration](frozen.json) records 149 distinct valid
runs in the revised study, including 16 smoke tests across the two
workloads. No scheduled arrivals were missed. The revision label identifies
the base commit plus local changes. Use the included binary hashes for
exact artifact identification.

| Workload | FIFO requests/s | Static queue slots | Initial service (µs) | Wait margin (µs) |
| --- | ---: | ---: | ---: | ---: |
| Waiting | 121 | 8 | 60,478 | 0 |
| CPU | 26 | 128 | 69,997 | 20,146 |

CPU work uses 1,021 chunks for cheap jobs and 5,105 for expensive jobs.
The selected CPU cap equals FIFO's full queue. The zero waiting margin
comes from clipping the fitted percentile. Neither result establishes
a performance advantage. Evaluation seeds remain unused.

```bash
python3 experiments/check_freeze.py experiments/frozen.json
```
