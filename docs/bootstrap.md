# Rattle toolchain

Use a fresh isolated Linux x86-64 environment without secrets. Confirm AVX2
inside the guest, 32 GiB available memory, at least 10 GB free plus cache
space, network, Git, gcc, rustup, Bash 4.4+, GNU coreutils 8.31+ and
Bazelisk installed as bazel. Allow 100 GB for full upstream tests.

From a disposable build directory outside the project, follow the
[pinned source instructions](https://github.com/anthropics/rattle/blob/3237c1496bb7566637d2bacf51c67d8c984d4e56/rattle/README.md).

```bash
set -euo pipefail
git clone https://github.com/anthropics/rattle.git rattle-upstream
pin=3237c1496bb7566637d2bacf51c67d8c984d4e56
git -C rattle-upstream checkout --detach "$pin"
test "$(git -C rattle-upstream remote get-url origin)" = https://github.com/anthropics/rattle.git
test "$(git -C rattle-upstream rev-parse HEAD)" = "$pin"
test -z "$(git -C rattle-upstream status --porcelain)"
cd rattle-upstream/rattle
(cd ../antt && rustup target add x86_64-unknown-linux-musl)
./bootstrap.sh
printf 'hello\n' > smoke.expected
bazel run //tests/programs/cat < smoke.expected > smoke.actual
cmp smoke.expected smoke.actual
bazel test //tests/runner/stack:stack_test
```

On Linux x86-64 the upstream cat output matched exactly and stack_test passed.
The standalone build proved echo_id returns its input. Changing only its
postcondition to require zero produced the counterexample id = 1.

## Standalone contract smoke test

After the upstream checks, run from the project root on Linux with
`bash policy/check.sh /absolute/path/to/rattle-upstream/rattle`.
The module follows upstream tests/outside and uses a command-line module
override. The script prints the temporary evidence directory. Preserve
both logs before cleanup. Exit 2 requests manual review of the failed
negative build. Require a successful positive build and a diagnostic
showing why echo_id cannot always return zero. Dependency, syntax and
tool failures are inconclusive. This tests the prover on an identity
function only. See the [trusted base](https://github.com/anthropics/rattle/blob/3237c1496bb7566637d2bacf51c67d8c984d4e56/rattle/docs/THREAT_MODEL.md).

## Checked admission policy

Set `RATTLE` to the absolute path of the bootstrapped checkout's
`rattle` directory. From the project root on Linux, run

```bash
cd policy
bazel build --override_module="rattle=${RATTLE:?set RATTLE first}" //admission:admission
bazel test --override_module="rattle=$RATTLE" --test_output=all //admission:admission_test
```

The [decision](../policy/admission/src/lib.rt) returns a reason code
and the modeled queue depth. Codes 0 through 4 mean INVALID, FULL,
EXPIRED, LATE and ACCEPT respectively. Every denial preserves depth.
Only a positive exact fit or a cheaper request can pass the time check.

The [specification](../policy/admission/specs/Lib.antt) adds costs as
natural numbers. The implementation uses guarded subtraction so even
three maximum-width costs cannot wrap into an apparent fit. For example,
a maximum waiting time plus one microsecond of service exceeds even the
largest representable budget. Tests check the reason and depth together.
The check covers one snapshot under Rattle's trusted assumptions.
