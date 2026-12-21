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
id,phase,class,scheduled_us,sent_us,deadline_us,received_us,admitted_us,start_us,finish_us,wait_estimate_us,service_estimate_us,busy_us,queue_depth,ipc_us,http_status,reason,canceled,outcome,policy_reply,snapshot_depth,remaining_us,policy_sent_us,wait_error_us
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

For C and D, policy_sent_us is the server offset at snapshot capture.
The fields snapshot_depth, remaining_us, wait_estimate_us and
service_estimate_us, together with id and the manifest capacity and
margin, reconstruct the numeric request. policy_reply holds the validated
reply token for this ID. For example, ACCEPT can be followed by a final
CANCELED if the deadline expires. queue_depth is the server depth at the
reservation or denial. ipc_us includes exchange scheduling, serialization,
the pipe round trip and reply checking. For started jobs wait_error_us is
start_us minus admitted_us minus wait_estimate_us. Positive means actual
queue delay exceeded the estimate. Canceled work is retained in the data
but excluded from service-time updates.

HTTP 429 covers FULL, LATE and EXPIRED. Use reason to separate them from
one another. The client outcome late instead means a successful response
received after its deadline. HTTP 502 maps to bridge_error. A child fault
invalidates the entire run even when individual clients time out first.

## Calibration extensions

The runner adds machine details (OS, kernel, architecture, RAM bytes,
CPU affinity count and ancestor cgroup limits). An explicit max means
unlimited at that level. Unavailable limits remain unknown. In limits,
cpu_units is zero for timer work or the number of fixed computation
chunks for cheap work. Expensive CPU jobs use five times that count.

server_exit and generator_exit record process status. requests_sha256
covers the exact CSV bytes. On Linux, service_cpu_seconds is user plus
system time from wait4 for the server including reaped children, startup,
warm-up and shutdown. service_peak_rss_kib is the largest individual
resident high-water mark reported there. It does not sum concurrent
processes. Both exclude the independent generator.

Each workload selection contains the FIFO grid with per-seed success and
depth growth, the static cap scores (normal success and overload goodput
in requests/s), capacity c0 in requests/s, selected static_cap, cpu_units,
prior_us and margin_us. Arrays follow calibration seed order 1, 2, 3.

## Evaluation extensions

The manifest adds burst_rate (zero disables the middle rate), mixed
and slowdown flags. In burst runs rate_schedule.measure gives the outer
rate. The middle rate applies to measured seconds [20,40). With slowdown
enabled the same interval triples work by scheduled arrival offset.
For C and D estimator.scale_percent applies to the two estimates sent
over the pipe. The CSV stores the scaled values.

matrix.json lists the ordered cells and freeze and runner SHA-256 digests.
Each successful cell has a JSON summary with its plan, attempt directory,
metrics and SHA-256 digests of the CSV, manifest and paired schedule.
The schedule digest covers one decimal scheduled_us,class line per
arrival including warm-up, UTF-8 with LF. Burst summaries include 60
depth and receipt bins, recovery duration and censoring. Failed attempts
keep their directories when available and a separate failure record.
