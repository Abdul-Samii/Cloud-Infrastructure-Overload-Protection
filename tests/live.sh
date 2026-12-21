#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
(cd policy && bazel build --override_module="rattle=${RATTLE:?set RATTLE first}" //stream:stream //echo:echo)
mkdir -p runs
out=$(mktemp -d runs/live.XXXXXXXX)
echo "Run directory: $out"
go build -o "$out/server" ./cmd/server
go build -o "$out/load" ./cmd/load
python3 -u tests/live.py "$out"
