---
id: ADAPTER-I1
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-15.4.7
---

# §15.4 and the adapter-contract page name an `AdapterInit` handshake that does not exist

## Specification

§15.4 Runtime Adapter Specification, the `INIT` row of the adapter state table: "The adapter sends an `AdapterInit` message on the control stream with `adapterProtocolVersion`".

## Evidence

- `schemas/lenny-adapter.proto` declares no `AdapterInit` or `AdapterInitAck` message. The version handshake is `rpc NegotiateVersion`, and the adapter-to-gateway stream is `rpc AdapterEvents` (`CH-ADAPTEREVENTS`), checked on 2026-11-30.
- `spec/15_external-api-surface.md` still names `AdapterInit` in the `INIT` row, and `docs/reference/adapter-contract.md` repeats the sentence.
- Both sentences write "control stream", which names no channel identifier of the §28 registers.
- BUILD-GAPS F-15.4.7 records the defect, filed on 2026-10-28 from proposal 0072.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" moved it from 0139.S1 to this area, because no change touches the adapter-to-gateway handshake.

## Gap

The prose predates the current contract, and a reader cannot find the mechanism it describes in the channel registers.

## Suggested resolution

Awaits the ADAPTER area's M3 triage under v1 decision 9. The fix restates both sentences in terms of `NegotiateVersion` and the channel identifier from the §28 registers. Extending the naming lint's matcher to the head noun "stream" is a separate edit of `scripts/specshift/name`, which the plan had placed in its step R2b.
