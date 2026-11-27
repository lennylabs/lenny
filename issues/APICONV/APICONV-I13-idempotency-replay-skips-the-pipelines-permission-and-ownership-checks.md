---
id: APICONV-I13
status: planned
change: 0178.S4
kind: build-gap
severity: medium
requirements: []
---

# An idempotent replay of a session route skips the request pipeline's permission gate and ownership check

## Specification

§11.5 Idempotency; §10.2 session ownership (the owner, or a caller the session's access rules admit, acts on a session). A replay returns the response of an operation the caller is entitled to run.

## Evidence

- The REST idempotency middleware wraps the client listener's mux (`cmd/lenny-gateway/httpsurface.go`, `idempotencymw.Wrap`), and a replay returns before the mux runs (`pkg/idempotency/idempotencymw/idempotency.go`).
- The request pipeline's `guard` (`pkg/gateway/api/pipeline/access.go`) runs the permission gate and `AuthorizeSession` with `r.PathValue("id")` inside the mux, so it does not run on a replay of `/v1/sessions/{id}/finalize`, `start`, `resume`, `derive`, or `tool-use/{toolCallId}/approve` and `deny`.
- The replay admission of 0178 decision 8 runs only the creating-caller check, the §11.4 gate, and the Article 18 restriction, and only where the handler runs them (`cmd/lenny-gateway/idempotency_wiring.go` on the branch of step 0178.S3); finalize, start, and resume replay with no user gate.
- Running `guard` from the middleware fails closed, because `ServeMux.Handler` does not populate the path values outside the mux.
- Found by the design memo of 2026-11-27 and confirmed by its security review (M2) and design-cost review (L1).

## Gap

A caller of the subject whose permission was revoked, or who no longer passes the session's ownership check, receives the stored response of a session operation by replaying its key and body. The stored response describes the session's state at the original call.

## Suggested resolution

Run the idempotency lookup of every pipeline route inside the pipeline after `guard`, so a replay passes the route's permission gate and ownership check by construction, and run the §11.4 gate and the Article 18 restriction before every replay. Change 0178 revision 11 states it as IP-7, under open decision O19.
