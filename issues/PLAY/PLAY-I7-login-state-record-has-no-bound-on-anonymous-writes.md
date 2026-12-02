---
id: PLAY-I7
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0149.S6
---

# The server-side login state record has no bound on writes from anonymous login requests

## Specification

[§27.3.1](../../spec/27_web-playground.md#2731-oidc-cookie-to-mcp-bearer-exchange) (OIDC cookie-to-MCP-bearer exchange), `GET /playground/auth/login`: "The gateway generates a per-login `state` and PKCE `code_verifier`, stores them in a short-lived, signed, HttpOnly `lenny_playground_oidc_state` cookie (TTL 10 min, `Path=/playground/auth/`)". The same bullet states that unauthenticated requests to any `/playground/*` page are redirected to the login route.

[`0149-tenant-scoping-identity`, "Findings carried from the remediation plan"](../../changes/0149-tenant-scoping-identity/change.md), the 0149.S6 entry for F-27.3.16: "The step's rewrite of the browser login keeps the flow state in a single-use server-side record that any replica reads, keyed by the state value, rather than in a per-process key". "Specification sections affected" lists §27.3 for "the server-side login state".

## Evidence

- `changes/0149-tenant-scoping-identity/change.md`, "Browser login (TS-6)", states that the playground, the sign-in proof, and the link start page of [`0151-user-credential-delivery`](../../changes/0151-user-credential-delivery/change.md) use one login path, so the record is written by each of them. The change's only rate limits are those of **Quotas.** under "SCIM server (TS-8)", which limit SCIM requests per tenant and failed SCIM authentication per source address and do not apply to the login start. Checked on 2026-12-01.
- `changes/0149-tenant-scoping-identity/steps.md`, 0149.S6, closes F-27.3.16 and states no bound on the record's writes. No other change or issue states one, checked on 2026-12-01.
- `pkg/gateway/playground/auth.go`: `handleLogin` writes the state into the `lenny_playground_oidc_state` cookie and stores nothing on the server today. `cmd/lenny-gateway/httpsurface.go` wraps the HTTP surface in the §11.1 rate-limit middleware, whose global, per-user, and per-tenant limits default to zero, meaning disabled. Checked on 2026-12-01.
- Found by the 2026-12-01 check of the decision page's old-plan questions, question NC-1, whose option (a) placed the fix in 0149.S6 "with a bound on Redis writes from anonymous login requests". The carry-over adopted the server-side record and left out the bound.

## Gap

Once 0149.S6 moves the login state to a server-side record in Redis, each unauthenticated request to the login route, or to any `/playground/*` page that redirects to it, writes one record. Nothing in the target state limits these writes, so a client that requests the login URL in a loop can fill Redis with records that live until their TTL expires, and the same holds for the sign-in proof and the link start page.

## Suggested resolution

0149.S6 states the bound when it writes the server-side record into §27.3 and the "Browser login" text: for example a per-source-address rate limit on the login start, a cap on the live records per source address or per identity source, and the TTL of a record, with the refusal a client receives and a metric for refused starts. The step's tests cover the refusal at the bound. A choice among these that the design does not settle goes to the owner as an open decision of 0149.
