---
id: SECMODEL-I1
status: open
kind: doc-gap
severity: low
requirements: []
---

# §13 names channel identifiers without linking §28 for their contracts

## Specification

[§28](../../spec/28_communication-channels.md#28-communication-channels) (Communication Channels) holds the contract card of every channel. `gateway-runtime-comms-remediation.md` (the plan the v1 program deletes; read it at commit `912aefbce`), §2.1, records the target: "Sections 4, 7, 10, and 13 keep their subjects and link to §28 for the channel contract."

## Evidence

- `spec/13_security-model.md` names `LNK-GWCONTROL` in §13.2 (Network Isolation) and carries no link to `28_communication-channels.md`, while §4, §7, and §10 link to it, checked on 2026-11-30.
- Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice A, lower-weight gaps).

## Gap

A reader of §13.2 who meets `LNK-GWCONTROL` has no link to the link's register row and contract card.

## Suggested resolution

Link the first mention of a channel identifier in each §13 subsection to its §28 register row. The edit changes no requirement and lands as a plain commit with the gates green, or with the SECMODEL area's M3 migration.
