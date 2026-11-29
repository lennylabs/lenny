---
id: QUOTA-I1
status: open
kind: build-gap
severity: low
requirements: []
---

# Concurrent quota checkpoint passes on two replicas can deadlock, because each writes its rows in no fixed order

## Specification

§11.2: every gateway replica persists each active (tenant, user) window total and the per-tenant rollup to Postgres every `quotaSyncIntervalSeconds`. §12.3 lists quota checkpoint flushes as SLO-critical and never dropped.

## Evidence

- Found by the security review of step 0176.S3 on 2026-11-28.
- `pkg/quota/quotacheckpoint/pgstore/pgstore.go`, `Write` and `WriteUnlessRestricted`, upsert a tenant's rows in the order the caller passes them, with no sort.
- `pkg/quota/quotacheckpoint/service.go`, `Checkpoint`, builds the rows in subject order, which `SessionSubjectLister.ListActiveSubjects` takes from each replica's session listing, and adds the tenant rollup row with the tenant's first subject.
- Step 0176.S3 adds a `FOR SHARE` read of each user row before its upsert, and step 0176.S4 adds a read of the user's completed erasure jobs after it, which lengthen each transaction.
- `WriteUnlessRestricted` and `Write` return on the first tenant whose transaction fails, so the tenants after it in the pass are not written either (found by the security review of step 0176.S4 on 2026-11-29).

## Gap

Two replicas that list the same users in different orders can each hold one checkpoint row and wait on the other's, so Postgres aborts one transaction with `40P01` and that replica's write of the tenant's rows, and of every tenant the pass would have written after it, is lost for the interval.

## Suggested resolution

Sort each tenant's rows by `(scope, subject_id, period, window_label)` before the loop in both `Write` and `WriteUnlessRestricted`, with a test that two concurrent writes of the same rows in opposite orders both commit. Continue past a tenant whose transaction fails and return the joined errors, so one tenant's failure does not drop the others' rows.
