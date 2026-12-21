# Live Rattle admission

The Go service runs one policy per process. All four policies use the
same loopback HTTP endpoint, waiting queue and cancelable workers.

| Policy | Waiting cap | Decision |
|---|---:|---|
| A | 128 | Bounded FIFO |
| B | Configured | Static FIFO |
| C | 128 | Checked Rattle stream |
| D | Same as B | Static FIFO after a checked Rattle echo |

D uses the same estimator, request format, pipe handling and parser as C.
It measures the cost of this path with static admission. Echo and policy
computation differ, so D gives an approximate control for IPC overhead.

## Reproduce

On an isolated Linux x86-64 machine, follow the [bootstrap instructions](bootstrap.md).
Use Go 1.22+, Python 3.9+ and Bash. Set RATTLE to the absolute path of
the bootstrapped upstream rattle directory and run from the project root.

```bash
go vet ./...
go test -race ./...
bash tests/live.sh
```

The script builds both checked targets, then starts fresh loopback servers
on port 18081 (override with PORT). It uses Linux procfs to identify the
sole child, verifies its binary digest and deliberately terminates that
test child. It also checks two 160-request bursts and paired C/D smoke
schedules. The burst uses one worker, a 1 µs prior and expensive work to
force queue pressure. The paired run uses eight workers, 200 requests/s,
one second of warm-up and three seconds of measurement. Inspect the printed
run directory for [manifests and per-request CSV files](../experiments/schema.md).
The short runs exercise integration. They do not determine the best cap,
estimator settings or relative performance.

## Try one request

After the checked build, start C in one terminal.

```bash
GOMAXPROCS=2 go run ./cmd/server -policy C -child "$PWD/policy/bazel-bin/stream/stream"
```

In another terminal, try a 10 ms budget against the initial 60 ms estimate.

```bash
curl --noproxy '*' -i -X POST http://127.0.0.1:8080/work \
  -H 'X-ID: 41' -H 'X-Class: cheap' -H 'X-Budget-Us: 10000'
curl --noproxy '*' -s http://127.0.0.1:8080/report
```

Expect HTTP 429 and X-Reason LATE. The report pairs ID 41 with the
validated decision and the final outcome. Stop the server with Ctrl+C.
Use a fresh server before each generator run. For D, use the same cap as
B and the echo executable.

```bash
GOMAXPROCS=2 go run ./cmd/server -policy D -cap 4 -child "$PWD/policy/bazel-bin/echo/echo"
```

## Decision and failure boundaries

The queue owner takes a snapshot before sending. With an idle worker and
no waiting work, predicted wait is zero. Otherwise it divides estimated
queued work plus nonnegative remaining active work by worker count. Active
jobs use the estimate at dispatch minus elapsed time. Each class starts
at `-prior-us` (60000). A completed uncanceled sample receives weight 0.2
in that class's moving average, rounded to the nearest microsecond with
a one-microsecond floor. Canceled jobs are censored. Slow work can therefore
be underrepresented. The smoke margin is `-margin-us 5000`. These settings
are provisional.

Only one exchange can be outstanding. The unbuffered submission channel
and 512-connection ceiling bound pending HTTP work. While the child runs,
the owner continues processing worker completions and cancellations.
Depth can only decrease until the next reservation. D applies the fixed
limit at snapshot time. C requires a matching ACCEPT. Both recheck the
deadline before reservation and again at execution.

The [bridge](../internal/bridge/bridge.go) limits replies to 160 bytes and
uses a shared read/write timeout (`-ipc-us 50000`). A mismatch, invalid
reply, timeout or child exit permanently closes admission for that run.
The child is reaped, outstanding admitted work drains, and the server
remains available to report the error. New work receives HTTP 502. Stop
and restart for a fresh run. There is no retry or predictive fallback.
SIGTERM cancels active work and closes the pipes. The checked children
read stdin until EOF if the parent disappears.

Use only the two freshly built programs for `-child`. A digest identifies
the selected executable but does not authenticate its build. The Rattle
proof concerns the pure snapshot. HTTP, the Go queue, input validation,
IPC, prediction error, operating system scheduling and real deadlines
remain outside that proof. See the [protocol audit](protocol.md).
