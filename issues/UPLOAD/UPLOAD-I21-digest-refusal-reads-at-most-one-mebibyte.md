---
id: UPLOAD-I21
status: open
kind: build-gap
severity: low
requirements: []
---

# The refusal of `uploadTokenDigest` on other REST routes reads only JSON bodies of at most one mebibyte

## Specification

§7.1 **`uploadToken` format and security properties.**, **Upload phase:**: "Every route and tool other than those that open an upload phase, including the platform tools a pod calls, refuses a request that carries `uploadTokenDigest` with `400 VALIDATION_ERROR`, `details.fields[0].field` `uploadTokenDigest`."

## Evidence

- `pkg/gateway/api/pipeline/upload_digest.go` wraps every route the API front's pipeline mounts, except the four that open an upload phase and the upload routes (`/upload` and `/upload-archive`), whose bodies are file content the route reads after its upload token check. It reads a body only for a POST, PUT, or PATCH whose `Content-Type` is JSON or unset, and at most `maxDigestScanBytes` (1 MiB) of it ahead of the handler; it decodes the first JSON value, as the handlers' decoders do.
- `POST /v1/sessions/start` refuses the field in its own handler (`decodeCreateAndStartRequest`), whatever the body's length or content type, and every MCP tool refuses it in `pkg/gateway/platformtools/mcp/upload_digest.go`.
- Found by the review of step 0182.S1 on 2026-11-27.

## Gap

A body that carries `uploadTokenDigest` on a route that opens no upload phase is not refused when it is longer than 1 MiB, when its `Content-Type` is not JSON, or when the route is an upload route. Those routes ignore the field, so no upload phase opens; only the refusal that §7.1 states is missing.

## Suggested resolution

Either state in §7.1 that the refusal applies to the routes and tools that create a session, which hold it whatever the body's length, or check the field in each JSON decoder of the session paths, for example through a shared decode helper that refuses the member.
