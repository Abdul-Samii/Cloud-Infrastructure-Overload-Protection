#!/usr/bin/env bash
# Run both controls against the same stationary schedule, one server per run.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p runs
out=$(mktemp -d runs/baselines.XXXXXXXX)
echo "Run directory: $out"
go build -o "$out/server" ./cmd/server
go build -o "$out/load" ./cmd/load
addr="127.0.0.1:${PORT:-18080}"
pid=
cleanup() {
    if [[ -n "$pid" ]]; then
        kill -TERM "$pid" 2>/dev/null || true
        wait "$pid" || true
    fi
}
trap cleanup EXIT
for policy in A B; do
    cap=128
    if [[ "$policy" == B ]]; then cap=4; fi
    log="$out/$policy.log"
    GOMAXPROCS=2 "$out/server" -addr "$addr" -policy "$policy" -workers 8 -cap "$cap" >"$log" 2>&1 &
    pid=$!
    for ((i=0;i<100;i++)); do
        if grep -q 'listening on' "$log"; then break; fi
        if ! kill -0 "$pid" 2>/dev/null; then cat "$log"; exit 1; fi
        sleep 0.05
    done
    grep -q 'listening on' "$log"
    "$out/load" -addr "$addr" -seed 1 -rate 200 -seconds 3 -warmup 1 -out "$out/$policy"
    kill -TERM "$pid"
    wait "$pid"
    pid=
done
python3 tests/check_baselines.py "$out"
