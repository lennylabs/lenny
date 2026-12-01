---
id: APICONV-I31
status: closed
kind: spec-defect
severity: low
requirements: []
closed: fixed
closed-by: 0182.S1
legacy: F-15.1.69
---

# `UPLOAD_TOKEN_INVALID` was absent from the §15.1 error catalog, so the MCP surface classified it as transient

## Specification

§15.1 REST API, the error-code catalog; §15.2.1 item 3 (the shared error taxonomy).

## Evidence

- BUILD-GAPS F-15.1.69 recorded the defect, and it still reads OPEN there.
- Step 0182.S1 added the row (`spec/15_external-api-surface.md`, `UPLOAD_TOKEN_INVALID` | `PERMANENT` | 401, commit `ffe7ef37a`) and the classifier entry (`pkg/api/errorclassify/errorclassify.go`, commit `56e982256`).

## Gap

An MCP client retried a token that can never verify, and the two surfaces disagreed on the classification of one refusal.

## Suggested resolution

Fixed by 0182.S1. Filed closed on 2026-11-30 so the open gap-record entry resolves to its fix.
