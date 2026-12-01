---
proposal: 0096_new_cross-tenant-reuse-on-in-place-pools-by-resetting-the-tenant-pin
title: Cross-tenant reuse on in-place pools by resetting the tenant pin after a proven runtime restart
kind: new
status: Superseded
drafted-date: 2026-10-22
drafted-by: change-proposal
reviewed-date: 
reviewed-by: 
approved-date: 
approved-by: 
implemented-date: 
implemented-by: 
---

## Review history

On 2026-10-22, this proposal was split out of proposal 0087 (part 2 of the supervised runtime process) as a skeleton. No review run has executed against it.

## Status

Superseded on 2026-11-30. Under the record corrections of the retirement of `gateway-runtime-comms-remediation.md`, which the owner approved on 2026-11-30 ("go ahead with 1 and 2"), this draft skeleton is superseded by change [0136](../../changes/0136-placement/change.md) (placement), whose step 0136.S1 removes `recycle.allowCrossTenantReuse`, and by change [0145](../../changes/0145-session-isolation/change.md), whose decisions D4 and D39 end the runtime process with its session and remove the `in-place` scrub profile. The draft is kept as a record and is not built.
