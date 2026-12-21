# One-seed evaluation

At twice the calibrated capacity, Rattle completed more requests on time
than either native queue. On the waiting workload it also widened the gap
between cheap and expensive requests. This pilot used one paired seed
(101) per scenario, so the results cannot show how repeatable the changes
are. The [tables and charts](pilot/README.md) include all four policies.

| Workload | Load | Strongest native (on time/s) | Rattle (on time/s) | Change |
|---|---:|---:|---:|---:|
| Waiting | 125% | 130.97 (B) | 138.90 | +6.1% |
| Waiting | 200% | 131.30 (B) | 175.12 | +33.4% |
| CPU | 125% | 27.33 (A) | 28.48 | +4.2% |
| CPU | 200% | 24.22 (B) | 30.10 | +24.3% |

## Trade-offs

- Both 125% runs fell short of the 10% goodput target. CPU worker waste
  fell from 34.9% to 23.1% at 125%, and from 86.4% to 63.6% at 200%.
  On waiting work B and C both recorded zero waste at those loads.
  Relative reduction from zero is undefined.
- At 200% waiting load Rattle completed 100% of cheap requests but only
  45.1% of expensive requests on time. B completed 54.2% and 54.3%.
  The expensive class lost 9.16 percentage points.
- With predictions halved at 125% waiting load, C fell to 89.57 on-time
  completions/s against B's 131.12. Doubling predictions on CPU work
  reduced C to 15.70 against 27.05 for either native queue.
- At 50% waiting load, success was unchanged and successful p95 rose by
  about 0.2%. Whole-service CPU time rose from 1.80 to 2.39 seconds
  against FIFO (+32.6%), missing the 5% overhead target.
- At 200% waiting load the echo path D delivered 130.93 on time/s versus
  B's 131.30. On CPU work it delivered 25.28 versus 24.22. These runs
  show no consistent throughput bottleneck from echo IPC, though CPU
  cost and scheduling still matter. No overhead was subtracted.
- All policies recovered in 3 seconds after the waiting burst and
  8 seconds after the CPU burst under the stated three-window rule.

## Coverage and audit

The original ten-seed plan was shortened for runtime during the first
seed. We retained the first seed in the planned order, all twelve
scenarios, both workloads and all four policies. The 96 measured runs
and eight smoke tests passed the raw audit with zero generator misses.
The other 864 measured cells were deferred. An interrupted start of
seed 102 was excluded. There are no confidence intervals for one pair.

Two CPU FIFO attempts at 200% load each had one timeout without a
matching server event out of 3,900 scheduled arrivals. Both failed the
integrity check. The third attempt passed unchanged. The invalid
attempts were retained separately. The pause between attempts and the
restriction to valid attempts may affect comparisons under heavy load.

The Go binaries were rebuilt from the evaluation changes on a83b35c.
The checked child binaries and calibration settings match the
[frozen configuration](../experiments/frozen.json). The runner added a
pilot selection switch after the waiting runs. All 52 waiting cells were
audited before reuse on the same VM. Raw requests remain local.

See the [method and raw audit commands](../experiments/evaluation.md).
To regenerate the report from sanitized per-run summaries alone, run
the following from the repository root. This checks pairing and coverage.
Rechecking individual request records requires the original run directory.

```bash
python3 experiments/report.py results/pilot/aggregates.json runs/rebuilt --pilot
```
