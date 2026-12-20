# Admission stream v1

One request per LF-terminated ASCII line, up to 160 bytes including LF.
Use exactly one space between unsigned decimal 64-bit integers.

    id queued capacity remaining_us wait_us service_us margin_us

A response contains the echoed id, one space, a reason and LF.
Reject malformed fields, zero capacity and depth above capacity as INVALID.
If the id cannot be read, emit `0 INVALID` and abort the run.
For valid snapshots FULL takes precedence over EXPIRED (zero budget).
LATE means the mathematical total of wait, service and margin exceeds
the budget. ACCEPT includes a positive exact fit and reserves one slot.
Every denial leaves depth unchanged.

The proposed proof covers arithmetic and the pure snapshot transition.
Parsing, IPC, queue ownership, prediction error and real deadlines need
separate testing. No proof has run yet.

Once a checked stream executable exists, feed it tests/protocol.in and
compare stdout byte-for-byte with tests/protocol.out. The final readable
request must remain unanswered after the bad id. Verify termination
separately. Batch output alone cannot establish flushing before EOF.
