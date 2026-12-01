---
id: CKSTORE-I1
status: planned
kind: build-gap
severity: high
requirements: []
change: 0131.S7
---

# The eviction minimal-state fallback and the `conversation_only` resume are not wired

## Specification

[§4.4.5](../../spec/04_system-components.md#445-checkpoint-storage-failure-and-eviction-fallback) (Checkpoint Storage Failure and Eviction Fallback), **Eviction fallback: Postgres minimal state record.**: "When an eviction checkpoint cannot be persisted to MinIO, the gateway writes a minimal state record to the `session_eviction_state` table in Postgres", and "On resume from minimal state, workspace materialization is skipped and the pod starts with an empty workspace".

## Evidence

- `pkg/gateway/core/session/sessionserver/sessionserver.go`: the `EvictionStateLookup` option, which `resume_mode.go` reads to choose a `conversation_only` resume, is set by no site under `cmd/`, checked on 2026-11-30.
- `pkg/gateway/core/checkpoint/evictionfallback` has no production importer, and `pkg/storage/erasure/order.go` states so in its exemption: "evictionfallback, which no production package imports".
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §4.5 (Restore and resume): "`ResumeConversationOnly` is unreachable". No gap record, issue, or step named it. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D1).
- 0131 relies on the record: its `sealOnly` policy resumes a session `conversation_only` from it, and the §4.4.5 restatement of 0131.S7 ends a retry that does not fit the drain with it.

## Gap

An eviction whose checkpoint cannot be stored writes no minimal state record, and a session can never resume `conversation_only`, so the session is lost where §4.4.5 keeps its conversation.

## Suggested resolution

0131.S7, which builds the eviction checkpoint trigger and restates §4.4.5 against the drain budgets, wires `evictionfallback` into the eviction path, sets `EvictionStateLookup` in `cmd/lenny-gateway`, and tests the write and the `conversation_only` resume ("Items carried from the remediation plan" in IC-7).
