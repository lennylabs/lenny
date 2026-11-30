---
id: QUOTA-I4
status: open
kind: build-gap
severity: low
requirements: []
---

# The reconcile's restore-error log line and the quota fence's errors on the write path name the user

## Specification

§12.8 **Compliance Interfaces**: user erasure deletes or pseudonymizes the user's data in every store, and §16.4 states what the gateway logs carry.

## Evidence

- Found by the security review of step 0176.S5 on 2026-11-29. Step 0176.S5 removed the user id from the fence-failure log lines and from the fence read errors of `pkg/quota/quotacheckpoint/pgstore`.
- `pkg/quota/quotacheckpoint/service.go`, `Reconcile`: a Redis error from `restoreRow` logs `restore %s/%s tenant=%q` with the user id, and `reconcileNoCheckpointWindows` logs `no-checkpoint restore %s/%s` with it. `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `upsertRow`, returns an error naming the subject.

## Gap

A restore or write that fails for a user whose erasure is running or completed writes the user's raw id into the gateway log, repeatedly when the failure repeats, after the erasure has removed the id from the quota stores.

## Suggested resolution

Name the tenant, scope, and period in these lines, or a keyed hash of the user id when an operator needs to correlate lines.

Step 0176.S6 (2026-11-29) reads a checkpoint row's sources before the fence, so a failed Redis read in the checkpoint-row pass can concern a user whose erasure is running; the step logs every failure of a user-scope row in that pass, a failed read or a failed write, without the user id. The `no-checkpoint restore %s/%s` line and `upsertRow`'s error still name the user.
