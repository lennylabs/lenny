---
id: CKPT-I1
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0131.S3
---

# The gateway counts every `FailedPrecondition` from `Checkpoint` as a workspace-size rejection

## Specification

[§4.4](../../spec/04_system-components.md#44-event--checkpoint-store) (Event / Checkpoint Store), **Hard workspace size limit.**: "If the measured size exceeds `workspaceSizeLimitBytes`, the checkpoint is aborted immediately ..., the `lenny_checkpoint_size_exceeded_total` counter is incremented ..., and the session emits a `checkpoint.skipped` event with `reason: "workspace_size_limit"`".

## Evidence

- `pkg/gateway/core/checkpoint/checkpointer/uploaddriver.go`: `isSizeLimitReject` tests only `codes.FailedPrecondition`, and `onStreamError` then increments `lenny_checkpoint_size_exceeded_total` and emits `checkpoint.skipped` with `workspace_size_limit`, checked on 2026-11-30.
- `pkg/adapter/checkpoint.go` returns `FailedPrecondition` also when the adapter has no workspace base, when it has no checkpoint transport, and when the session named in the opening frame has no bound slot.
- Under decision D31 (a) of 0131, 0131.S3 adds the generation fence on `Checkpoint`, whose stale-generation refusal would be counted the same way.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §4.4 (Checkpoint capture). Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D2).

## Gap

A misconfigured adapter, an unbound session, or a stale coordinator reads to the operator and the client as a workspace over its size limit.

## Suggested resolution

0131.S3, which rewrites the `Checkpoint` stream and adds its generation fence, has the adapter mark the size refusal with a reason the gateway reads (a status detail or a distinct code), counts only that refusal as a size rejection, and tests each other refusal against its own outcome.
