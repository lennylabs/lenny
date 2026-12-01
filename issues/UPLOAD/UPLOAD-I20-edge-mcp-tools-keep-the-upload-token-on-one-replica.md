---
id: UPLOAD-I20
status: planned
kind: build-gap
severity: low
requirements: []
change: 0138.S6
---

# The edge MCP client tools keep the upload token in the memory of one gateway replica

## Specification

§7.1 **`uploadToken` format and security properties.**, **Upload phase:**: "The edge MCP tool `lenny/create_session` generates the token itself, sends its digest, and keeps the token for the tools `lenny/upload_files` and `lenny/finalize_workspace`." §15.2 states that the token is kept in the memory of the gateway replica that served the call, and that a session whose token the replica does not hold is refused with `UPLOAD_TOKEN_INVALID`.

## Evidence

- `pkg/gateway/platformtools/mcptools/upload_secrets.go` keeps each token in an in-process map keyed by tenant and session, for the upload token lifetime (`maxCreatedStateTimeoutSeconds`).
- Step 0182.S1 chose this as the least work that keeps the tools working, under decision 8 of change 0182, and recorded it as a default in the step's digest.

## Gap

An MCP client whose `lenny/upload_files` or `lenny/finalize_workspace` call reaches another gateway replica than its `lenny/create_session` call, or reaches the same replica after a restart, is refused with `401 UPLOAD_TOKEN_INVALID` and cannot finalize the session; the session holds its pod until its `created` deadline. An idempotent replay of `lenny/create_session` on another replica returns the session without making its token available there. A deployment with one gateway replica, or a load balancer that keeps an MCP client on one replica, is not affected.

## Suggested resolution

None in the gateway: change 0138 removes the edge MCP client tools (step 0138.S6), and its adapters generate or derive and keep the token as any other client does (decision 5 of change 0182). Until then, the MCP documentation states the limit.
