---
id: UPLOAD-I22
status: planned
kind: spec-defect
severity: medium
requirements: []
change: 0149.S3
---

# A pod runtime reaches the edge MCP client tools as the session owner

## Specification

§7.1 **`uploadToken` format and security properties.**, **Upload phase:**: "A session that `POST /v1/sessions/start` or `lenny/create_and_start_session` creates, a child session that `lenny/delegate_task` creates, and any other session a pod creates have no upload phase". §10.2 **Session ownership.** grants a session's owner access to its sessions.

## Evidence

- The pod tool bridge dispatches a runtime's `tools/call` on the gateway's MCP server (`pkg/gateway/platformtools/toolbridge/toolbridge.go`, `b.tools.DispatchTool`), whose catalog holds the edge client tools.
- The runtime's principal is `authmw.Principal{Subject: sess.UserID, TenantID: sess.TenantID, SessionID: sessionID, CallerType: AgentCallerType}` with no roles (`pkg/gateway/core/session/sessionserver/tools_seam_core.go`, `WithSessionPrincipal`). In a single-tenant deployment a principal with no roles passes the permission gate (`rbac_gate.go`, `return !s.multiTenant`), and the ownership check compares the subject only (`if row.UserID == p.Subject`).
- A runtime can therefore call `lenny/create_session`, whose row records the marker `secret`, and the other edge client tools, such as `lenny/start_session` and `lenny/terminate_session`, on every session of its owner.
- Step 0182.S1 binds the upload token that `lenny/create_session` keeps to the caller that created it and never presents it to a caller of type `agent` (`pkg/gateway/platformtools/mcptools/upload_secrets.go`), so a runtime gains no upload or finalize of a session the owner's MCP client created, and a session a runtime creates through `lenny/create_session` has a token no caller can present.
- Found by the review of step 0182.S1 on 2026-11-27.

## Gap

The edge client tools do not refuse an agent caller, so a runtime acts on its owner's other sessions through them in a single-tenant deployment, and a session it creates through `lenny/create_session` records an upload phase that §7.1 says such a session does not have.

## Suggested resolution

Refuse callers of type `agent` on the edge client tools, or keep the client tools out of the catalog the pod tool bridge serves. Change 0138 removes the edge client tools; until then the owner decides whether pods may reach them.

## Resolution

The owner answered in chat on 2026-11-28, "UPLOAD-I22: (a) plan into 0149.S3": step 0149.S3, whose allow-list of the intra-pod tool surface (F-9.1.13) keeps the client lifecycle tools off a runtime's surface, closes this issue, with no interim fix. Change 0138 removes the edge client tools later.
