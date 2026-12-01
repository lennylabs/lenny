---
id: CAPIMSG-I2
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0135.S1
---

# A failed message send answers an uncatalogued `500 EXECUTOR_FAILURE` that carries the internal error text

## Specification

[§15.1](../../spec/15_external-api-surface.md#151-rest-api) (REST API), **Error code catalog:**: each error code the API returns has a row with its category and status. `INTERNAL_ERROR` is the catalog's `500`, "Unexpected server error".

## Evidence

- `pkg/gateway/core/session/sessionserver/messages_delivery.go`: `executorFailure` writes HTTP 500 with the code `EXECUTOR_FAILURE` and `details.reason` set to `err.Error()`, checked on 2026-11-30.
- `EXECUTOR_FAILURE` has no row in the §15.1 catalog, no entry in `pkg/api/errorclassify/errorclassify.go`, whose fallback labels it transient and retryable, and no mention under `docs/`.
- `gateway-runtime-comms.md` (the frozen reference the v1 program deletes; read it at commit `912aefbce`), §5.3 (The three distinct message-send outcomes), Path A. F-7.2.38 closed the off-holder cause alone. Filed by the review of 2026-11-30 that checked that nothing of `gateway-runtime-comms-remediation.md` and `gateway-runtime-comms.md` is dropped when the v1 program deletes them (slice E, finding D6).

## Gap

A client receives a code no catalog defines, with retry guidance from the classifier's fallback, and the response exposes the text of an internal gRPC error.

## Suggested resolution

0135.S1, which rewrites the executor and the send path ("MD-6"), states the answer to a write the pod refuses and removes the internal error text from the response, under open decision O27 of 0135.
