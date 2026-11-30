---
id: QUOTA-I2
status: open
kind: build-gap
severity: low
requirements: []
---

# The restore fence reads one Postgres transaction per user window, serially, on every replica

## Specification

§12.4 **Quota counter reconciliation after fail-open:** "Reconciliation runs automatically when Redis becomes available and completes within seconds." §12.8 *Periodic writers.*: before the restore writes a per-user window, the gateway reads the user's row and completed erasure jobs on the primary.

## Evidence

- Found by the security review of step 0176.S5 on 2026-11-29.
- `pkg/gateway/meteringproxy/metering/recorder.go` records every proxied response into the fail-open accumulator, so each replica holds a window for every user it served in the current window.
- `pkg/quota/quotacheckpoint/service.go`, `restoreUserWindow`, calls `Store.RestoreUnlessFenced` once per per-user window in both passes of `Reconcile`, one after another, and `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `RestoreUnlessFenced`, opens one tenant transaction per call, which holds the fence reads and the window's Redis write (step 0176.S6 replaced `userWindowFenced` and `RestoreFenced`).

## Gap

On a Redis recovery edge every replica runs one primary transaction, with a shared row lock on a `users` row, per user window. With many active users the reconcile takes longer than the seconds §12.4 states, and counters stay under-restored until it finishes.

## Suggested resolution

Read the fence for a tenant's users in one transaction, as `WriteUnlessRestricted` groups its writes per tenant: the `users` rows `WHERE subject = ANY($2) FOR SHARE` and the completed `erasure_jobs` of that set, with each window's cutoff applied in Go.

Under decision 13 of change 0176 (2026-11-29), step 0176.S6 writes each per-user window to Redis inside the transaction that reads its fence, so the erasure's `Start` and `Complete` wait for the write. A per-tenant read keeps that order only when its transaction stays open across the Redis writes of the users it locks, which holds several users' rows for several Redis calls.
