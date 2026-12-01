---
id: NAMING-I2
status: open
kind: spec-defect
severity: low
requirements: []
---

# The naming lint does not flag a reserved word before the head noun "stream"

## Specification

[§28.1](../../spec/28_communication-channels.md#281-naming-law) (Naming law), **N3.**: "Two words are reserved and may not stand as a bare noun phrase naming a conversation on this surface". The prohibition and the lint name the spellings with the head noun `channel` and its plural.

## Evidence

- §15.4 and `docs/reference/adapter-contract.md` write "control stream" for the adapter's version handshake, which names no channel identifier (`BUILD-GAPS.md` F-15.4.7; ADAPTER-I1 carries the prose).
- `scripts/specshift/name`: the matcher reserves the two words only before `channel` or `channels`, checked on 2026-11-30.
- `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`), §10.2, the F-15.4.7 entry: "The half that extends the naming matcher to the 'stream' head noun rides with R2b." Step R2b landed the line-citation ratchet alone, and ADAPTER-I1 leaves the matcher outside its resolution. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice D, finding D3).

## Gap

A reserved word standing before "stream" names a conversation without its identifier, and no gate finds it.

## Suggested resolution

A question for the owner at the NAMING area's M3 triage: whether N3 extends to the head noun "stream". Under `.claude/rules/channel-naming.md` ("Maintenance"), the extension goes through a change that edits N3 in the specification, the matcher in `scripts/specshift/name`, and the table of reserved spellings in `.claude/rules/channel-naming.md` together.
