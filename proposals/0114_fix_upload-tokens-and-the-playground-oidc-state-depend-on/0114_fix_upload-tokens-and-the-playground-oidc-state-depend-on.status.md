---
proposal: 0114_fix_upload-tokens-and-the-playground-oidc-state-depend-on
title: Upload tokens and playground OIDC state fail across gateway replicas
kind: fix
status: Superseded
drafted-date: 2026-11-01
drafted-by: change-proposal
reviewed-date: 2026-11-01
reviewed-by: change-proposal
approved-date: 2026-11-01
approved-by: jaf
implemented-date: 
implemented-by: 
---

## Review history

On 2026-11-01, the adversarial review loops ran on this proposal. Both loops converged.

- Spec loop: 5 rounds, converged. The loop ran 2 full-pool sweeps.
- Non-spec loop: 4 rounds, converged. The loop ran 1 full-pool sweep.

The two loops fixed 23 findings in total. Both loops converged, so no finding from the run remains open.

## Status

Superseded on 2026-11-30, before implementation. Under the record corrections of the retirement of `gateway-runtime-comms-remediation.md`, which the owner approved on 2026-11-30 ("go ahead with 1 and 2"), this record states where each half went. The upload-token half was replaced by change 0177 (shared upload-token keys, whose step 0177.S1 closed UPLOAD-I1 and F-7.1.31) and change [0182](../../changes/0182-client-chosen-upload-secret/change.md) (client-chosen upload secret, whose step 0182.S2 retired the restore and the upload-token key ring). The playground OIDC state half, F-27.3.16, is carried by step 0149.S6 of change [0149](../../changes/0149-tenant-scoping-identity/change.md), which keeps the login state in a server-side record that every replica reads. The proposal is kept as a record and is not built.
