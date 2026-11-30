---
layout: default
title: Metrics Reference
parent: Reference
nav_order: 2
---

# Metrics Reference
{: .no_toc }

Complete reference for all Prometheus metrics emitted by Lenny platform components. Each metric includes its type, labels, description, emitting component, and associated alert rules or HPA configuration.

<details open markdown="block">
  <summary>Table of contents</summary>
  {: .text-delta }
- TOC
{:toc}
</details>

---

## Gateway metrics

### Core gateway metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_gateway_active_sessions` | Gauge | `service_instance_id` | Number of sessions coordinated by this gateway replica. Postgres-backed count; lags real goroutine pressure. | `GatewaySessionBudgetNearExhaustion` alert (capacity ceiling signal only -- NOT an HPA trigger). |
| `lenny_gateway_active_streams` | Gauge | `service_instance_id` | In-flight streaming connections per replica. | Secondary HPA metric. |
| `lenny_gateway_request_queue_depth` | Gauge | `service_instance_id` | Requests queued awaiting a handler goroutine. Reflects instantaneous back-pressure. | **Primary Horizontal Pod Autoscaler (HPA) scale-out trigger.** Target `averageValue: 10` at Growth size. |
| `lenny_gateway_gc_pause_p99_ms` | Gauge | `service_instance_id` | Process-level P99 GC pause per replica. Sustained >50 ms signals shared-process boundary pressure. | `Tier3GCPressureHigh` alert; signal that the LLM routing subsystem should be extracted. |
| `lenny_gateway_gc_pause_fleet_p99_ms` | Gauge | -- | 99th-percentile GC pause aggregated across all active gateway replicas. Computed as `max(lenny_gateway_gc_pause_p99_ms)` over all instances. | `Tier3GCPressureHigh` alert; aggregate health indicator for Scale-size deployments. |
| `lenny_gateway_rejection_rate` | Gauge | `service_instance_id` | Requests rejected with 429/503 per second per replica. | Leading HPA scale-out indicator. |

### Gateway drain and preStop metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_prestop_cap_selection_total` | Counter | `pool`, `service_instance_id`, `source`: `postgres`, `postgres_null`, `cache_hit`, `cache_miss_max_tier` | Emitted once per preStop Stage 2 tier selection. Distinguishes whether the tiered cap was selected from Postgres with a non-null value (`postgres`), Postgres returning `NULL` for a fresh session with the 90s conservative fallback (`postgres_null`), the in-replica cache (`cache_hit`), or Postgres unreachable with 90s fallback (`cache_miss_max_tier`). | `PreStopCapFallbackRateHigh` alert (evaluates the combined `postgres_null + cache_miss_max_tier` share per-replica). |
| `lenny_prestop_barrier_target_source_total` | Counter | `pool`, `source`: `postgres`, `cache_fallback` | Emitted once per preStop `CheckpointBarrier` fan-out invocation. Distinguishes whether the barrier-target set was sourced from the Postgres `coordination_lease` table (steady-state) or from the in-memory lease cache (Postgres read failure). | Operational monitoring (correlates with `DualStoreUnavailable`). |
| `lenny_circuit_breaker_cache_stale_seconds` | Gauge | -- | Wall seconds since the AdmissionController's in-process circuit-breaker cache was last successfully refreshed from Redis; 0 under healthy steady-state polling; monotonically increasing when Redis is unreachable. | `CircuitBreakerStale` alert. |
| `lenny_circuit_breaker_cache_stale_serves_total` | Counter | `outcome`: `rejected` \| `admitted` | Every admission decision served against a cache not refreshed within the 5s poll interval. `outcome="admitted"` is the security-salient case. | `CircuitBreakerStale` alert (alert body includes rate by outcome). |

### HPA metric roles

| Metric | Role | Where used |
|:-------|:-----|:-----------|
| `lenny_gateway_request_queue_depth` | Primary HPA scale-out trigger | HPA / KEDA ScaledObject |
| `lenny_gateway_active_streams` | Secondary HPA metric | HPA / KEDA ScaledObject |
| `lenny_gateway_active_sessions / maxSessionsPerReplica` | Capacity ceiling alert, NOT an HPA trigger | `GatewaySessionBudgetNearExhaustion` alert only |

---

## Gateway subsystem metrics

Each gateway subsystem (Stream Proxy, Upload Handler, MCP Fabric, LLM Proxy) emits the following templated metrics. Replace `{subsystem}` with `stream_proxy`, `upload_handler`, `mcp_fabric`, or `llm_proxy`.

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_gateway_{subsystem}_request_duration_seconds` | Histogram | `subsystem` | Per-request latency for the subsystem. |
| `lenny_gateway_{subsystem}_errors_total` | Counter | `subsystem`, `error_type` | Error count per subsystem. |
| `lenny_gateway_{subsystem}_queue_depth` | Gauge | `subsystem` | Queue depth for the subsystem. |
| `lenny_gateway_{subsystem}_circuit_state` | Gauge | `subsystem` | Circuit breaker state: 0=closed, 1=half-open, 2=open. |

### Stream Proxy extraction-threshold metrics

| Metric | Type | Labels | Description | Extraction threshold |
|:-------|:-----|:-------|:------------|:---------------------|
| `lenny_stream_proxy_queue_depth` | Gauge | `pool` | Stream proxy queue depth. | >500 sustained for >=5 min. |
| `lenny_stream_proxy_goroutines` | Gauge | `service_instance_id` | Active goroutines in the stream proxy. | -- |
| `lenny_stream_proxy_p99_attach_latency_seconds` | Gauge | `pool` | Pre-computed P99 latency for session attach operations. | >0.8 s (800 ms) sustained for >=5 min. |

### Upload Handler extraction-threshold metrics

| Metric | Type | Labels | Description | Extraction threshold |
|:-------|:-----|:-------|:------------|:---------------------|
| `lenny_upload_handler_active_uploads` | Gauge | `pool` | Currently active upload operations. | >200 concurrent sustained. |
| `lenny_upload_handler_queue_depth` | Gauge | `pool` | Upload handler queue depth. | -- |
| `lenny_upload_handler_p99_latency_seconds` | Gauge | `pool` | Pre-computed P99 upload latency. | -- |

### MCP Fabric extraction-threshold metrics

| Metric | Type | Labels | Description | Extraction threshold |
|:-------|:-----|:-------|:------------|:---------------------|
| `lenny_mcp_fabric_active_delegations` | Gauge | `pool` | Currently active delegation operations. | >1,000 concurrent sustained. |
| `lenny_mcp_fabric_goroutines` | Gauge | `service_instance_id` | Active goroutines in the MCP Fabric. | -- |
| `lenny_mcp_fabric_p99_orchestration_latency_seconds` | Gauge | `pool` | Pre-computed P99 delegation orchestration latency. | >2.0 s (2,000 ms) sustained. |

### LLM Proxy extraction-threshold metrics

| Metric | Type | Labels | Description | Extraction threshold |
|:-------|:-----|:-------|:------------|:---------------------|
| `lenny_gateway_llm_proxy_active_connections` | Gauge | -- | Active upstream LLM connections held by the gateway's LLM routing subsystem. This is the canonical metric name used by the Tier 3 extraction-readiness ratio. | >2,000 sustained or >60% of `maxConcurrent`. |
| `lenny_llm_proxy_upstream_goroutines` | Gauge | `service_instance_id` | Goroutines handling upstream LLM streams. | -- |
| `lenny_llm_proxy_p99_ttfb_seconds` | Gauge | `pool`, `provider` | Pre-computed P99 time-to-first-byte for upstream LLM requests. | -- |

### LLM translator metrics

Emitted by the gateway when `deliveryMode: proxy` pools are active. The gateway talks to LLM providers on behalf of agent pods, so pods never hold real API keys — the keys are held only in the gateway process's memory, and credential rotation does not interrupt traffic. See [Security](../operator-guide/security.md#llm-proxy) for the trust boundary and [external LLM proxy](../operator-guide/external-llm-proxy.md) for deployer integrations with third-party routing gateways.

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_gateway_llm_proxy_request_duration_seconds` | Histogram | `pool`, `provider`, `proxy_dialect` | End-to-end time from the gateway's LLM routing subsystem receiving the request to response completion, including in-process translation and upstream provider latency. | -- |
| `lenny_gateway_llm_translation_duration_seconds` | Histogram | `pool`, `provider`, `proxy_dialect`, `direction`: `request`, `response` | Wall-clock time the gateway spends converting between the dialect exposed to the runtime and the upstream provider's wire format, per request or response leg. Upstream network time is excluded; this histogram measures translator CPU only. Subcomponent of `lenny_gateway_llm_proxy_request_duration_seconds`. | -- |
| `lenny_gateway_llm_translation_errors_total` | Counter | `pool`, `provider`, `error_type`: `unsupported_field`, `schema_mismatch`, `auth_failed`, `timeout`, `streaming_interrupted`, `upstream_4xx`, `upstream_5xx` | Translator failures by category. `schema_mismatch` covers both incoming pod-request validation and upstream response-shape drift. `upstream_5xx` feeds the LLM routing subsystem's circuit breaker; `auth_failed` triggers the Fallback Flow. | `LLMTranslationSchemaDrift` (Warning). |
| `lenny_gateway_llm_upstream_egress_anomaly_total` | Counter | -- | Outbound connection attempts observed from the gateway pod to destinations outside the `allow-gateway-egress-llm-upstream` NetworkPolicy allowlist. Detected via eBPF connection tracking where available, or via NetworkPolicy drop counters as a fallback. The source is transparent to the operator; the metric is always present. | `LLMUpstreamEgressAnomaly` (Critical). |
| `lenny_gateway_token_usage_anomaly_total` | Counter | `tenant_id`, `reason`: `zero_delta`, `implausibly_small` | Direct-mode token-usage integrity signal. In direct mode the pod egresses to the provider directly, so the runtime adapter is the sole observer of token counts and the gateway pulls them over `ReportUsage`. Increments when a direct-mode session under-reports usage: more than the operator-tunable count of consecutive zero-token deltas (`zero_delta`), or a token-per-call ratio below the operator-tunable implausibly-small threshold (`implausibly_small`). `session_id` is excluded as a high-cardinality label; per-session attribution is in structured logs emitted alongside each increment. Steady-state near zero. | `TokenUsageAnomaly` (Warning). |
| `lenny_gateway_max_sessions_per_replica` | Gauge | `delivery_mode`: `proxy`, `direct` | Maximum concurrent sessions this replica can serve under the given delivery mode. Computed at startup from Helm `maxSessionsPerReplica` (direct) or `maxSessionsPerReplicaProxyMode` (proxy). Operators compute the proxy-vs-direct ratio for capacity planning. | -- |

---

## Session metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_session_startup_duration_seconds` | Histogram | `pool`, `runtime_class`, `isolation_profile` | Wall-clock time from pod claim to session ready (excluding file upload). | `StartupLatencyBurnRate`, `StartupLatencyGVisorBurnRate` alerts. |
| `lenny_session_startup_phase_duration_seconds` | Histogram | `phase`, `runtime_class` | Per-phase startup latency (`pod_claim`, `workspace_materialization`, `setup_commands`, `credential_assignment`, `agent_session_start`). | §6.3 per-phase budget validation, including the deployer-controlled setup-command budget (≤ 3s runc / ≤ 1s gVisor recommended). |
| `lenny_session_time_to_first_token_seconds` | Histogram | `pool`, `runtime_class`, `isolation_profile` | Wall-clock time from session start request to first streaming event emitted to client. | `TTFTBurnRate` alert. |
| `lenny_session_pod_released_during_suspension_total` | Counter | `pool`, `tenant_id` | Increments when a suspended session's pod hold ends and the pod or slot is successfully released. An idle suspension, whose hold is zero, also increments it. | Operational monitoring. |
| `lenny_session_suspension_checkpoint_failed_total` | Counter | `pool`, `tenant_id` | Increments when checkpoint attempt before pod release fails. | Operational monitoring. |
| `lenny_session_error_total` | Counter | `tenant_id`, `session_type`, `variant_id` | Session errors by variant. | Experiment rollback triggers. |
| `lenny_session_total` | Counter | `tenant_id`, `session_type`, `variant_id` | Total sessions by variant. | Experiment rollback trigger denominator. |
| `lenny_session_expiry_total` | Counter | `pool`, `reason` | Sessions terminated by a platform expiry clock. Reasons: `max_session_age`, `max_idle_time`. The `max_idle_time` series counts sessions that cannot be idle-suspended and were expired under the `maxClientIdleSeconds` bound, and `suspended` sessions that reached the suspended-session lifetime `gateway.maxSuspendedSessionSeconds`. | Idle-expiry and age-cap monitoring. |

---

## Pool and warm pool metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_warmpool_idle_pods` | Gauge | `pool` | Pods in `idle` state ready to be claimed. Idle pods pinned to a tenant are excluded. | `WarmPoolLow`, `WarmPoolExhausted`, `PodClaimQueueSaturated` alerts. |
| `lenny_warmpool_reserved_pods` | Gauge | `pool` | Pods whose occupancy claim is in the `reserved` hold window, excluded from idle inventory. | Reserved-hold-window monitoring. |
| `lenny_warmpool_pod_startup_duration_seconds` | Histogram | `pool`, `isolation_profile` | Time from pod creation to `idle` state. | `WarmPoolReplenishmentSlow` alert. |
| `lenny_warmpool_replenishment_rate` | Gauge | `pool` | Pods per minute entering `idle` state. | Operational monitoring. |
| `lenny_warmpool_warmup_failure_total` | Counter | `pool`, `runtime_class`, `error_type` | Warm-up and setup failures. The `image_pull_error`, `resource_quota_exceeded`, and `node_pressure` error types count a pod that fails to reach `idle` during warm-up. The `setup_command_failed` error type counts a session whose setup commands fail. | `WarmPoolReplenishmentFailing` alert. |
| `lenny_warmpool_cold_start_total` | Counter | `pool` | Sessions served from cold pod or exhausted pool. | Operational monitoring. |
| `lenny_warmpool_fill_duration_seconds` | Histogram | `pool` | Time from pool creation to reaching `minWarm` ready pods. | Operational monitoring. |
| `lenny_warmpool_claims_total` | Counter | `pool`, `runtime_class` | Warm pod transitions from `idle` to `claimed`. | SDK-warm demotion rate computation. |
| `lenny_warmpool_sdk_demotions_total` | Counter | `pool`, `runtime_class` | SDK-warm pod demoted to pod-warm. | SDK-warm circuit-breaker threshold. |
| `lenny_warmpool_idle_pod_minutes` | Counter | `pool`, `resource_class` | Cumulative idle pod-minutes. | `WarmPoolIdleCostHigh` alert; warm pool cost estimation. |
| `lenny_warmpool_sdk_connect_timeout_total` | Counter | `pool` | SDK warm connection establishment timeouts. | `SDKConnectTimeout` alert. |
| `lenny_pool_bootstrap_mode` | Gauge | `pool` | 1 = bootstrap scaling active, 0 = formula-driven. | `PoolBootstrapMode` alert. |
| `lenny_pool_config_reconciliation_lag_seconds` | Gauge | `pool` | Time since last CRD reconciliation from Postgres. | `PoolConfigDrift` alert. |
| `lenny_pool_draining_sessions_total` | Gauge | `pool` | In-flight sessions during pool drain. | Drain progress monitoring. |
| `lenny_pool_security_degraded` | Gauge | `pool` | `1` while the pool renders nonce-only `SO_PEERCRED` pods (its `deploymentModel: sidecar` runtime sets `requireSoPeercred: false` and the pool carries `acknowledgeNonceOnlyAuth: true`), or while a nonce-only pod remains after the operator reverted the runtime field; `0` otherwise. Published by the WarmPoolController in the same reconcile step that writes the `SecurityDegradedMode=True` condition on the `PodSet`. See [Adapter-Agent Boundary](../operator-guide/security.md#adapter-agent-boundary). | `PoolSecurityDegraded` alert. |
| `lenny_crd_ssa_conflict_total` | Counter | `crd`, `controller` | Increments once per five-consecutive-409 SSA stuck episode on a CRD field a controller does not own; per-resource identity is on the `crd_ssa_conflict_stuck` structured log. | `CRDSSAConflictStuck` alert. |

### Pod claim metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_pod_claim_queue_depth` | Gauge | `pool` | Claim requests waiting for a pod. | `PodClaimQueueSaturated` alert. |
| `lenny_pod_claim_queue_wait_seconds` | Histogram | `pool` | Time spent waiting in the claim queue. | Operational monitoring. |
| `lenny_pod_claim_conflict_total` | Counter | `pool` | Optimistic-lock conflicts during pod claim. | Operational monitoring. |
| `lenny_pod_claim_timeout_total` | Counter | `pool` | Pod claim attempts that timed out. | Operational monitoring. |
| `lenny_pod_claim_fallback_total` | Counter | -- | Postgres-backed fallback claim path activations. | Primary claim path health monitoring. |

### Session recycle and slot metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_pod_scrub_failure_count` | Gauge | `k8s_pod_name`, `pool`, `runtime_class` | Per-pod scrub failure count on a recycling session-mode pod. |
| `lenny_gateway_pod_retirement_total` | Counter | `reason`, `pool`, `runtime_class` | Gateway-initiated pod retirements. Reasons: `session_count_limit`, `scrub_failure_limit`. Counted at the recycle disposition on a single-session pool and at the per-release `maxSessionsPerPod` drain on a concurrent non-`vm-restart` pool. |
| `lenny_controller_pod_retirement_total` | Counter | `reason`, `pool`, `runtime_class` | Controller-initiated pod retirements from the WarmPoolController's level-triggered `maxPodUptimeSeconds` drain. Reason: `uptime_limit`. Sum with the gateway counter for total retirements: `lenny:pod_retirement:total = sum(lenny_gateway_pod_retirement_total) + sum(lenny_controller_pod_retirement_total)`. |
| `lenny_pod_session_reuse_count` | Histogram | `pool`, `k8s_pod_name` | Sessions served per pod under `recycle.enabled`. |
| `lenny_slot_failure_total` | Counter | `error_type`, `pool`, `k8s_pod_name` | Per-slot failures on session-mode pods with `maxConcurrentSessions > 1`. |
| `lenny_slot_compensation_superseded_total` | Counter | `pool`, `k8s_pod_name`, `error_type` | Compensating `Shutdown` requests that the adapter answered `superseded` after a failed bind. The adapter holds an entry for the session that the compensation is not addressed to, so the reclaim released nothing and the slot is not leaked. `error_type` is `refusal` when the compensated attempt failed on a `SLOT_BIND_ATTEMPT_SUPERSEDED` or `SLOT_BIND_ALREADY_STARTED` refusal, which such a compensation answers routinely, and `failure` for any other failure, where the answer marks a race between bind attempts. |
| `lenny_adapter_leaked_slots` | Gauge | `pod_id`, `pool` | Per-pod count of slots in the `leaked` sub-state. A leaked slot stays counted until the pod terminates. `pod_id` carries the pod name. The gateway emits this gauge. |
| `lenny_slot_pod_replacement_total` | Counter | `pool`, `k8s_pod_name` | Pod replacements triggered by slot failures. |

---

## Adapter metrics

These counters are emitted by the adapter process inside each agent pod. The default scrape target set does not reach agent pods (the adapter exposes no metrics listener, and the monitoring ingress covers only `lenny-system` components), so these counters are outside the default scrape set until a deployer wires an adapter scrape target. The pool-level `lenny_pool_security_degraded` gauge above is the controller-published signal the bundled `PoolSecurityDegraded` alert evaluates.

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_adapter_sopeercred_disabled_total` | Counter | -- | Increments on every pod start in nonce-only mode (`requireSoPeercred: false`). Outside the default scrape set. Deployers who wire an adapter scrape target alert on `lenny_adapter_sopeercred_disabled_total > 0`. | Deployer-configured adapter alert (see [Adapter-Agent Boundary](../operator-guide/security.md#adapter-agent-boundary)). |
| `lenny_adapter_sopeercred_selftest_failed_total` | Counter | -- | Increments when the adapter's `SO_PEERCRED` self-test fails. Outside the default scrape set. | Operational monitoring. |
| `lenny_adapter_set_tracing_context_dropped_total` | Counter | -- | Increments when a runtime's `set_tracing_context` frame names a session that is not the live binding of the Attach stream that delivered it and the adapter drops it. Outside the default scrape set. | Operational monitoring. |
| `lenny_adapter_unaddressed_frame_rejected_total` | Counter | `frame_type` | Increments once per Attach stream that rejects a session-scoped frame carrying no per-session identifier on a pod holding more than one slot. One such frame on a pod holding two live streams increments the counter twice. Outside the default scrape set. | Operational monitoring. |
| `lenny_slot_shutdown_untokened_entry_total` | Counter | -- | Increments when a `Shutdown` that carries a bind attempt token meets a slot registry entry that carries none. The adapter answers `superseded` and removes nothing, so the series counts the reclaims that met an entry no bind attempt owns, such as an entry a start created. Outside the default scrape set. | Operational monitoring. |

---

## Checkpoint metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_checkpoint_duration_seconds` | Histogram | `pool`, `level`, `trigger` | Time for quiescence through snapshot upload. | `CheckpointDurationHigh`, `CheckpointDurationBurnRate` alerts. |
| `lenny_checkpoint_stale_sessions` | Gauge | `pool`, `level` | Sessions whose last checkpoint age exceeds `periodicCheckpointIntervalSeconds`. | `CheckpointStale` alert. |
| `lenny_checkpoint_storage_bytes_total` | Gauge | `tenant_id`, `pool` | Per-tenant checkpoint storage bytes. | `CheckpointStorageHigh` alert. |
| `lenny_checkpoint_orphaned_objects_total` | Counter | `pool`, `trigger` | Increments when checkpoint abort cleanup fails to delete partial MinIO objects. | Operational monitoring. |
| `lenny_checkpoint_size_exceeded_total` | Counter | `pool`, `level` | Pre-checkpoint workspace size probe exceeds `workspaceSizeLimitBytes`. | Operational monitoring. |
| `lenny_checkpoint_storage_failure_total` | Counter | `pool`, `level`, `trigger` | Non-eviction checkpoint upload failures after all retries. | Operational monitoring. |
| `lenny_checkpoint_eviction_fallback_total` | Counter | `pool`, `had_prior_checkpoint` | Checkpoint storage fallback to Postgres minimal state. | Operational monitoring. |
| `lenny_checkpoint_eviction_partial_keys_logged_total` | Counter | `pool`, `keys_committed` | Partial MinIO key sets logged during eviction total-loss path. | Operational monitoring. |
| `lenny_checkpoint_barrier_ack_total` | Counter | `pool`, `outcome` | Barrier ack outcomes: `success`, `timeout`, `error`. | Operational monitoring. |
| `lenny_checkpoint_barrier_ack_duration_seconds` | Histogram | `pool` | Time from `CheckpointBarrier` send to `CheckpointBarrierAck` receipt. | Rolling update budget monitoring. |
| `lenny_partial_manifest_cleanup_total` | Counter | `outcome` | Partial checkpoint manifest cleanup: `success`, `failed_deleted`, `gc_collected`. | Operational monitoring. |

---

## Credential and Token Service metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_token_service_request_duration_seconds` | Histogram | `operation` | Token Service latency. Operations: `assign`, `rotate`, `refresh`. | Operational monitoring. |
| `lenny_token_service_errors_total` | Counter | `error_type` | Token Service errors by type. | `TokenServiceUnavailable` alert. |
| `lenny_token_service_circuit_state` | Gauge | -- | Token Service circuit breaker: 0=closed, 1=half-open, 2=open. | `TokenServiceUnavailable` alert. |
| `lenny_token_service_secret_reloads_total` | Counter | `outcome` | One per credential Secret read or probe, by outcome: `success`, `not_found`, `denied`, `unavailable`. | Operational monitoring. |
| `lenny_oauth_token_5xx_total` | Counter | `tenant_id`, `error_type` | `/v1/oauth/token` responses that returned 5xx. Error types: `token_store_unavailable`, `internal_error`, `crypto_error`. | `TokenStoreUnavailable` alert. |
| `lenny_credential_rotation_inflight_ceiling_hit_total` | Counter | `pool`, `trigger` | Increments when the 300-second in-flight gate ceiling is hit for any rotation whose `trigger != proactive_renewal` and the adapter is forced to send `credentials_rotated` regardless of outstanding in-flight LLM requests. The gate polls the pod-wide per-provider in-flight counter, so on a pod holding more than one bound session a co-tenant's outstanding request for the same provider can drive the ceiling on its own. Non-zero values indicate a compromised or buggy runtime that failed to emit `llm_request_completed` within the ceiling once that cause is excluded. | `OutstandingInflightAtRotationCeiling` alert. |

### Credential pool metrics

These are derived from credential lifecycle counters, not directly named in the spec:

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| Credential lease assignments | Counter | `provider`, `pool`, `source` | Credential leases assigned. |
| Credential rotations | Counter | `error_type` | Rotations by error class: `rate_limit`, `auth_expired`, `provider_unavailable`. |
| Credential pool utilization | Gauge | `pool` | Active leases / total credentials. |
| Credential pool health | Gauge | `pool` | Credentials in cooldown. |
| Credential lease duration | Histogram | `pool` | Duration of credential leases. |
| Credential pre-claim mismatch | Counter | `pool`, `provider` | Pre-check passed but assignment failed. |
| `lenny_credential_proactive_renewal_exhausted_total` | Counter | `pool`, `provider` | Proactive renewal retries exhausted. |

---

## Delegation metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_delegation_budget_utilization_ratio` | Gauge | -- | Budget utilization ratio per delegation tree. | `DelegationBudgetNearExhaustion` alert. |
| `lenny_delegation_lease_extension_total` | Counter | -- | Delegation lease extensions granted. | Operational monitoring. |
| `lenny_delegation_tree_token_usage_total` | Counter | -- | Cumulative token usage across delegation trees. | Operational monitoring. |
| `lenny_delegation_budget_reconstruction_total` | Counter | `outcome` | Budget reconstruction after Redis recovery: `success`, `irrecoverable`. | `DelegationBudgetIrrecoverable` alert. |
| `lenny_delegation_tree_memory_bytes` | Gauge | `pool`, `tenant_id` | Aggregated in-memory footprint of active delegation trees. | Operational monitoring. |
| `lenny_delegation_memory_budget_utilization_ratio` | Histogram | `pool`, `tenant_id` | `current_tree_memory_bytes / maxTreeMemoryBytes` sampled at tree completion. | Operational monitoring. |
| `lenny_delegation_tree_memory_rejection_total` | Counter | `pool`, `tenant_id`, `error_type` | Rejections when adding a node would exceed `maxTreeMemoryBytes`. `error_type: memory_budget_exhausted`. | Operational monitoring. |
| `lenny_redis_lua_script_duration_seconds` | Histogram | `script` | Redis Lua execution latency for `budget_reserve` and `budget_return`. P99 > 5 ms indicates contention. | `DelegationLuaScriptLatencyHigh` alert. |
| `lenny_delegation_parallel_children_high_watermark` | Histogram | `pool`, `tenant_id` | Maximum simultaneous in-flight children per tree at completion. | Fan-out monitoring. |
| `lenny_delegation_deadlock_detected_total` | Counter | `pool` | Deadlocked subtrees detected. | Operational monitoring. |
| `lenny_delegation_deadlock_resolution_total` | Counter | `pool`, `resolution` | How deadlocks are resolved: `client_input`, `child_cancel`, `timeout`. | Operational monitoring. |
| `lenny_delegation_deadlock_duration_seconds` | Histogram | `pool` | Time from deadlock detection to resolution. | Operational monitoring. |
| `lenny_delegation_budget_return_usage_lag_total` | Counter | -- | Budget return unable to read parent's actual usage counter. | Operational monitoring. |
| `lenny_delegation_budget_keys_expired_total` | Counter | `pool`, `tenant_id` | Increments on each `BUDGET_KEYS_EXPIRED` detection: a `delegate_task` reservation finds the tree's sentinel key absent on its retry. A budget return that finds the sentinel absent is not a detection. | `DelegationBudgetKeysExpired` alert. |
| `lenny_delegation_would_have_blocked_total` | Counter | `pool`, `tenant_id`, `layer`, `mode` | Self-recursive delegation hops that the §8.2 three-layer AND gate would have rejected. `layer ∈ {platform, runtime, policy}` (every layer that evaluated `false` at the offending hop); `mode ∈ {enforce, warn}`. Under `mode: enforce` the hop was rejected with `DELEGATION_CYCLE_DETECTED`; under `mode: warn` the hop was admitted with a `delegation.cycle_warning` audit event. Use to size the policy-flip impact before promoting `mode: warn` to `mode: enforce`. Not emitted under `mode: permissive` (cycle detection disabled). | `CycleDetectionWarnModeBlocking` alert (rolled-up `mode="warn"` signal) and `CycleDetectionModeUnsafe` standing alert (`mode: permissive` posture). |
| `lenny_export_file_scans_total` | Counter | `pool`, `tenant_id`, `policy_name`, `interceptor_ref`, `outcome` | Exported files routed through the `PreExportMaterialization` interceptor when `DelegationPolicy.contentPolicy.scanExportedFiles` is `true`. Outcomes: `admitted`, `modified`, `rejected`, `failed_open`, `failed_closed`. Increments once per file per delegation. | Operational monitoring; operators should alert on persistent `failed_open` volume. |
| `lenny_export_file_scan_duration_seconds` | Histogram | `pool`, `tenant_id`, `interceptor_ref` | End-to-end wall-clock duration of a `PreExportMaterialization` interceptor call for a single exported file. | Operational monitoring. |
| Delegation depth distribution | Histogram | -- | Distribution of delegation depths across trees. | Operational monitoring. |
| Delegation tree size distribution | Histogram | -- | Distribution of tree sizes. | Operational monitoring. |

### Idempotency metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_idempotency_replay_other_credential_total` | Counter | `tenant_id`, `source` | A stored idempotent response replayed to a request whose credential differs from the one that stored it: another `jti`, or another identity-provider client (`azp`, else `client_id`). `source` is the principal source of the replaying request: `lenny`, `idp`, `agent`, `service`, or `dev`. A replay between two credentials that carry neither value is not counted. See [Security](../operator-guide/security.md#data-classification). |

### Delegation tree recovery metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_delegation_tree_recovery_duration_seconds` | Histogram | `pool`, `outcome` | Recovery duration: `full_success`, `partial_failure`, `total_timeout`. |
| `lenny_delegation_tree_recovery_timeout_total` | Counter | `pool`, `timeout_type` | Timeout type: `level` or `tree`. |
| `lenny_orphan_cleanup_runs_total` | Counter | -- | Background orphan cleanup job executions. |
| `lenny_orphan_tasks_terminated` | Counter | -- | Orphan tasks terminated by cleanup job. |
| `lenny_orphan_tasks_active` | Gauge | -- | Currently active orphan tasks awaiting cleanup. |
| `lenny_orphan_tasks_active_per_tenant` | Gauge | `tenant_id` | Per-tenant active orphan tasks. |

---

## Elicitation metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_elicitation_roundtrip_seconds` | Histogram | -- | Round-trip latency for elicitation requests. | Operational monitoring. |
| `lenny_elicitation_pending` | Gauge | -- | Currently pending elicitation requests. | `ElicitationBacklogHigh` alert. |
| `lenny_elicitation_suppressed_total` | Counter | -- | Elicitations auto-suppressed (depth policy). | Operational monitoring. |
| `lenny_elicitation_timeout_total` | Counter | -- | Elicitations timed out. | Operational monitoring. |
| `lenny_elicitation_content_tamper_detected_total` | Counter | `origin_pod`, `tampering_pod`, `enforcement_mode` | Forward-hop MCP `elicitation/create` wire frames re-emitting an existing `elicitation_id` with a `{message, schema}` pair diverging from the gateway-recorded original. `enforcement_mode` is `enforce` or `detect-only` only (the detector does not run under effective mode `off`, so no `off` stream is emitted). Under `enforce` the forward is dropped; under `detect-only` the divergent payload is forwarded and recorded. Steady-state zero under `enforce`. | `ElicitationContentTamperDetected` critical alert (on `enforcement_mode="enforce"` stream); `ElicitationContentIntegrityPermissiveTamper` warning alert (on `enforcement_mode="detect-only"` stream). |

---

## Upload metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| Upload bytes/second | Counter | -- | Upload throughput. |
| Upload queue depth | Gauge | -- | Pending uploads. |
| `lenny_upload_extraction_aborted_total` | Counter | `error_type` | Aborted extractions. Classes: `zip_bomb`, `size_limit`, `path_traversal`, `symlink`, `format_error`. |

---

## Infrastructure metrics

### Postgres and Redis

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| Postgres connection pool utilization | Gauge | `service_instance_id` | Per-replica connection pool usage. | Operational monitoring. |
| Redis memory usage | Gauge | -- | Redis memory consumption. | `RedisMemoryHigh` alert. |
| Redis eviction rate | Counter | -- | Redis key evictions. | Operational monitoring. |
| `lenny_quota_redis_fallback_total` | Counter | `service_instance_id`, `tenant_id`, `store` | Quota/rate-limit Redis fallback activations; increments when a gateway replica enters in-memory fail-open because Redis is unreachable. | `RedisUnavailable` alert. |
| `lenny_quota_failopen_cumulative_seconds` | Gauge | `service_instance_id` | Rolling 1-hour cumulative wall-clock seconds this gateway replica has spent in quota fail-open mode. Persisted per replica to `/run/lenny/failopen-cumulative.json` and rehydrated on restart when within the window. Each fail-open entry edge also emits a `quota_failopen_started` audit event (one per affected tenant per replica, payload `tenant_id`, `service_instance_id`, `timestamp`) so billing consumers can bound overshoot windows ahead of fail-closed. | `QuotaFailOpenCumulativeThreshold` alert. |
| `lenny_quota_user_failopen_fraction` | Gauge | -- | The gateway's currently configured `quotaUserFailOpenFraction` value (default `0.25`), emitted at startup and on config reload. Drives the `QuotaFailOpenUserFractionInoperative` alert when `>= 0.5`. | `QuotaFailOpenUserFractionInoperative` alert. |
| mTLS handshake latency | Histogram | -- | Gateway-to-pod mTLS latency. | Operational monitoring. |
| `lenny_dual_store_unavailable` | Gauge | -- | 1 when both Postgres and Redis are unreachable. | `DualStoreUnavailable` alert. |

### Coordination and reconciliation

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_coordinator_handoff_stale_total` | Counter | -- | Generation-stale rejection during handoff. | Operational monitoring. |
| `lenny_orphan_session_reconciliations_total` | Counter | -- | Orphan sessions forcibly transitioned to `failed`. | Operational monitoring. |
| `lenny_adapter_coordinator_hold` | Gauge | -- | 1 while adapter is in hold state. | Operational monitoring. |
| `lenny_coordinator_handoff_duration_seconds` | Histogram | `pool`, `outcome` | Handoff duration: `success`, `fenced`, `timeout`. | `CoordinatorHandoffSlow` alert. |
| `lenny_coordinator_fence_retry_total` | Counter | `pool` | Coordinator fence retries. | Operational monitoring. |
| `lenny_coordinator_fence_relinquished_total` | Counter | `pool` | Coordinator relinquishes leadership after fence failures. | Operational monitoring. |

### Controller metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_controller_leader_lease_renewal_age_seconds` | Gauge | `controller` | Seconds since leader last renewed its lease. | `ControllerLeaderElectionFailed` alert. |
| `lenny_controller_queue_overflow_total` | Counter | -- | Reconciliation events dropped due to queue overflow. | Operational monitoring. |
| `lenny_orphaned_claims_total` | Counter | `pool` | Orphaned PodClaim deletions. | `PodClaimOrphanRateHigh` alert. |
| `lenny_podclaim_guard_rejections_total` | Counter | `service_instance_id` | Admission webhook rejections of double-claim attempts. | Bug detection. |

### PodRegistry metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_pod_registry_operation_duration_seconds` | Histogram | `operation`, `pool` | Per-operation latency: `get`, `update_state`, `claim`, `release`, `list`, `count`, `create`, `delete`, `watch`. |
| `lenny_pod_registry_error_total` | Counter | `operation`, `pool` | Per-operation error count. |
| `lenny_pod_registry_watch_lag_seconds` | Gauge | `pool`, `implementation` | Delay between state update and `WatchPods` delivery. |

---

## Runtime upgrade metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_runtime_upgrade_state` | Gauge | `pool`, `state` | Current upgrade state: `pending`, `expanding`, `draining`, `contracting`, `complete`, `paused`. | `RuntimeUpgradeStuck` alert. |
| `lenny_runtime_upgrade_phase_duration_seconds` | Gauge | `pool`, `phase` | Time spent in current upgrade phase. | Operational monitoring. |
| `lenny_runtime_upgrade_draining_sessions` | Gauge | `pool` | Sessions still draining during upgrade. | Drain progress monitoring. |

---

## Workspace seal metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_workspace_seal_duration_seconds` | Histogram | `pool`, `outcome` | Seal-and-export completion time: `success`, `timeout`, `permanent`. The `permanent` outcome records a seal that ended on a permanent condition (a permanent adapter error, a session binding lost during the seal, or a deleted session row) and returned immediately without retrying. | `WorkspaceSealStuck` alert (fires on the `outcome="timeout"` arm alone). |

---

## MinIO / ArtifactStore availability metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_artifact_upload_error_total` | Counter | `tenant_id`, `bucket`, `error_type` | `ArtifactStore` PUTs that failed after the adapter's per-request retry budget was exhausted. Error types: `minio_unreachable` (cluster-wide MinIO availability signal — TCP dial failure, TLS handshake failure, or `503 SlowDown` sustained past retry budget), `auth_denied`, `quota_exceeded`, `checksum_mismatch`, `transport_error`. Covers workspace uploads, workspace snapshot writes, session transcript writes, and eviction-context writes. | `MinIOUnavailable` alert (on `error_type="minio_unreachable"`). |
| `lenny_minio_replication_lag_seconds` | Gauge | `region` | Seconds by which the off-cluster replication target lags the primary ArtifactStore bucket. | `MinIOArtifactReplicationLagHigh` (Warning, at 1× RPO) and `MinIOArtifactReplicationLagCritical` (Critical, at 4× RPO) alerts. |
| `lenny_minio_replication_failed_total` | Counter | `region` | Object-level replication failures to the off-cluster destination. | `MinIOArtifactReplicationFailed` alert. |
| `lenny_minio_replication_residency_violation_total` | Counter | `region`, `violation_type` (`jurisdiction_tag_mismatch` \| `jurisdiction_tag_missing` \| `dns_rebinding_outside_cidr` \| `tag_probe_failed`) | ArtifactStore runtime residency preflight halts — destination advertised jurisdiction does not match the source tenant's `dataResidencyRegion`. Steady-state value is zero. | `ArtifactReplicationResidencyViolation` alert. |
| `lenny_legal_hold_escrow_region_unresolvable_total` | Counter | `region`, `failure_mode` (`missing_entry` \| `kms_unreachable` \| `endpoint_unreachable`) | Phase 3.5 of tenant force-delete aborts with `LEGAL_HOLD_ESCROW_REGION_UNRESOLVABLE` because the resolved escrow region has no corresponding `storage.regions.<region>.legalHoldEscrow` entry, its KMS key is unreachable, or its bucket endpoint is unreachable (CMP-054). Steady-state value is zero. | `LegalHoldEscrowResidencyViolation` alert. |
| `lenny_platform_audit_region_unresolvable_total` | Counter | `region`, `failure_mode` (`missing_entry` \| `postgres_unreachable`) | A platform-tenant audit event referencing a non-platform `target_tenant_id` (impersonation, legal-hold escrow ledger, compliance decommission, etc.) failed to commit because the target tenant's `dataResidencyRegion` resolves to no `storage.regions.<region>.postgresEndpoint` entry or that region's platform-Postgres is unreachable (CMP-058). Steady-state value is zero. | `PlatformAuditResidencyViolation` alert. |

---

## Observability and audit metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_audit_grant_drift_total` | Counter | -- | Unexpected UPDATE/DELETE grants detected on audit tables. | `AuditGrantDrift` alert. |
| `lenny_pgaudit_grant_events_total` | Counter | `statement_type` | pgaudit events forwarded to sink: `GRANT`, `REVOKE`, `DDL`. | `PgAuditSinkDeliveryFailed` alert. |
| `lenny_mcp_deprecated_version_active_sessions` | Gauge | -- | Sessions on deprecated MCP protocol versions. | Deprecation monitoring. |
| `lenny_circuit_breaker_open` | Gauge | `circuit_name` | 1 when breaker is open, 0 when closed. | `CircuitBreakerActive` alert. |
| `lenny_audit_redaction_receipt_missing_total` | Counter | -- | Rows classified `chainIntegrity=redacted_gdpr` where the corresponding signed `RedactionReceipt` is absent, signature-invalid, or signed under a key outside the trusted receipt keys, its `original_hash` does not match the redacted row's preserved pre-redaction hash, its stored `row_hash`, or its `new_hash` does not match the redacted row's current content hash, including a row that has a receipt but no longer carries the redaction marker. Steady-state value is zero. | `AuditRedactionReceiptMissing` alert. |
| `lenny_audit_retention_held_rows` | Gauge | `tenant_id` | The tenant's audit rows that are not `gdpr.*`, are older than the retention cutoff, and remain after a retention sweep, other than the tenant's newest row. A row is held by the prefix rule after a younger row the sweep keeps (an out-of-order `created_at`, or a `created_at` within `audit.maxCreatedAtSkewSeconds` ahead of the clock), or by the SIEM delivery guard. Set after each sweep of the tenant by the gateway replica that runs the leader-elected sweep; a forced partition drop leaves it to the next sweep. A tenant that has never held a row has no series; a tenant whose count returns to zero, or that the sweep no longer covers, is set to zero once. | `AuditRetentionHeld` alert. |
| `lenny_playground_dev_tenant_not_seeded_total` | Counter | -- | `/playground/*` requests rejected with `503 LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED` because the `authMode=dev` configured `devTenantId` was not yet present in Postgres. Should be non-zero only during the post-install bootstrap window. | Operational monitoring. |

---

## Disaster recovery metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_restore_test_success` | Gauge | -- | 1 if latest automated restore test passed, 0 if failed. Emitted by `lenny-restore-test` CronJob. | Restore test monitoring. |
| `lenny_restore_test_duration_seconds` | Gauge | -- | Elapsed time of latest automated restore test. | Restore test monitoring. |
| `lenny_session_eviction_total_loss_total` | Counter | -- | Both MinIO and Postgres unavailable during eviction checkpoint. | `SessionEvictionTotalLoss` alert. |

---

## Billing metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_billing_write_ahead_buffer_utilization` | Gauge | `tenant_id` | Ratio of in-memory buffer used to `billingFlushMaxPending`. | `BillingWriteAheadBufferHigh` alert. |
| `lenny_billing_redis_stream_depth` | Gauge | `tenant_id` | Billing events staged in Redis awaiting Postgres flush. | `BillingStreamBackpressure` alert. |
| `lenny_billing_correction_pending_total` | Gauge | `state` | Correction approval queue: `pending`, `approved`, `rejected`, `expired`. | `BillingCorrectionApprovalBacklog` alert. |

---

## EventBus metrics

Events on the EventBus are wrapped in a CloudEvents v1.0.2 envelope; see [CloudEvents catalog](cloudevents-catalog.md) for the `type` values emitted.

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_event_bus_publish_total` | Counter | `topic` | Total publishes per topic. | -- |
| `lenny_event_bus_publish_duration_seconds` | Histogram | `topic` | Time to publish to underlying transport. | -- |
| `lenny_event_bus_publish_dropped_total` | Counter | `topic`, `error_type` | Events whose durable source transaction committed but whose CloudEvents publish to the EventBus failed. Error types: `backend_unavailable`, `serialization_failed`, `timeout`. | `EventBusPublishDropped` alert. |
| `lenny_event_bus_handler_duration_seconds` | Histogram | `topic` | Time spent in handler function. | -- |
| `lenny_event_bus_handler_error_total` | Counter | `topic` | Handler error count. | -- |

---

## StoreRouter metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_store_router_scatter_gather_duration_seconds` | Histogram | `query_type` | Scatter-gather duration for `list_sessions`, `gdpr_erasure`, `tenant_deletion`, `delegation_budget_purge`. | `ScatterGatherSlowQuery` alert. |
| `lenny_store_router_scatter_gather_shard_count` | Gauge | `query_type` | Shards queried per scatter-gather invocation. | Operational monitoring. |

---

## Memory Store metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_memory_store_operation_duration_seconds` | Histogram | `operation`, `backend` | Latency for `write`, `query`, `delete`, `list`, `delete_by_user`, `delete_by_tenant`. Backend: `postgres`, `custom`. The `delete_by_user` and `delete_by_tenant` labels record the wall-clock duration of synchronous whole-scope erasure calls invoked by the GDPR erasure job and drive the `MemoryStoreErasureDurationHigh` warning alert. |
| `lenny_memory_store_errors_total` | Counter | `operation`, `backend`, `error_type` | Error count per operation and backend. |
| `lenny_memory_store_record_count` | Gauge | `tenant_id` | Approximate stored memory records per tenant, aggregated across all users. No per-user label (cardinality-forbidden); per-user headroom is surfaced by `lenny_memory_store_user_count_over_threshold_total`. |
| `lenny_memory_store_user_count_over_threshold_total` | Counter | `tenant_id`, `backend` | Increments on each `MemoryStore.Write` commit that leaves the writing user at `>= 80%` of `memory.maxMemoriesPerUser`. Drives the `MemoryStoreGrowthHigh` warning alert. Per-user attribution via structured logs, not metric labels. |

---

## Experiment metrics

| Metric | Type | Labels | Description |
|:-------|:-----|:-------|:------------|
| `lenny_experiment_targeting_duration_seconds` | Histogram | `provider` | Targeting webhook latency. |
| `lenny_experiment_targeting_error_total` | Counter | `provider`, `error_type` | Targeting webhook failures. |
| `lenny_experiment_targeting_circuit_open` | Gauge | `tenant_id`, `provider` | 1 when per-tenant circuit breaker is open. |
| `lenny_experiment_sticky_cache_invalidations_total` | Counter | `experiment_id`, `transition` | Sticky user assignment cache flushes. |
| `lenny_experiment_isolation_rejections_total` | Counter | `tenant_id`, `experiment_id`, `variant_id` | Incremented each time the `ExperimentRouter` fails closed because the variant pool's `isolationProfile` is weaker than the session's `minIsolationProfile`. Paired with the `experiment.isolation_mismatch` event so operators can detect rejection-population bias without log scraping. Returns `VARIANT_ISOLATION_UNAVAILABLE` to the caller. Drives `ExperimentIsolationRejections` (Warning). |
| `lenny_eval_score` | Histogram | `tenant_id`, `scorer`, `variant_id` | Eval scores per variant (built-in `/eval` endpoint only). Mean via `rate(sum) / rate(count)`. Deployers whose runtimes use runtime-native eval platforms (LangSmith, Braintrust, etc.) will not have data in this metric and should configure equivalent score-regression alerts in their eval platform. |

---

## Erasure and tenant lifecycle metrics

| Metric | Type | Labels | Description | Used by |
|:-------|:-----|:-------|:------------|:--------|
| `lenny_erasure_job_failed_total` | Counter | `tenant_id`, `failure_phase` | Erasure job failures. | `ErasureJobFailed` alert. |
| `lenny_tenant_deletion_duration_seconds` | Histogram | `tenant_id` | Time from `disabling` to `deleted`. | `TenantDeletionOverdue` alert. |
| `lenny_kms_key_deletion_failed_total` | Counter | `tenant_id` | KMS key deletion failures. | `KmsKeyDeletionFailed` alert. |
| `lenny_storage_quota_bytes_used` | Gauge | `tenant_id` | Per-tenant artifact storage bytes. | `StorageQuotaHigh` alert. |
| `lenny_tenant_storage_quota_bytes` | Gauge | `tenant_id` | The tenant's configured `storageQuotaBytes` value, exported by the gateway so alert expressions can compare against it as a metric rather than a bare config identifier. Updated when the tenant record changes. | `StorageQuotaHigh`, `CheckpointStorageHigh`, `LegalHoldCheckpointAccumulationProjectedBreach` alerts. |
| `lenny_tenant_legal_hold_active_count` | Gauge | `tenant_id` | Active legal-hold scopes per tenant; denominator input for the checkpoint accumulation projection. | `LegalHoldCheckpointAccumulationProjectedBreach` alert. |
| `lenny_legal_hold_checkpoint_projected_growth_bytes` | Gauge | `tenant_id`, `root_session_id` | Projected cumulative checkpoint growth (bytes) over the alert's evaluation horizon for a session held by an active legal hold; computed from the tenant's `storageQuotaBytes` headroom and the observed `lenny_checkpoint_storage_bytes_total` growth rate. | `LegalHoldCheckpointAccumulationProjectedBreach` alert. |
| `lenny_t4_kms_probe_last_success_timestamp` | Gauge | -- | Unix timestamp of the last successful T4 KMS envelope probe from the leader-elected gateway goroutine. Freshness signal for T4 envelope encryption availability. | `T4KmsKeyUnusable` alert. |
| `lenny_t4_kms_probe_result_total` | Counter | `outcome` (`success` \| `failure`) | Count of T4 KMS probe attempts by outcome. Non-zero `failure` increments concurrently with freshness staleness drive the fail-closed alert. | `T4KmsKeyUnusable` alert. |

<!-- The rows of the region below are generated from the specification's catalogs by `go run ./scripts/specshift defs generate`. Edit the definition blocks in the specification to change them. -->
<!-- generated:reference-metrics -->

<!-- /generated:reference-metrics -->

---

## Alert rules

> **These are shipped defaults, not invariants.** Every threshold below (sustain windows, percentages, latency caps, utilization ratios) is rendered into the bundled `PrometheusRule` objects at chart-install time and is tunable via Helm values. Runbooks describe the qualitative direction of each alert; the numeric values in effect at a given deployment are here. Platform design invariants (for example the 5s gateway-clock self-removal bound, the token-store fail-closed behavior, or the Redis `maxmemory-policy: noeviction` requirement) are not in this table — they are called out explicitly in the spec and the runbook that covers them.

### Critical alerts

| Alert | Expression / Condition | Severity |
|:------|:-----------------------|:---------|
| `WarmPoolExhausted` | `lenny_warmpool_idle_pods == 0` for any pool for > 60s | Critical |
| `PostgresReplicationLag` | Sync replica lag > 1s for > 30s | Critical |
| `GatewayNoHealthyReplicas` | Healthy replicas below the deployment size's configured minimum for > 30s | Critical |
| `SessionStoreUnavailable` | Postgres primary unreachable for > 15s | Critical |
| `RedisUnavailable` | `rate(lenny_quota_redis_fallback_total[2m]) > 0` sustained for > 1 min; cluster-wide Quota/Rate Limiting Redis unreachable | Critical |
| `CheckpointStorageUnavailable` | Checkpoint upload to MinIO failed after all retries; Postgres fallback attempted | Critical |
| `MinIOUnavailable` | `rate(lenny_artifact_upload_error_total{error_type="minio_unreachable"}[2m]) > 0` sustained for > 1 min; cluster-wide MinIO ArtifactStore unreachable | Critical |
| `EtcdUnavailable` | API server etcd connectivity errors sustained > 15s | Critical |
| `CredentialPoolExhausted` | Any credential pool has 0 assignable credentials for > 30s | Critical |
| `CredentialCompromised` | Revoked credential has an active lease not shadowed by a deny-list entry for > 30s (pool-scoped: `lenny_credential_revoked_with_active_leases`; user-scoped: `lenny_user_credential_revoked_with_active_leases`); clears once every active lease against the credential is on the deny list or terminated in direct mode | Critical |
| `TokenServiceUnavailable` | Token Service circuit breaker open for > 30s | Critical |
| `ControllerLeaderElectionFailed` | Lease not renewed within `leaseDuration` (15s) | Critical |
| `DedicatedDNSUnavailable` | All dedicated CoreDNS replicas have zero ready pods for > 30s | Critical |
| `CosignWebhookUnavailable` | Cosign webhook unreachable for > 60s | Critical |
| `AuditGrantDrift` | Unexpected UPDATE/DELETE grants detected on audit tables | Critical |
| `NetworkPolicyCIDRDrift` | Installed NetworkPolicy CIDRs no longer match cluster CIDRs | Critical |
| `AdmissionWebhookUnavailable` | Admission policy webhook unreachable for > 30s | Critical |
| `PodClaimGuardUnavailable` | PodClaim guard webhook unreachable for > 30s | Critical |
| `DualStoreUnavailable` | Both Postgres and Redis simultaneously unreachable | Critical |
| `DataResidencyWebhookUnavailable` | Data residency validator webhook unreachable for > 30s | Critical |
| `DataResidencyViolationAttempt` | Cross-border transfer attempt detected | Critical |
| `PgBouncerAllReplicasDown` | All PgBouncer pods have zero ready replicas (self-managed only) | Critical |
| `SessionEvictionTotalLoss` | Both MinIO and Postgres unavailable during eviction | Critical |
| `DelegationBudgetKeysExpired` | A `delegate_task` reservation detects `BUDGET_KEYS_EXPIRED` | Critical |
| `BillingStreamEntryAgeHigh` | Oldest billing stream entry exceeds 80% of TTL | Critical |
| `TokenStoreUnavailable` | `rate(lenny_oauth_token_5xx_total{error_type="token_store_unavailable"}[1m]) > 0` sustained > 30s | Critical |
| `LLMUpstreamEgressAnomaly` | `rate(lenny_gateway_llm_upstream_egress_anomaly_total[1m]) > 0` | Critical |
| `ArtifactReplicationResidencyViolation` | `rate(lenny_minio_replication_residency_violation_total[5m]) > 0` — ArtifactStore replication residency preflight observed a jurisdiction-tag mismatch, missing tag, DNS rebinding, or failed destination tag-probe. Replication for the affected region is suspended. | Critical |
| `LegalHoldEscrowResidencyViolation` | `rate(lenny_legal_hold_escrow_region_unresolvable_total[5m]) > 0` — Phase 3.5 of tenant force-delete aborted because the resolved escrow region has no corresponding `storage.regions.<region>.legalHoldEscrow` entry, or the region's escrow KMS key / bucket endpoint is unreachable. The operator must configure the missing region-scoped escrow target before re-invoking force-delete. Fail-closed mirror of `ArtifactReplicationResidencyViolation` for the legal-hold escrow surface (CMP-054). | Critical |
| `PlatformAuditResidencyViolation` | `rate(lenny_platform_audit_region_unresolvable_total[5m]) > 0` — A platform-tenant audit event referencing a non-platform `target_tenant_id` (impersonation, legal-hold escrow ledger, compliance decommission) failed to commit because the target tenant's regional platform-Postgres is misconfigured or unreachable. The operator must configure the missing `storage.regions.<region>.postgresEndpoint` entry (or restore platform-Postgres reachability) before retrying. Fail-closed mirror of `LegalHoldEscrowResidencyViolation` for the platform-tenant audit-write surface (CMP-058). | Critical |
| `AuditRedactionReceiptMissing` | `increase(lenny_audit_redaction_receipt_missing_total[15m]) > 0` — a row classified `chainIntegrity=redacted_gdpr` has no matching signed `RedactionReceipt`. | Critical |
| `T4KmsKeyUnusable` | `time() - lenny_t4_kms_probe_last_success_timestamp > 2 * storage.t4KmsProbeInterval` — T4 envelope-encryption probe from the leader-elected gateway goroutine has not succeeded within twice its poll interval (default `storage.t4KmsProbeInterval: 300s`, min 60s). T4 writes fail closed until the KMS key is reachable again. | Critical |
| `ElicitationContentTamperDetected` | `increase(lenny_elicitation_content_tamper_detected_total{enforcement_mode="enforce"}[5m]) > 0` — narrowed to the `enforce` stream of the counter: an intermediate pod re-emitted an MCP `elicitation/create` wire frame for an existing `elicitation_id` with a `{message, schema}` pair diverging from the gateway-recorded original under a tenant whose effective enforcement mode is `enforce`; forward dropped with `ELICITATION_CONTENT_TAMPERED` per the gateway-origin-binding invariant (§9.2). Fires immediately on any non-zero increment in the `enforce` stream. Labels `origin_pod`, `tampering_pod`, `enforcement_mode`. | Critical |

### Warning alerts

| Alert | Expression / Condition | Severity |
|:------|:-----------------------|:---------|
| `WarmPoolLow` | Warm pods < 25% of `minWarm` | Warning |
| `RedisMemoryHigh` | Redis memory > 80% of maxmemory | Warning |
| `CredentialPoolLow` | Available credentials < 20% of pool size | Warning |
| `GatewayActiveStreamsHigh` | Active streams > 80% of configured max | Warning |
| `GatewaySessionBudgetNearExhaustion` | Sessions/maxSessionsPerReplica > 90% for > 60s | Warning |
| `Tier3GCPressureHigh` | Fleet P99 GC pause > 50 ms for > 5 min (Scale-size deployments only) | Warning |
| `CheckpointStale` | `lenny_checkpoint_stale_sessions > 0` for > 60s | Warning |
| `CheckpointDurationHigh` | P95 checkpoint duration exceeds 2.5s over 5-min window | Warning |
| `RateLimitDegraded` | Rate limiting in fail-open mode | Warning |
| `QuotaFailOpenCumulativeThreshold` | `max by (service_instance_id) (lenny_quota_failopen_cumulative_seconds) > 0.8 * quotaFailOpenCumulativeMaxSeconds` sustained > 60s; pre-breach warning before a replica exhausts its rolling 1-hour cumulative fail-open budget and transitions to fail-closed for quota enforcement | Warning |
| `QuotaFailOpenUserFractionInoperative` | `lenny_quota_user_failopen_fraction >= 0.5` — the per-user fail-open fraction is so high that the control is effectively inoperative and a single runaway user can consume the tenant ceiling during a Redis outage. The gauge is exported by the gateway at startup with the current `quotaUserFailOpenFraction` value (default `0.25`). Also emitted as a structured log warning at gateway startup and as a `lenny-ops` config-validation warning. | Warning |
| `CertExpiryImminent` | mTLS cert expiry < 1h | Warning |
| `ElicitationBacklogHigh` | Pending elicitations > 50 for > 30s | Warning |
| `ElicitationContentIntegrityPermissiveTamper` | `increase(lenny_elicitation_content_tamper_detected_total{enforcement_mode="detect-only"}[5m]) > 0` — a `{message, schema}` divergence observed under effective `detect-only` mode: the divergent payload was forwarded to the client (not dropped) but the divergence was recorded and counted. Fires immediately on any non-zero increment in the `detect-only` stream. Either a legitimate intermediate transformation is triggering the detector (investigate before promoting the tenant to `enforce`) or a genuine tamper is being tolerated by policy. | Warning |
| `ElicitationContentIntegrityWeakened` | At least one tenant has an **effective** elicitation content integrity enforcement mode weaker than `enforce` (tenant stored mode is weaker, or the platform floor `.Values.security.elicitationContentIntegrity.floor` is weaker than `enforce` and the tenant did not strengthen it). Fires continuously (standing alert) while the condition holds; resolves automatically once every active tenant's effective mode is `enforce`. Distinct from `ElicitationContentIntegrityPermissiveTamper` (which fires on an actual divergence). | Warning |
| `DelegationBudgetNearExhaustion` | Budget utilization > 90% for any tree | Warning |
| `PodClaimQueueSaturated` | Queue depth > 25% of `minWarm` with idle pods available for > 30s | Warning |
| `GatewaySubsystemCircuitOpen` | Any subsystem circuit breaker open for > 60s | Warning |
| `LLMTranslationLatencyHigh` | `histogram_quantile(0.95, rate(lenny_gateway_llm_translation_duration_seconds_bucket[5m])) > 0.1` sustained > 5 min | Warning |
| `LLMTranslationSchemaDrift` | `rate(lenny_gateway_llm_translation_errors_total{error_type="schema_mismatch"}[5m]) > 0` sustained > 5 min | Warning |
| `TokenUsageAnomaly` | `sum by (tenant_id) (rate(lenny_gateway_token_usage_anomaly_total[5m])) > 0` sustained > 5 min — a direct-mode session under-reports token usage (`reason="zero_delta"` or `reason="implausibly_small"`). The runtime is the sole observer of provider token counts in direct mode; a sustained rate signals under-reporting. See [token-usage-anomaly](../runbooks/token-usage-anomaly.md). | Warning |
| `ExperimentIsolationRejections` | `rate(lenny_experiment_isolation_rejections_total[5m]) > 0` sustained > 2 min — runtime isolation-monotonicity fail-closed rejections from the `ExperimentRouter`. Steady-state zero because the admission-time check catches misconfiguration pre-activation. | Warning |
| `PoolConfigDrift` | Postgres/CRD generation mismatch for > 60s | Warning |
| `WarmPoolReplenishmentSlow` | P95 startup duration > 2x baseline for > 5 min | Warning |
| `WarmPoolReplenishmentFailing` | Warmup failure rate > 1/min for > 5 min | Warning |
| `SDKConnectTimeout` | SDK connect timeout rate > 0.1/min for > 5 min | Warning |
| `RuntimeUpgradeStuck` | Upgrade in non-terminal state beyond phase timeout | Warning |
| `CircuitBreakerActive` | Any global breaker open > 5 min | Warning |
| `WorkspaceSealStuck` | Seal operation retrying beyond `maxWorkspaceSealDurationSeconds` | Warning |
| `CoordinatorHandoffSlow` | P95 handoff duration > 5s for > 5 min | Warning |
| `StorageQuotaHigh` | Artifact storage > 80% of tenant quota | Warning |
| `LegalHoldCheckpointAccumulationProjectedBreach` | `(lenny_storage_quota_bytes_used + sum by (tenant_id) (lenny_legal_hold_checkpoint_projected_growth_bytes)) > 0.9 * lenny_tenant_storage_quota_bytes and on(tenant_id) lenny_tenant_legal_hold_active_count > 0` — predictive alert that a tenant's projected 24-hour legal-hold checkpoint growth plus current usage will cross 90% of the tenant's configured `storageQuotaBytes` bucket; see [legal-hold-quota-pressure](../runbooks/legal-hold-quota-pressure.md). | Warning |
| `ErasureJobFailed` | Erasure job failed | Warning |
| `TenantDeletionOverdue` | Deletion exceeds 80% of the deployment size's SLA | Warning |
| `BillingStreamBackpressure` | Redis stream depth > 80% of max for > 60s | Warning |
| `PoolBootstrapMode` | Pool in bootstrap mode > 72 hours | Warning |
| `EventBusPublishDropped` | `rate(lenny_event_bus_publish_dropped_total[5m]) > 0` sustained > 5 min | Warning |
| `GatewayQueueDepthHigh` | `max by (subsystem) (lenny_gateway_{subsystem}_queue_depth)` exceeds tier-scaled threshold (Tier 1 = 50, Tier 2 = 200, Tier 3 = 800) sustained > 5 min | Warning |
| `GatewayLatencyHigh` | P95 of `lenny_gateway_{subsystem}_request_duration_seconds` exceeds tier-scaled threshold (Tier 1 = 2.0s, Tier 2 = 1.0s, Tier 3 = 0.5s) sustained > 10 min | Warning |
| `PodStateMirrorStale` | `max by (pool) (lenny_agent_pod_state_mirror_lag_seconds) > 60` sustained > 60s | Warning |
| `LegalHoldOverrideUsed` | `gdpr.legal_hold_overridden` audit event emitted — `platform-admin` invoked user erase with `acknowledgeHoldOverride: true` | Warning |
| `LegalHoldOverrideUsedTenant` | `gdpr.legal_hold_overridden_tenant` audit event emitted — `platform-admin` invoked tenant force-delete with `acknowledgeHoldOverride: true` | Warning |
| `CompliancePostureDecommissioned` | `compliance.profile_decommissioned` audit event emitted — `platform-admin` invoked `POST /v1/admin/tenants/{id}/compliance-profile/decommission` to lower a regulated `complianceProfile`; generic `PUT` downgrades are rejected with `COMPLIANCE_PROFILE_DOWNGRADE_PROHIBITED` | Warning |
| `OutstandingInflightAtRotationCeiling` | `lenny_credential_rotation_inflight_ceiling_hit_total` incremented — the 300s in-flight gate ceiling was hit on a non-proactive rotation, either because the rotating session's runtime withheld `llm_request_completed` or because a co-tenant session's outstanding request for the same provider gated the pod-wide counter | Warning |
| `PreStopCapFallbackRateHigh` | Per-replica combined share of 90s-conservative-fallback selections (`source="postgres_null"` + `source="cache_miss_max_tier"`) exceeds 5% over 15 min | Warning |
| `DrainReadinessWebhookUnavailable` | `lenny-drain-readiness` webhook unreachable; node drains skip MinIO health check | Warning |
| `EphemeralContainerCredGuardUnavailable` | `up{job="lenny-ephemeral-container-cred-guard"} == 0` sustained > 5 min; all `update` operations on `pods/ephemeralcontainers` in agent namespaces are denied while the webhook is down (credential-boundary invariant remains protected by fail-closed policy). See spec §16.5 for canonical expression. | Warning |
| `AdmissionPlaneFeatureFlagDowngrade` | The `lenny-deployment-phase-stamp` ConfigMap records `lenny.dev/flag-<slug>-enabled="true"` for a feature flag whose gated ValidatingWebhookConfiguration is absent from the cluster, sustained > 2 min. One PrometheusRule per `(flag, webhook)` pair in the Feature-gated chart inventory (§17.2); each rule carries static `flag_name` and `expected_webhook_name` labels. Sole runtime signal for feature-flag downgrade drift because the paired per-webhook `*Unavailable` alert does not fire when its `PrometheusRule` was removed alongside the webhook Deployment via the feature-flag flip. See spec §16.5 for the full four-pair expression. | Warning |
| `CircuitBreakerStale` | `lenny_circuit_breaker_cache_stale_seconds > 60` on any gateway replica; admission decisions are being served against stale state | Warning |
| `AuditRetentionHeld` | `lenny_audit_retention_held_rows > 0` for 24h — the audit retention sweep has kept, for a tenant, rows that are not `gdpr.*` and are older than the retention cutoff, other than the tenant's newest row. A hold by the SIEM delivery guard also fires `AuditPartitionDropBlocked`. | Warning |
| `PoolSecurityDegraded` | `lenny_pool_security_degraded == 1` for any pool — the pool is rendering nonce-only `SO_PEERCRED` pods (its `deploymentModel: sidecar` runtime sets `requireSoPeercred: false` and the pool carries `acknowledgeNonceOnlyAuth: true`), or a nonce-only pod remains after the operator reverted the runtime field. The adapter-agent `SO_PEERCRED` authentication boundary is in its degraded fallback for this pool, and the state is under a human-review SLA. Published by the WarmPoolController alongside the `SecurityDegradedMode=True` condition on the `PodSet`. Deployers who wire a scrape target for adapter metrics additionally alert on `lenny_adapter_sopeercred_disabled_total > 0`. See [nonce-only-mode](../runbooks/nonce-only-mode.md). | Warning |

### SLO burn-rate alerts

| Alert | SLO | Fast window | Slow window | Severity |
|:------|:----|:------------|:------------|:---------|
| `SessionCreationSuccessRateBurnRate` | >= 99.5% | 1h, 14x | 6h, 3x | Critical / Warning |
| `SessionCreationLatencyBurnRate` | P99 < 500ms | 1h, 14x | 6h, 3x | Critical / Warning |
| `SessionAvailabilityBurnRate` | >= 99.9% | 1h, 14x | 6h, 3x | Critical / Warning |
| `GatewayAvailabilityBurnRate` | >= 99.95% | 1h, 14x | 6h, 3x | Critical / Warning |
| `StartupLatencyBurnRate` | P95 < 2s (runc) | 1h, 14x | 6h, 3x | Critical / Warning |
| `StartupLatencyGVisorBurnRate` | P95 < 5s (gVisor) | 1h, 14x | 6h, 3x | Critical / Warning |
| `TTFTBurnRate` | P95 < 10s | 1h, 14x | 6h, 3x | Critical / Warning |
| `CheckpointDurationBurnRate` | P95 < 2s (<=100MB) | 1h, 14x | 6h, 3x | Critical / Warning |

<!-- The rows of the region below are generated from the specification's catalogs by `go run ./scripts/specshift defs generate`. Edit the definition blocks in the specification to change them. -->
<!-- generated:reference-alerts -->

<!-- /generated:reference-alerts -->
