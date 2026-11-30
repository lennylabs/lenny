---
id: ERASE-I21
status: closed
kind: question
severity: medium
requirements: []
closed: fixed
closed-by: 0170
---

# The regular flush, the recovery sweep, and late charges of change 0170 can write an erased user's partition after the erasure's quota step

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*: the gateway's periodic writers write data of a user's sessions on their own schedule, outside the terminal pipeline, so neither the drain nor the wait orders their writes before the deletion, and the paragraph fences each such writer. Decision 87 of change 0170 (2026-11-29) applies those fences to the `budget_checkpoints` writer, the rebuild after a Redis loss, and the flush of fail-open sums.

## Evidence

- Found while recording decision 87 of change 0170 on 2026-11-29.
- `changes/0170-budgets/change.md`, "BG-6" **Shared budgets count afterwards.**: each replica adds settled charges to in-memory sums and flushes them to the Redis counters every `budgets.shared.flushSeconds` (default 5, up to 60).
- "BG-9" **A replica crash.**: the recovery sweep adds to each shared budget's counter the charges of a lapsed replica's records settled after its watermark.
- "BG-12" **Ended sessions.**: a charge for an ended session is accepted within `budgets.external.maxReportDelaySeconds` (default 86400) and counts in the shared budgets of the session's set; it is refused only once the session's record no longer exists. §12.8 `DeleteByUser` runs the `QuotaStore` step (6) before it deletes the user's sessions.
- The pipeline-pending wait of §12.8 ends when the session's terminal pipeline writes its mark, so the compute charge that settles at the pod's release can still sit in a replica's unflushed sums when the job's `QuotaStore` step runs.

## Gap

A regular flush, a recovery sweep, or the flush of a late charge accepted for a session of a restricted user can add to the Redis counter of a partition that names the user after the `QuotaStore` step deleted it. The counter then holds the raw user ID until its period closes, and the `budget_checkpoints` writer, whose fence lifts one pipeline wait margin after the job completes, writes it as a durable row, because it checkpoints every open counter rather than the counters of active subjects.

## Suggested resolution

Options: (a) the erasure job runs the budget part of its `QuotaStore` step only after one `budgets.shared.flushSeconds` plus the pipeline wait margin have passed since the drain's pipeline wait ended, the recovery sweep takes the fence of decision 87, and charge ingestion counts a charge for a session of a user whose processing is restricted in no partition that names the user (recommended); (b) every flush takes the fence of decision 87 for each partition that names a user, which reads Postgres for each such partition at every flush; (c) state the residue in §12.8 *Periodic writers.*

The owner chose that resolution on 2026-11-29 (EW-15, option (a)). Decision 89 of change 0170 records it, "BG-9" **User erasure.** (**The wait before the budget part.**, **The recovery sweep.**, and **Charges for a restricted user.**), BGR-15, and BGR-17 of 0170's design state it, and steps 0170.S1 and 0170.S6 build it. The writers the decision leaves out are issue ERASE-I26.
