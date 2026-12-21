# Paired evaluation

Use the [calibration build instructions](README.md) to rebuild the Go
programs with the evaluation flags. Retain the checked stream and echo
executables. The runner requires the frozen host characteristics and
child hashes. Keep one dedicated VM for the full comparison. Budget
20 hours of measured runs including warm-up, plus pilots, draining,
analysis and possible interruptions. Check storage and runtime limits.

```bash
python3 -m unittest discover -s experiments
go test -race ./...
python3 experiments/check_freeze.py experiments/frozen.json
python3 experiments/evaluate.py --out runs/matrix --revision "$(git -C . rev-parse HEAD)" --minutes 1400
python3 experiments/verify_runs.py runs/matrix
python3 experiments/report.py runs/matrix results/evaluation --verify
```

A clean checkout gives an unambiguous revision label. Preserve runs/
privately. Keep the same revision label for a resume. Only one runner
may use the port or write the directory. The minute budget applies per
invocation. PAUSED indicates a batch boundary. A failed cell stops the
batch. Inspect the failed manifest and failure JSON, check that the port
is free and correct infrastructure issues before repeating the same
command with a fresh time allowance. Existing successful cells must
retain their original manifest and CSV hashes. Incomplete directories
consume an attempt. A cell allows three attempts. A changed boot, host,
freeze, runner, analysis core or binary requires a fresh directory.
Only COMPLETE followed by a successful audit establishes coverage.
The report lists missing cells and returns nonzero for partial data.

## Design

Each workload starts with four short pilots using calibration seed 5.
For each of ten held-out seeds 101–110, run four policies in a seeded
shuffle within each of twelve scenarios. All policies use a fresh server,
eight workers and two Go execution slots. A uses FIFO at 128 waiting
slots. B uses the tuned static limit. C uses the checked predictor.
D uses B's limit with the checked echo child. Both children use the
same 250 ms watchdog. Measure all IPC and scheduling costs directly.
A and B use no child. The proof covers the numeric admission snapshot.
It cannot guarantee prediction quality or client deadlines.

Use one stationary run each at 50, 80, 95, 125 and 200 percent of
capacity. Round offered rates to nearest integer with ties to even.
Except where specified, the class draw is equiprobable, the budget is
250 ms and costs are fixed by the calibrated class. Generate the full
arrival sequence before sending. A fresh seed-specific PRNG reproduces
arrival classes across policies. Hash scheduled offsets and classes
and check deadlines separately. Never pace arrivals by completions.

- Burst uses 50 percent during warm-up, then 50, 200 and 50 percent
  for 20 seconds each. Count client on-time receipts in one-second
  bins for measured arrivals and sample median depth by scheduled bin.
  Report seconds after the burst through the third consecutive bin
  with goodput at least 95 percent of the pre-burst mean and depth
  within two slots of the pooled pre-burst median. Mark unrecovered
  runs censored at 20 seconds. Observed recovery means omit them.
- Slowdown holds 80 percent load. Work scheduled in measured seconds
  [20,40) takes three times the usual timer duration or CPU iterations.
  The worker reads this marker only during execution. Predictions have
  no access to the marker or future class costs.
- The other five runs use 125 percent load. One draws cheap requests
  with probability 0.8. Two change only the deadline to 100 or 500 ms.
  Two multiply predicted wait and service by 0.5 or 2, truncating to
  whole microseconds with service at least one. Actual work, EWMA
  updates and margin stay fixed. The standard 125 percent run is the
  shared reference for these variations.

## Reading the report

Each CSV mean gives equal weight to seeds. Latencies and errors are
microseconds. The p99 summary averages per-run quantiles. Worker waste,
success and timeout values are fractions. CPU is whole-service seconds
and RSS is KiB as detailed in the [schema](schema.md). Comparisons CA,
CB and DB subtract the second policy from the first. DB estimates the
effect of adding the echo path including scheduling. Never deduct it
from C. Resample whole paired differences with replacement 10,000
times with seed 707. Use nearest-rank 2.5 and 97.5 percentiles for
absolute differences. Report the ratio of mean difference to mean
control separately. A zero denominator is undefined. Missing metrics
drop the entire pair for that metric. One pair has no interval.

Choose the higher mean goodput native control per scenario, ties to A.
This data-dependent selection can favor the baseline. Intervals for
each fixed comparison are descriptive and unadjusted for selection or
multiple comparisons. At 125 and 200 percent look for at least 10 percent
more goodput and 20 percent less waste. At 50 percent tolerate at most
5 percent higher successful p95 and CPU, and one percentage point lower
success. Flag any class losing over five points against either baseline.
A point estimate crossing a threshold alone cannot establish significance.

## Short pilot

To run one measured seed (101) and smoke seed 5 without changing the
duration or the policy order, use a fresh directory and the pilot flag.
Allow about two hours plus overhead when starting from scratch.

```bash
python3 experiments/evaluate.py --pilot --out runs/pilot --revision "$(git -C . rev-parse HEAD)" --minutes 150
python3 experiments/verify_runs.py runs/pilot --pilot
python3 experiments/report.py runs/pilot results/pilot --verify --pilot
```

With the same checkout, revision, binaries and boot, dropping the pilot
flag on the same directory fills the remaining 864 cells. Do not mix
pilot and full output directories. A pilot is a descriptive check of all
scenarios. It cannot provide paired uncertainty estimates. Scope and
coverage are reported separately from the full evaluation.
