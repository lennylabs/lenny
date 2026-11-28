---
id: UPLOAD-I23
status: open
kind: doc-gap
severity: low
requirements: []
---

# The upload token is defined on several documentation pages

## Specification

`.claude/rules/doc-content.md`: each concept is introduced once, on the page that owns it, and other pages link to it.

## Evidence

- `docs/api/rest.md` "Upload token" and `docs/client-guide/session-lifecycle.md` "Upload token" each define the token's format, digest, presentation, and retries; `docs/client-guide/wire-format.md`, `docs/operator-guide/security.md`, and `docs/reference/glossary.md` restate the format.
- Found by the review of step 0182.S1 on 2026-11-27.

## Gap

A later change to the token's contract has to be made on each page, and the pages can drift apart.

## Suggested resolution

Keep the full definition on `docs/client-guide/session-lifecycle.md` (which holds the SDK seed derivation and its test vector), keep the verification table on `docs/api/rest.md`, and link to them from the other pages.
