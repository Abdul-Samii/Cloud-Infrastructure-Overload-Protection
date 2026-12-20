#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
upstream=$(cd "${1:?supply absolute path to the upstream rattle directory}" && pwd -P)
test "$(git -C "$upstream" rev-parse HEAD)" = 3237c1496bb7566637d2bacf51c67d8c984d4e56
test -x "$upstream/build/rattle"
run=$(mktemp -d)
echo "Evidence directory: $run"
mkdir "$run"/{positive,negative}
for case_dir in "$run"/{positive,negative}; do
    cp -R .bazelversion BUILD.bazel MODULE.bazel src proofs "$case_dir/"
done
sed -i 's/result ≡ id/result ≡ 0/' "$run/negative/src/main.rt"
grep -q 'result ≡ 0' "$run/negative/src/main.rt"
check() (
    cd "$run/$1"
    bazel build --disk_cache="$run/cache" --override_module="rattle=$upstream" //:smoke
)
check positive 2>&1 | tee "$run/positive.log"
if check negative 2>&1 | tee "$run/negative.log"; then
    echo "False contract unexpectedly built" >&2
    exit 1
else
    codes=("${PIPESTATUS[@]}")
    echo "Negative build and tee exits: ${codes[*]}"
    test "${codes[1]}" = 0
fi
echo "Review negative.log for the failed echo_id postcondition. Failure alone is inconclusive."
exit 2
