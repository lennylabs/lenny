---
proposal: 0084_fix_on-a-pool-with-sessionpolicy-maxconcurrentsessions-1-one-run
title: Intra-pod MCP and direct-mode usage cannot attribute calls on concurrent pools
kind: fix
status: Superseded
drafted-date: 2026-09-26
drafted-by: change-proposal
reviewed-date: 
reviewed-by: 
approved-date: 
approved-by: 
implemented-date: 
implemented-by: 
---

## Review history

No adversarial review run has completed. This is a first draft written for a later run of the change-proposal workflow in review mode.

## Status

Superseded on 2026-11-30. Under the record corrections of the retirement of `gateway-runtime-comms-remediation.md`, which the owner approved on 2026-11-30 ("go ahead with 1 and 2"), this draft is superseded by change [0145](../../changes/0145-session-isolation/change.md) (session isolation): its decision D4 has a runtime process serve at most one session over its life and gives each slot its own container and socket names, so no intra-pod connection or token frame needs a session address, and change [0133](../../changes/0133-llm-upstreams-and-cost-budgets/change.md) removes direct mode and the `llm_request_completed` frame. The draft is kept as a record and is not built.
