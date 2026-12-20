# Draft run format

Store one manifest.json and requests.csv per run under runs/. Use a fresh
directory per run. Omit host names, account names and credentials.

Manifest fields (required)

- Strings for run_id, revision, machine_class, os, scenario, hypothesis,
  policy (A/B/C/D), bridge_mode, work_mode and exit_state.
- Objects for binary_digests, toolchains, limits (including workers, queue
  capacity, CPU and memory), estimator and rate_schedule (phase to requests/s).
- Integer seed, warmup_us and measured_us. Array of strings invalid_reasons.

CSV header, one row per scheduled arrival including generator misses

```csv
id,phase,class,scheduled_us,sent_us,deadline_us,received_us,admitted_us,start_us,finish_us,wait_estimate_us,service_estimate_us,busy_us,queue_depth,ipc_us,http_status,reason,canceled,outcome
```

Use unique unsigned integer ids. Phase is warmup or measure. Class is cheap
or expensive. Scheduled, sent, deadline and received offsets share the
client monotonic origin. Admitted, start and finish share the server
origin. Never subtract across origins. Other microsecond fields are
durations. Leave unavailable fields empty. Zero is observed data.
Use integer depth and HTTP status, boolean canceled and a reason string.

Assign one outcome per id from generator_miss, on_time, late, rejected,
invalid, canceled, timeout, bridge_error or transport_error. A received
2xx at the deadline counts as on_time. Keep server cancellation independent
of client outcome. Reconcile ids against the schedule. Invalidate missing
or duplicate outcomes, bridge failures, unexpected server exits and
generator misses above 1%. Retain invalid runs with reasons.
