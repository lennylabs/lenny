---
id: ADAPTER-I2
status: planned
kind: doc-gap
severity: low
requirements: []
change: 0139.S2
---

# The adapter's `--gateway-grpc-addr` help text says it forwards lease extensions

## Specification

[§28.5.2](../../spec/28_communication-channels.md#2852-pod-to-gateway) (Pod-to-gateway): "Lease extension is an internal gateway operation and is not exposed as a tool on this channel". `schemas/lenny-adapter.proto` states that lease extension is not on the `GatewayControl` service.

## Evidence

- `cmd/lenny-adapter/main.go`: the help text of `--gateway-grpc-addr` reads "the adapter dials to forward platform tool calls (and lease extensions)", checked on 2026-11-30.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §3.8 (C7: the `GatewayControl` service): "The help text is stale; the proto and the code agree with each other." Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D8).

## Gap

An operator who reads the flag's help is told the adapter forwards an operation that it does not forward.

## Suggested resolution

0139.S2, which moves the platform tool calls onto `CH-MSGSOCK` frames and rewrites what the adapter forwards on `LNK-GWCONTROL`, rewrites the help text of `--gateway-grpc-addr` to name what the adapter dials the address for.
