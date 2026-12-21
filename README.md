# Cloud Infrastructure Overload Protection

Can a service complete more requests on time by declining work that is likely to miss its deadline?

This experiment compares bounded FIFO, a tuned queue limit and deadline-aware admission under the same worker capacity. The Rattle policy checks a request's remaining budget against estimated waiting and service time. The Go HTTP harness can run both static controls, the deadline-aware policy and a static control with an echo round trip.

The primary metric is successful responses received by their deadline per second. Rejections count against the offered workload. The experiment also tracks wasted worker time and differences between cheap and expensive requests.

## Status

The static waiting queue and the [Rattle admission function](policy/admission/src/lib.rt) have passed their standalone checks. The [checked stream executable](docs/protocol.md) passed 10,000 ordered pipe exchanges. The [Go baseline harness](docs/baselines.md) runs paired local HTTP workloads. The [live integration](docs/live.md) connects the HTTP server to a persistent checked child. The [calibration runner](experiments/README.md) measures waiting and CPU work separately. The [frozen settings](experiments/frozen.json) cover both workloads. The [one-seed pilot](results/README.md) compares all four controls over 12 scenarios per workload. Nine evaluation seeds remain unmeasured.

## Local checks

With Go 1.22 or newer, race detector support, Bash and Python 3.9+, run from the project root.

```sh
export GOCACHE="$(mktemp -d)"
go vet ./...
go test ./...
go test -race ./...
bash tests/baselines.sh
```

The tests cover FIFO order, cancellation and burst capacity. A smaller cap
can reject a short request even when a worker is about to become free.
Whether shorter waits offset those losses remains an open question.

See the [toolchain setup](docs/bootstrap.md), [stream contract](docs/protocol.md)
and [draft run format](experiments/schema.md).
# Cloud-Infrastructure-Overload-Protection

See the [paired evaluation method and commands](experiments/evaluation.md).
