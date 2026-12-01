---
id: LOPSSVC-I8
status: open
kind: spec-defect
severity: low
requirements: []
legacy: F-25.4.36
---

# The §25.4 Tier 2 guarantee says a Redis Cluster failover loses no writes

## Specification

§25.4 The `lenny-ops` Service, **Tier Transitions and Split-Brain Prevention**: "Sentinel failover may lose very recent writes; Redis Cluster does not".

## Evidence

- Redis Cluster replicates asynchronously, so a primary failover can lose acknowledged writes as a Sentinel failover can.
- BUILD-GAPS F-25.4.36 records two defects, filed from proposal 0099 on 2026-10-25. Step 0184.S2 closes the step-2 half (the epoch filter) and leaves this half open (0184 "Scope").
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

The Tier 2 guarantee overstates Cluster durability, which bears on the exclusivity a Tier 2 lock provides across a failover.

## Suggested resolution

Awaits the LOPSSVC area's M3 triage under v1 decision 9. The fix corrects the Cluster durability statement and states what it means for a Tier 2 lock across a failover.
