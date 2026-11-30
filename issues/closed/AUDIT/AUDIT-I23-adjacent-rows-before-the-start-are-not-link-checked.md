---
id: AUDIT-I23
status: closed
kind: question
severity: low
requirements: []
change: 0180.S3
closed: fixed
closed-by: 0180.S3
---

# The verifiers do not check the link between adjacent rows before the start of the link checks

## Specification

§11.7 (Audit Logging), **Start of the link checks**: a `gdpr.*` row before the first row that is not `gdpr.*` is checked alone. Decisions 3 and 8 of change 0180.

## Evidence

- `Chain.Verify`, `Chain.classifyRow` (`pkg/audit/chain.go`), and `verifyChainWindow` (`pkg/audit/integrity/continuity.go`) check no link of a row before the start, and not the start row's own link unless it is sequence number 1.
- The sweep deletes a prefix, so two rows with adjacent sequence numbers that both remain were never separated by a deleted row, and their link holds unless one was changed.
- Found by the security review of step 0180.S2 on 2026-11-29.

## Gap

An unmarked rewrite of a `gdpr.*` row before the start, and an insertion before the start, are undetected until step 0180.S3 even when the changed row's successor is adjacent and present.

## Suggested resolution

Change 0180, decision 13, which step 0180.S3 builds.
