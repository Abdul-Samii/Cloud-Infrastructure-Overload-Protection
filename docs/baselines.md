# Static admission experiments

Use Go 1.22 or later, Bash and Python 3.9+ on Linux or macOS. Run from
the project root. Both processes run locally. No cloud account or Rattle
build is needed for these two controls.

## Paired smoke run

```bash
go vet ./...
go test -race ./...
bash tests/baselines.sh
```

The script builds two binaries, starts a fresh server for each control,
then shuts it down with SIGTERM. Set PORT to an unused loopback port if
18080 is occupied. Inspect the printed directory under runs/ for a CSV
and manifest per policy. To recheck a completed pair, pass that directory
to `python3 tests/check_baselines.py`.

| Control | Waiting slots | Workers | Service GOMAXPROCS |
|---|---:|---:|---:|
| A, FIFO | 128 | 8 | 2 |
| B, fixed limit | 4 | 8 | 2 |

Each control gets the same 800 scheduled arrivals at 200/s, including
one second of warm-up and three seconds of measurement. Both use seed 1,
128 client slots and a 250 ms budget. B's four slots exercise rejection
under load. Calibration will select a cap later. A large queue can waste
work on requests that time out. A small queue can reject a short job just
before a worker frees up. Smoke outcomes vary with scheduling and do not
establish which policy wins.

## Run one configuration

Start the server in one terminal.

```bash
GOMAXPROCS=2 go run ./cmd/server -policy B -cap 8 -workers 8
```

Run the client in a second terminal from the same directory.

```bash
mkdir -p runs
go run ./cmd/load -out runs/example -rate 150 -seconds 5 -warmup 1 -seed 2
```

Stop the server with Ctrl+C after the client exits. Restart it and choose
a fresh output directory for each run. Both commands accept `-addr` with
a literal loopback IP and port. The client ignores proxy environment
settings and refuses redirects. The service accepts at most 512 simultaneous
connections and retains at most 100,000 unique IDs. One generator owns
each run. The server rejects duplicate IDs.

| Parameter | Allowed values |
|---|---|
| A capacity | 128 |
| B capacity | 1, 4, 8, 16, 32, 64, 128 |
| Workers | 1–64 |
| Arrivals per second | 1–2,000 |
| Measurement and warm-up | 1–120 s and 0–30 s, at most 100,000 total arrivals |
| Client concurrency | 1–256 |
| Budget from scheduled arrival | 10–5,000 ms |

## Request lifecycle

The generator precomputes equally spaced arrivals and chooses cheap or
expensive with equal probability from the seed. The service simulates
work with cancelable timers of 20 or 100 ms respectively. The admission
decision uses queue capacity only. The client sends an empty POST to
`/work` with X-ID, X-Class and X-Budget-Us headers. The remaining relative
budget at send time starts a server timer at ingress. Client receipt of
HTTP 204 by the independent client deadline determines success.

A single goroutine owns queue mutations, deduplication and worker reservations.
It assigns idle workers directly. Only waiting requests consume FIFO slots.
Cancellation removes a waiting request by ID and job identity. Once dispatched,
a job releases its worker reservation via the completion channel, including
when canceled before execution. Workers check the deadline before starting.
A full queue returns 429, a canceled request can return 408, and malformed
requests return 400. A disconnected client may never receive a response.

## Reading the results

The generator records a miss if all client slots are occupied or send lag
exceeds 5 ms. It keeps scheduling independently of responses. After draining,
it joins the final server report from GET /report by ID. The endpoint returns
409 while work is outstanding. Each offered request has one [CSV row](../experiments/schema.md).
Client offsets include scheduled, sent, deadline and received times. Server
offsets have a separate monotonic origin. Depth is sampled immediately after
the decision. Server cancellation and client timeout can describe the same
request. The manifest separates all outcomes from measurement-only outcomes.

A generator miss rate above 1%, missing or inconsistent events, transport
errors, exceeded bounds or a failed final report invalidate a run. Inspect
invalid_reasons and retain those artifacts. Missing estimates and IPC times
are empty. Memory quota is unknown (null), visible CPU count is recorded
separately from GOMAXPROCS, and machine_class is the architecture. This
stationary waiting-work harness does not yet measure process CPU or peak RSS.
