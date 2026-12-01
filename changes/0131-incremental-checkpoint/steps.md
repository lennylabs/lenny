# Steps: 0131 Incremental checkpoints

## Steps

The specification lane of each step lands on the pages that the page table of "Specification sections affected" in `change.md` names, and the area change of each page's area writes those pages, as the program's "Order" states. A step's code lane follows the specification edits it implements. Open decisions D24 to D39 in `decisions.md` touch these steps, and each names the steps it blocks.

### 0131.S1 Capture in passes
- status: Planned
- aliases: [IC-1]
- lanes: [specification, code, documentation]
- depends-on: [0131.S2, 0131.S3, 0131.S4, 0145.S2, 0145.S3, 0118.S4]

The design is in [IC-1](change.md#ic-1-capture-in-passes). Pre-copy uploads packs of the IC-2 format through the IC-3 grants into the IC-4 catalog, so this step follows 0131.S2 to 0131.S4. Every pass reads a slot's files through the broker of [0145.S2](../0145-session-isolation/steps.md#steps) and runs the capture copy through the asynchronous worker of 0145.S3, and the slot volumes and `lenny-spool` come from [0118.S4](../0118-agent-pod-layout/steps.md#steps). The order against 0153.S4, which builds `capture-copy` and depends on this step, is open decision D27, and the order against 0139.S1, which moves the quiesce frames to `CH-MSGSOCK`, is open decision D28.

Under the carry-over of the remediation plan (owner's approval of 2026-11-30), the step adds the `unit` cases for a runtime that exits or stops answering during quiesce (IC-1, **A runtime that crashes or hangs during quiesce.**).

### 0131.S2 Storage format
- status: Planned
- aliases: [IC-2]
- lanes: [specification, code, documentation]

The design is in [IC-2](change.md#ic-2-storage-format).

### 0131.S3 Checkpoint stream
- status: Planned
- aliases: [IC-3]
- lanes: [specification, code, documentation]
- depends-on: [0188.S2]
- closes: [F-16.1.7, CKPT-I1]

The design is in [IC-3](change.md#ic-3-checkpoint-stream). Under D31 (a), the `Checkpoint` stream's generation fence (CHGWPOD-I7) calls the pod's generation check helper that [0188.S2](../0188-coordination-generation-and-fences/steps.md#steps) builds, so the step depends on it.

Under the carry-over of the remediation plan (owner's approval of 2026-11-30), the step also closes F-16.1.7: the §16.1 row of `lenny_checkpoint_storage_failure_total` gains the `reason` label that the gateway emits, with its values.

Under the review of 2026-11-30 that checked that nothing of the remediation plan and the frozen reference is dropped, the step also closes CKPT-I1: the gateway counts a `Checkpoint` refusal as a workspace-size rejection only when the adapter marks it as one, so a missing workspace base, a missing transport, an unbound session, and the stale-generation refusal of D31 (a) each keep their own outcome, as **Size refusal (CKPT-I1).** in IC-3 states.

### 0131.S4 Catalog, reference closure, and quota
- status: Planned
- aliases: [IC-4]
- lanes: [specification, code, documentation]

The design is in [IC-4](change.md#ic-4-catalog-reference-closure-and-quota). Its platform chunk sets need the warm stores of 0147.S8, `platformChunkReuse` of 0150.S2, the pod set keys of 0140.S1, and the warm-up checkout of 0153.S8, and each of those edges would close a cycle through 0135.S4, which depends on this step; open decision D28 settles the order. How the platform tenant under which IC-4 records platform-owned packs exists in Postgres is open decision D38, the counterpart of decision 25 of [`0121-billing-resource-attribution`](../0121-billing-resource-attribution/decisions.md); under its recommended option this step names the migration that provisions the platform tenant and states that the storage reconciliation lists the `/platform/` prefix.

### 0131.S5 Restore, derive, download, and seal
- status: Planned
- aliases: [IC-5]
- lanes: [specification, code, documentation]
- depends-on: [0131.S2, 0131.S4, 0145.S2, 0145.S3, 0188.S2]

The design is in [IC-5](change.md#ic-5-restore-derive-download-and-seal). Under D31 (a), the `Resume` generation fence (CHGWPOD-I13) calls the pod's generation check helper that [0188.S2](../0188-coordination-generation-and-fences/steps.md#steps) builds, so the step depends on it. A restore reads packs of the IC-2 format that the IC-4 catalog names, and writes a slot's trees through the broker of 0145.S2. The order against 0153.S4, which builds `restore-complete`, is open decision D27.

### 0131.S6 Retention, garbage collection, erasure, and legal hold
- status: Planned
- aliases: [IC-6]
- lanes: [specification, code, documentation]
- depends-on: [0131.S4]
- closes: [F-12.8.51 (part), F-12.8.46, F-12.8.60 (part)]

The design is in [IC-6](change.md#ic-6-retention-garbage-collection-erasure-and-legal-hold). It builds the copy of a pack snapshot and of an output file's packs that the hold worker of [0128.S4](../0128-forensics-evidence-preservation/steps.md#steps) calls, and it calls the `EnsureCopied` and the escrow prefix that 0128.S4 defines, so it lands with or after 0128.S4. That order stays a sentence, because the edge would close a cycle through 0135.S4: 0128.S4 waits in part on 0135.S4, which depends on this step as a whole edge, so with the edge `changes.py check` would report the three steps as waiting on each other through partial dependencies. Open decision D28 settles it.

It closes the checkpoint half of F-12.8.51 under decision 3 of [0186](../0186-legal-hold-and-escrow/decisions.md#decisions): on a forced tenant deletion, the §12.8 legal-hold escrow copies each snapshot of a held session as IC-6 **Legal-hold escrow.** states, and the step removes the §12.8 statement, written by [0186.S3](../0186-legal-hold-and-escrow/steps.md#steps), that the override does not escrow a held session's checkpoint metadata. The transcript half closes in 0186.S3.

Under the carry-over of the remediation plan (owner's approval of 2026-11-30), the step also closes F-12.8.46 and the presigned-grant part of F-12.8.60, as "Items carried from the remediation plan" in IC-6 states. The terminal-tail part of F-12.8.60 was fixed by [0176.S1](../0176-erasure-waits-for-terminal-pipeline/steps.md#steps).

### 0131.S7 Size limits and drain budgets
- status: Planned
- aliases: [IC-7]
- lanes: [specification, code, documentation]
- depends-on: [0145.S1]
- closes: [F-4.4.30, CHGWPOD-I2, CHPODGW-I1, CHPODGW-I2, F-4.6.31, F-4.6.38, F-4.4.31, T-4.4.14, CKSTORE-I1, GWBARRIER-I1, GWBARRIER-I2]

The design is in [IC-7](change.md#ic-7-size-limits-and-drain-budgets). Its **Attempt deadline.** gives the checkpoint timeout a defined start on every path, which closes F-4.4.30. Whichever of EG-2 ([0127.S2](../0127-egress-and-git/steps.md#steps)) and this step lands second keeps the other's rendering and applies its own part; the order stays a sentence, because either order works.

The step builds the agent pod's eviction checkpoint trigger (D33): the preStop hook signals the pod's coordinating replica on `CH-ADAPTEREVENTS`, and that replica drives the eviction checkpoint of each slot's session on `CH-CHECKPOINT` under its held lease, within `evictionCheckpointCapSeconds` per slot, as IC-7 **Eviction trigger (D33).** states. It closes CHPODGW-I2 with the adapter's signal, CHPODGW-I1 with the gateway's consumption of it, and CHGWPOD-I2 with the checkpoint it drives. It closes F-4.6.38, because the hook's body becomes the trigger in place of the SIGTERM to PID 1 of its own container in `pkg/adapter/prestop/prestop.go`, and the assertion of `TestAgentPodPreStopHookExecsTheInstalledBinary` (`tests/e2e_kind/prestop_hook_exec_test.go`) that a deletion raises no `FailedPreStopHook` runs in place of its skip. It closes F-4.6.31, because the adapter's `GracefulStop` at pod exit in `pkg/adapter/exit.go` gets a bound from IC-7's grace floor and drain budgets and a fallback to `Stop()` when it overruns, and the cases of `TestAdapterExitsWithinGraceBudget` (`tests/load_local/adapter_grace_budget_test.go`) blocked on F-4.6.31 run in place of their skips. It depends on [0145.S1](../0145-session-isolation/steps.md#steps), which builds the gateway's `CH-ADAPTEREVENTS` consumer (D44 of `0145-session-isolation`). On a pod whose sessions have different coordinating replicas, the replica that holds the pod's stream forwards the signal on `CH-HOLDERFORWARD` to the coordinating replica of each session it does not coordinate, and the step adds the signal to the `CH-HOLDERFORWARD` card of §28.5.4 (D40).

Under the carry-over of the remediation plan (owner's approval of 2026-11-30), the step also closes F-4.4.31, removes the 60-second `suspensionCheckpointTimeout` of `suspend_release.go`, and settles the surface of `CheckpointBarrierAck` with its proto comment under open decision D45, as "Items carried from the remediation plan" in IC-7 states. The acknowledgement part waits on D45.

Under the review of 2026-11-30 that checked that nothing of the remediation plan and the frozen reference is dropped, the step also closes T-4.4.14 with the eviction checkpoint trigger it builds, and `TestNodeDrainCheckpointsActiveSession` (`tests/e2e_kind/node_drain_checkpoint_test.go`) runs in place of its skip, whose entry in `tests/registers/skip-reasons.yaml` the step deletes; CKSTORE-I1, by wiring the §4.4.5 minimal state record and the `conversation_only` resume into the eviction path; GWBARRIER-I1, by recording the barrier acknowledgement metrics; and GWBARRIER-I2, by linking a `Checkpoint` stream that reaches the adapter before its barrier. Whether `pre_scale_down` stays a checkpoint trigger is open decision D46, and whether the adapter writes the `CH-MSGSOCK` `shutdown` frame at pod drain is open decision D47; the parts of the step they decide wait on them.

### 0131.S8 Checkpoint policy, interval, and change tracker
- status: Planned
- aliases: [IC-8]
- lanes: [specification, code, documentation]
- depends-on: [0131.S1]
- closes: [F-4.4.36]

The design is in [IC-8](change.md#ic-8-checkpoint-policy-interval-and-change-tracker). The interval override lands together with 0131.S1 or after it, and never before it.

Under the carry-over of the remediation plan (owner's approval of 2026-11-30), the step also closes F-4.4.36: the first-checkpoint jitter becomes the random share that IC-8 states, in place of today's stable per-session hash.

### 0131.S9 Removal of the embedded SIGSTOP checkpoint path
- status: Planned
- aliases: [IC-9]
- lanes: [specification, code, documentation]

The design is in [IC-9](change.md#ic-9-removal-of-the-embedded-sigstop-checkpoint-path). It depends on no other step of this change and can land first. It owns the removal of `pkg/adapter/embeddedcheckpoint` and of the `embedded` value of `pkg/checkpoint`'s `Level`, and [0118.S1](../0118-agent-pod-layout/steps.md#steps), the removal of the embedded deployment model under PL-2, depends on it.

## Validation owed

The list is "Validation owed" under "Benchmarks" in `change.md`. Each item gates the step whose design it measures:

| Item in `change.md` | Waits on it |
| :-- | :-- |
| 1. Pods of 2 and 4 slots with and without the checkpoint stagger, and concurrent restores | 0131.S1 and 0131.S5 |
| 2. The parallel stat walk with the tracker on a pod with 2 slots, with hostile renames, deletions, and link swaps | 0131.S1 |
| 3. `walkFallbackConcurrency` on Kata's shared file system | 0131.S1 |
| 4. The 11.0 s `FICLONE` of a 4 GiB file under writes, and the clone term of the pause estimate | 0131.S1 |
| 5. The spool headroom on gVisor's default mount | 0131.S7 |
| 6. A frozen export in copy mode under gVisor of a file the runtime rewrites | 0131.S3 |
| 7. FIFOs on gVisor's default mount as metadata-only entries | 0131.S1 and 0131.S5 |
| 8. The tracker's watch budget under runc with user namespaces | 0131.S8 |
| 9. The capture copy, `restore-complete`, and a running repack through the asynchronous worker | 0131.S1 and 0131.S5 |
| 10. Restore with large memory limits, packs in flight, Kata's metadata cache mode, and the first checkpoint on local NVMe | 0131.S5 |
| 11. The disk-backed `/session` tree | 0131.S1 and 0131.S5 |
| 12. Identical chunk IDs from two pods staging the same commit | 0131.S4 |
| 13. The first checkpoint of a session that adopted a warm-up checkout | 0131.S4 |
| 14. The adapter's memory for the contributions' chunk lists | 0131.S4 |
| 15. The time a contribution adds before READY | 0131.S4 |
| 16. The owner's test on pods with several runtimes | Every step: the owner required it before the design is final (`decisions.md`, "Owner's direction", 2026-11-13) |
| 17. Decision D11's margin | 0131.S1 |
