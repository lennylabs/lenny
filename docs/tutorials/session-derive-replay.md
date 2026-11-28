---
layout: default
title: "Session Derive and Replay"
parent: Tutorials
nav_order: 11
---

# Session Derive and Replay

**Persona:** Client Developer | **Difficulty:** Intermediate

Lenny supports two ways to build on completed sessions: derive (fork a session's workspace into a new session) and replay (re-run a session's prompt history against a different runtime). Derive supports iterative development; replay supports regression testing across runtime versions.

## Prerequisites

- Lenny running locally via `docker compose up`
- At least one completed session
- Two runtime versions registered (for the replay step)
- Familiarity with [Your First Session](first-session)
- curl and jq installed

---

## Step 1: Create and Complete a Session

Run a session through the standard lifecycle:

Each session that opens an upload phase (create, derive, and replay) needs a new upload token that the client generates: the request carries the token's SHA-256 digest, and the uploads and the finalize carry the token. The `new_upload_token` helper below sets both. On macOS, use `shasum -a 256` in place of `sha256sum`.

```bash
new_upload_token() {
  UPLOAD_TOKEN=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=')
  UPLOAD_TOKEN_DIGEST=$(printf %s "$UPLOAD_TOKEN" | sha256sum | cut -d' ' -f1)
}

# Create
new_upload_token
SESSION_ID=$(curl -s -X POST http://localhost:8080/v1/sessions \
  -H "Content-Type: application/json" \
  -d "{\"runtime\": \"claude-worker\", \"uploadTokenDigest\": \"${UPLOAD_TOKEN_DIGEST}\"}" | jq -r '.session_id')

# Upload a file; the response carries its uploadRef
echo "package main\nfunc main() { println(\"hello\") }" > /tmp/main.go
UPLOAD_REF=$(curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/upload" \
  -H "X-Lenny-Upload-Token: ${UPLOAD_TOKEN}" \
  --data-binary @/tmp/main.go | jq -r '.uploadRef')

# Finalize with a workspace plan that places the upload at main.go, then start
curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/finalize" \
  -H "X-Lenny-Upload-Token: ${UPLOAD_TOKEN}" \
  -H "Content-Type: application/json" \
  -d "{\"workspacePlan\":{\"schemaVersion\":1,\"sources\":[{\"type\":\"uploadFile\",\"path\":\"main.go\",\"uploadRef\":\"${UPLOAD_REF}\"}]}}"

curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/start" \
  -H "Content-Type: application/json" -d '{}'

# Send a message
curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/messages" \
  -H "Content-Type: application/json" \
  -d '{"input": [{"type": "text", "inline": "Add error handling to main.go"}]}'

# Terminate
curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/terminate" \
  -H "Content-Type: application/json" -d '{}'
```

The session is now in `completed` state, and the gateway exports its final workspace to durable storage.

---

## Step 2: Derive a New Session

Derive creates a new session pre-populated with the source session's workspace. The derived session has its own independent lifecycle.

```bash
new_upload_token
DERIVED_TOKEN=${UPLOAD_TOKEN}
DERIVED=$(curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/derive" \
  -H "Content-Type: application/json" \
  -d "{\"uploadTokenDigest\": \"${UPLOAD_TOKEN_DIGEST}\"}")

echo $DERIVED | jq .
```

Expected response:

```json
{
  "session_id": "sess_02...",
  "workspaceSnapshotSource": "sealed",
  "workspaceSnapshotTimestamp": "2026-04-12T10:20:00Z"
}
```

The derived session starts in `created` state and holds a copy of the source's workspace. Uploaded files are applied over that copy, so an uploaded file replaces the copied file at the same path. Upload additional files with the token whose digest the derive request sent, finalize, and start it:

```bash
DERIVED_ID=$(echo $DERIVED | jq -r '.session_id')

curl -s -X POST "http://localhost:8080/v1/sessions/${DERIVED_ID}/finalize" \
  -H "X-Lenny-Upload-Token: ${DERIVED_TOKEN}" \
  -H "Content-Type: application/json" -d '{}'

curl -s -X POST "http://localhost:8080/v1/sessions/${DERIVED_ID}/start" \
  -H "Content-Type: application/json" -d '{}'

curl -s -X POST "http://localhost:8080/v1/sessions/${DERIVED_ID}/messages" \
  -H "Content-Type: application/json" \
  -d '{"input": [{"type": "text", "inline": "Now add unit tests for main.go"}]}'
```

The derived session has the modified `main.go` from the source session, so the agent can build on previous work.

Deriving from live sessions: by default, derive requires the source session to be in a terminal state. To derive from a running session, pass `"allowStale": true`; this uses the most recent checkpoint snapshot.

---

## Step 3: Replay Against a Different Runtime

Replay re-runs the source session's prompt history against a different runtime version. Use it for regression testing runtime upgrades.

```bash
new_upload_token
REPLAY=$(curl -s -X POST "http://localhost:8080/v1/sessions/${SESSION_ID}/replay" \
  -H "Content-Type: application/json" \
  -d "{
    \"targetRuntime\": \"claude-worker-v2\",
    \"replayMode\": \"prompt_history\",
    \"uploadTokenDigest\": \"${UPLOAD_TOKEN_DIGEST}\"
  }")

echo $REPLAY | jq .
```

Expected response:

```json
{
  "session_id": "sess_03...",
  "sessionIsolationLevel": {
    "executionMode": "session",
    "isolationProfile": "runc"
  }
}
```

The replayed session:
1. Gets the source session's sealed workspace
2. Receives the same prompt history as input
3. Runs against `claude-worker-v2` instead of the original runtime
4. Proceeds through the standard lifecycle independently

**Replay modes:**
- `prompt_history` (default): Replays the full prompt sequence from the source transcript.
- `workspace_derive`: Starts with the source workspace but no pre-loaded prompts (clean start with identical filesystem).

**Constraints:**
- The source session must be in a terminal state (otherwise returns `REPLAY_ON_LIVE_SESSION`).
- The target runtime must have the same `executionMode` as the source (otherwise returns `INCOMPATIBLE_RUNTIME`).

---

## Key Concepts

- Derive forks a workspace for iterative development; continue where a previous session left off.
- Replay runs the same prompts against a different runtime for regression testing.
- Both operations create independent sessions with their own credentials and lifecycle.
- Workspace snapshots come from the sealed workspace (terminal sessions) or the latest checkpoint (`allowStale: true`).

---

## Next Steps

- [Evaluation Scoring](evaluation-scoring): submit eval scores to compare replay results
- [REST API Reference](../api/rest): derive and replay endpoint details
- [Error Catalog](../reference/error-catalog): `DERIVE_ON_LIVE_SESSION`, `REPLAY_ON_LIVE_SESSION`, `INCOMPATIBLE_RUNTIME`
