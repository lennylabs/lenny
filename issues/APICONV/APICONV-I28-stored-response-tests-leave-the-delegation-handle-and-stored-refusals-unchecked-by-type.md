---
id: APICONV-I28
status: open
kind: test-gap
severity: low
requirements: []
---

# The stored-response tests check the delegation tool's result as text and do not show that each stored route's body was checked

## Specification

[§11.5](../../spec/11_policy-and-controls.md#115-idempotency) Idempotency, **Stored routes.**: a response that carries a credential is not stored. IP-8 of change [0178](../../changes/0178-idempotency-keys-by-principal/change.md) asks for a static test over each stored route's and tool's response type and a contract test over the stored bodies.

## Evidence

- `tests/static/lint/stored_response_credentials_test.go` maps `lenny/delegate_task` to a text response with a reason, because its handler encodes the unexported `taskHandle` type of `pkg/gateway/platformtools/mcptools` (`mcptools.go`), which the test cannot reflect on. A field added to that type later is not walked.
- `TestNoStoredBodyHoldsACredentialKeyAndOnlyTheAllowListIsStored` in `tests/contract/rest_idempotency/stored_bodies_test.go` requires a stored record only for `POST /v1/sessions` and `mcp:lenny/create_session`. In its harness the keyed finalize answers a `401` that is not stored, approve and deny answer a `5xx`, and `lenny/delegate_task` is not registered, so a route that stores nothing passes without its body being checked. The stored `4xx` envelopes, whose `details` is a `map[string]any`, are checked only on the routes that store one there.
- Found by the merge-gate review of steps 0178.S3 and 0178.S4 (general reviewer, findings 5 and 6), 2026-11-28.

## Gap

A credential added to the delegation tool's result, or to the stored body or error details of a route the contract harness does not drive to a stored response, passes both tests.

## Suggested resolution

Export the delegation handle type, or an alias of it, and map `lenny/delegate_task` to it in the static test. Have the contract test require a stored record, or a named reason for none, for every route of `pipeline.StoredRoutes` and every tool of `mcp.StoredTools`, driving finalize with the upload secret, an interaction to resolve, and a delegation parent.
