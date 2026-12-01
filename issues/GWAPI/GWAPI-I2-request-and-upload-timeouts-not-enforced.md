---
id: GWAPI-I2
status: open
kind: build-gap
severity: medium
requirements: []
legacy: F-11.3.44
---

# No gateway code enforces the §11.3 request timeout or upload timeout

## Specification

§11.3 Timeouts and Cancellation: the "Request timeout" row (30 s, `gateway.requestTimeoutSeconds`, configurable) and the "Upload timeout" row (300 s, `gateway.uploadTimeoutSeconds`, configurable).

## Evidence

- The REST `http.Server` in `cmd/lenny-gateway/httpsurface.go` sets only `ReadHeaderTimeout: 10 * time.Second`, as does the holder forward listener (`cmd/lenny-gateway/holder_forward_listener.go`).
- No flag, chart value, middleware, or handler named for either timeout exists under `cmd/lenny-gateway` or `pkg/gateway`, checked on 2026-11-30.
- BUILD-GAPS F-11.3.44 records the defect, filed from proposal 0101 on 2026-10-26.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

A REST request, including a mid-session upload and an off-holder forward, runs with no server-side deadline, so a stalled handler or downstream holds the connection and its goroutine for as long as the client waits, and neither configurable value exists.

## Suggested resolution

Awaits the GWAPI area's M3 triage under v1 decision 9. The fix states which routes each timeout bounds (event streams, long-poll routes, and turn-length message routes cannot take a 30-second bound), adds the two settings, and bounds the request context per route.
