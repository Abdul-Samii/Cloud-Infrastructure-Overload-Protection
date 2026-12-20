# Cloud Infrastructure Overload Protection

Can a service complete more requests on time by declining work that is likely to miss its deadline?

This experiment compares bounded FIFO, a tuned queue limit and deadline-aware admission under the same worker capacity. The Rattle policy checks a request's remaining budget against estimated waiting and service time. A planned local HTTP test harness will measure how well those estimates hold up under load.

The primary metric is successful responses received before their deadline per second. Rejections count against the offered workload. The experiment also tracks wasted worker time and differences between cheap and expensive requests.

## Status

The static waiting queue and the [Rattle admission function](policy/admission/src/lib.rt) have passed their standalone checks. The [checked stream executable](docs/protocol.md) passed 10,000 ordered pipe exchanges. HTTP integration and comparative benchmarks are pending.

## Local checks

With Go 1.22 or newer and race detector support, run from the project root.

```sh
export GOCACHE="$(mktemp -d)"
go vet ./...
go test ./...
go test -race ./...
```

The tests cover FIFO order, cancellation and burst capacity. A smaller cap
can reject a short request even when a worker is about to become free.
Whether shorter waits offset those losses remains an open question.

See the [toolchain setup](docs/bootstrap.md), [stream contract](docs/protocol.md)
and [draft run format](experiments/schema.md).
# Cloud-Infrastructure-Overload-Protection
