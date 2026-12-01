---
id: REDIS-I1
status: open
kind: build-gap
severity: medium
requirements: []
legacy: [F-12.4.32, F-12.4.33, F-12.4.36]
---

# A Redis concern split onto its own instance has no Sentinel or Cluster topology, the event bus broadcasts on a Cluster, and the chart cannot run the migration target beside Sentinel

## Specification

§12.4 Redis HA and Failure Modes: **Logical separation of Redis concerns** (the Coordination instance on Sentinel, Cluster sharding for the Quota / Rate Limiting instance at scale), the separation table's **Cache / Pub-Sub** row ("Pub/sub fan-out is CPU-intensive and should not compete with lease renewals"), **Shared Redis topology.**, and the Redis Cluster migration pre-plan, step 4(a) ("Deploy the Cluster in parallel with the existing Sentinel instance"); §17.8.2 Capacity Tier Reference.

## Evidence

- `redistopology.Build` (`pkg/storage/redistopology/redistopology.go`) builds each per-concern client from the base template with the Sentinel and Cluster addresses cleared, so a per-concern URL yields a single-node client (F-12.4.32).
- The event bus publishes with classic `PUBLISH` (`pkg/storage/eventbus/eventbus.go`, `pkg/storage/pubsub/bus.go`), which a Redis Cluster forwards to every node (F-12.4.33).
- `charts/lenny/templates/redis-sentinel.yaml` renders only for the `sentinel` provider and `redis-cluster.yaml` only for `cluster`, both under `redis.deploy` (F-12.4.36).
- BUILD-GAPS F-12.4.32, F-12.4.33, and F-12.4.36 record the defects, filed from proposal 0099 on 2026-10-24 and 2026-10-25; F-12.4.35, filed with them, is closed. Re-checked on 2026-11-30.
- Filed on 2026-11-30 from `gateway-runtime-comms-remediation.md`, which the v1 program retires; the re-assessed carry-over of the decision document "Retiring the gateway-runtime remediation plan" sends it to this area's M3 triage, because no change's topic covers it.

## Gap

An operator who splits a concern when its ceiling signals fire gets one Redis node for that concern, with no Sentinel failover or Cluster sharding. On a shared Cluster, event fan-out reaches the primaries that hold coordination leases. An operator who deployed Redis through the chart cannot follow migration step 4(a) within the release.

## Suggested resolution

Awaits the REDIS area's M3 triage under v1 decision 9. The fix gives each concern Sentinel and Cluster address settings and builds each per-concern client with that topology, measures Cluster broadcast load against the §12.4 thresholds and evaluates sharded `SPUBLISH`, and decides whether the chart renders a migration-target Cluster or §12.4 names a separate release.
