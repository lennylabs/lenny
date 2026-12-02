---
id: GATE-I43
status: closed
kind: question
severity: low
requirements: []
closed: fixed
closed-by: fix/gate-i43-blocker-domain-issues-only
---

# Findings marked open in the frozen gap records resolve as register blockers forever

## Specification

`tests/registers/README.md` states that a register `blocker:` names an open item, and that a row fails once its blocker closes. `issues/README.md` states that `BUILD-GAPS.md` and `TEST-GAPS.md` "stay frozen at the root as records".

## Evidence

- `openFindingIDs` in `cmd/lenny-test/cmd_validate_yaml.go` adds to the blocker domain every finding the two gap records mark `— OPEN`. About 1,744 identifiers resolve this way, checked on 2026-12-01.
- Sixteen of them are the `legacy:` identifiers of issues under `issues/closed/`, such as F-10.2.32 and the legacy identifiers of CAPISES-I1, PKI-I1, and PKI-I2. Because the records are frozen, their open markers never change.
- No register names a finding identifier as a blocker today, so the defect is latent. It predates branch `records/retire-remediation-plan`, which states that an item leaves the domain when it closes.
- Found by the general merge-gate reviewer of that branch on 2026-12-01 (finding 2).

## Gap

A register row whose blocker names a finding identifier never fails when the finding's work closes, so the row outlives its reason until its expiry.

## Suggested resolution

A question for the owner. Options:

- (a) Drop the gap-record findings from the blocker domain, so that only open or planned issues resolve. Every finding that still matters already has a migrated issue.
- (b) Keep them, and leave out every finding identifier that a `legacy:` field under `issues/closed/` names.
- (c) Leave it while no register uses a finding identifier.

Recommendation: (a). The change edits `cmd/lenny-test/` and takes the merge-gate review.

## Decision

The owner answered "GATE-I42 and 43: ok" on 2026-12-01, which settles this issue as option (a). The blocker domain of `cmd/lenny-test/cmd_validate_yaml.go` drops the findings of `BUILD-GAPS.md` and `TEST-GAPS.md`, so that only open or planned issues resolve a `blocker:`. The fix edits `openItemIDs`, which the branch that deletes the remediation plan also edits, so it lands after that branch, on its own fix branch with the merge-gate review.

## Resolution

Branch `fix/gate-i43-blocker-domain-issues-only` carries out option (a). `repoRegisterRules` in `cmd/lenny-test/cmd_validate_yaml.go` resolves a blocker against `openIssueIDs` alone, and `openItemIDs` and `openFindingIDs`, which added the findings `BUILD-GAPS.md` and `TEST-GAPS.md` mark `— OPEN`, are removed. Before the change, the blockers of the registers under `tests/registers/` named ADAPTER-I4, ADAPTER-I5, and CHGWPOD-I1 and no finding identifier, so no register entry changes. `TestOpenItemDomainHoldsOpenIssuesOnly` and `TestRegisterBlockerNamingGapRecordFindingFails` in `cmd/lenny-test/cmd_validate_yaml_test.go` pin that a finding either gap record marks OPEN does not resolve, and the fixtures of the injected resolver name issue identifiers. `tests/registers/README.md` ("Ratchet rules") states the domain.
