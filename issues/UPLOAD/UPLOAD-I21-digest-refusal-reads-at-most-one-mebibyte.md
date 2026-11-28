---
id: UPLOAD-I21
status: open
kind: build-gap
severity: low
requirements: []
---

# The refusal of `uploadTokenDigest` on other REST routes reads at most one mebibyte of the body

## Specification

§7.1 **`uploadToken` format and security properties.**, **Upload phase:**: "Every route and tool other than those that open an upload phase, including the platform tools a pod calls, refuses a request that carries `uploadTokenDigest` with `400 VALIDATION_ERROR`, `details.fields[0].field` `uploadTokenDigest`."

## Evidence

- `pkg/gateway/api/pipeline/upload_digest.go` wraps every route of the session paths except the four that open an upload phase. It reads at most `maxDigestScanBytes` (1 MiB) of a JSON body ahead of the handler; a longer body reaches the handler unchecked.
- `POST /v1/sessions/start` refuses the field in its own handler (`decodeCreateAndStartRequest`), whatever the body's length, and every MCP tool refuses it in `pkg/gateway/platformtools/mcp/upload_digest.go`.

## Gap

A JSON body longer than 1 MiB on a route that opens no upload phase is not refused when it carries `uploadTokenDigest`. Those routes ignore the field, so no upload phase opens; only the refusal that §7.1 states is missing.

## Suggested resolution

Either state in §7.1 that the refusal applies to the routes and tools that create a session, which hold it whatever the body's length, or check the field in each JSON decoder of the session paths, for example through a shared decode helper that refuses the member.
