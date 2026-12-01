---
id: RESUME-I1
status: open
kind: build-gap
severity: low
requirements: []
legacy: F-4.7.34
---

# The `Binder.Bind` doc comment names the combined create-and-start path as a caller, while its only production caller is the §7.3 resume rebuild

## Specification

§7.3 Retry and Resume, **Resume driver.** (the snapshotless rebuild); §4.7 Runtime Adapter.

## Evidence

- The comment on `Binder.Bind` (`pkg/gateway/core/session/podsession/binder.go`) says Bind serves "the §4.7 combined create-and-start path and the test harness", checked on 2026-11-30, while the combined route runs its own claim and launch (`create_and_start.go`) and the resume rebuild calls `Bind`.
- BUILD-GAPS F-4.7.34 records the defect, filed from proposal 0085 on 2026-10-29.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires. The re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" makes it a plain commit.

## Gap

A reader of the comment attributes `Bind`'s retry-on-a-fresh-pod contract to the combined route, which does not call `Bind`.

## Suggested resolution

Plain commit, comment only: name the §7.3 resume rebuild as the production caller and keep the test-harness mention.
