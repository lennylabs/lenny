---
layout: default
title: Troubleshooting
parent: "Operator Guide"
nav_order: 10
---

# Troubleshooting

This page covers common operational issues with diagnosis and resolution steps, circuit breaker management, orphan reconciliation, and emergency procedures.

---

## Common Issues

### Warm Pool Exhaustion

**Symptoms:**
- `WarmPoolExhausted` critical alert fires
- Session creation fails with `WARM_POOL_EXHAUSTED`
- `lenny_warmpool_idle_pods` gauge is 0 for the affected pool

**Diagnosis:**

```bash
# Check warm pool status
kubectl get podsets -A

# Check for warmup failures
kubectl logs -n lenny-system -l app=lenny-controller --tail=100 | grep warmup

# Check the warmup failure error type
# Query: sum by (pool, error_type) (rate(lenny_warmpool_warmup_failure_total[5m]))
```

**Common causes and resolution:**

| Cause | Indicator | Resolution |
|---|---|---|
| Image pull errors | `error_type: image_pull_error` in warmup failures | Verify image registry access, check ImagePullPolicy |
| Resource quota exceeded | `error_type: resource_quota_exceeded` | Increase `agentNamespaces[].resourceQuota.pods` |
| Node pressure | `error_type: node_pressure` | Add nodes, check node resource utilization |
| Insufficient minWarm | Low idle count before exhaustion | Increase `minWarm` or review scaling formula |

The `setup_command_failed` value of the warm-up failure counter counts sessions whose [setup commands](../getting-started/concepts.md#setup-commands) fail after their pod is claimed, rather than pods that fail to reach `idle`, so it does not explain an empty pool. It still counts toward the `WarmPoolReplenishmentFailing` alert.

**Emergency scaling:**

```bash
# Override minWarm for immediate scaling
lenny-ctl admin pools set-warm-count --pool <name> --min 20
```

---

### Session Creation Latency

**Symptoms:**
- `SessionCreationLatencyBurnRate` alert fires
- P99 of `POST /v1/sessions` exceeds 500ms
- Users report slow session starts

**Diagnosis:**

Check the four latency breakpoints:

1. **Pod claim time** -- `lenny_pod_claim_queue_wait_seconds`
2. **Workspace prep** -- upload and materialization time
3. **Session start** -- runtime initialization
4. **First token** -- `lenny_session_time_to_first_token_seconds`

```bash
# Check pod claim queue
# Query: histogram_quantile(0.99, lenny_pod_claim_queue_wait_seconds)

# Check if warm pool is the bottleneck
kubectl get podsets -A -o wide
```

**Resolution:**

| Bottleneck | Action |
|---|---|
| Pod claim queue backed up | Increase `minWarm`, check `PodClaimQueueSaturated` alert |
| Workspace materialization slow | Reduce workspace size, check MinIO latency |
| Runtime startup slow | Profile runtime initialization, check gVisor overhead |
| Certificate provisioning | Check cert-manager health and issuer status |

---

### Gateway Subsystem Circuit Breaker Open

**Symptoms:**
- `GatewaySubsystemCircuitOpen` warning alert fires
- Specific subsystem returning 503 errors
- Other subsystems continue operating normally

**Diagnosis:**

```bash
# Check which subsystem is affected
# Query: lenny_gateway_{subsystem}_circuit_state == 2
```

**Resolution by subsystem:**

| Subsystem | Common Cause | Resolution |
|---|---|---|
| **Stream Proxy** | Reconnection storms, high session churn | Check client reconnect patterns; increase `maxConcurrent` |
| **Upload Handler** | MinIO unavailability, large upload bursts | Check MinIO health; review upload size limits |
| **MCP Fabric** | Deep delegation trees starving goroutines | Check delegation depth limits; review delegation policies |
| **LLM Proxy** | Upstream LLM provider outage | Check provider status; credential pool health |

---

### Checkpoint Failures

**Symptoms:**
- `CheckpointStale` warning alert fires
- `CheckpointStorageUnavailable` critical alert fires
- `lenny_checkpoint_storage_failure_total` incrementing

**Diagnosis:**

```bash
# Check MinIO connectivity
kubectl exec -n lenny-system deploy/lenny-gateway -- \
  wget -qO- http://minio:9000/minio/health/live

# Check checkpoint duration
# Query: histogram_quantile(0.95, lenny_checkpoint_duration_seconds)

# Check workspace size
# Query: lenny_checkpoint_size_exceeded_total
```

**Resolution:**

| Issue | Resolution |
|---|---|
| MinIO unavailable | Restore MinIO; sessions continue without new checkpoints |
| Checkpoint duration too high | Reduce `workspaceSizeLimitBytes`; use `.lennyignore` |
| Workspace size limit exceeded | Review workspace hygiene; increase limit if justified |
| Full-level quiescence timeout | Check runtime `checkpoint_ready` response time |

---

### Credential Pool Exhaustion

**Symptoms:**
- `CredentialPoolExhausted` critical alert fires
- Session creation fails with `CREDENTIAL_POOL_EXHAUSTED`
- All credentials in cooldown or revoked

**Diagnosis:**

```bash
# Check credential pool status
lenny-ctl admin credential-pools get --pool <name>

# Check credential health scores and cooldown state
# Query: lenny_credential_pool_utilization
# Query: lenny_credential_pool_health
```

**Resolution:**

1. Add more credentials to the pool, by value or by reference ([Credential Secrets](configuration.md#credential-secrets))
2. Review cooldown settings -- reduce cooldown duration if rate-limiting is transient
3. Check for revoked credentials that can be re-enabled after rotation
4. Review `maxLeases` per credential -- may be too low

```bash
# Add a new credential whose Secret exists in the credentials namespace
lenny-ctl admin credential-pools add-credential \
  --pool anthropic-prod \
  --provider anthropic_direct \
  --id key-3 \
  --secret-ref anthropic-key-3

# Re-enable a revoked credential after rotation
lenny-ctl admin credential-pools re-enable \
  --pool anthropic-prod \
  --credential key-1 \
  --reason "Key rotated at provider"
```

Adding by reference requires `platform-admin`. A `tenant-admin` adds a credential by value through the admin API `secretData` field. Rotate a revoked credential before re-enabling it, either by updating its Secret in the credentials namespace or by sending a credential update carrying `secretData`.

---

### Token Service Unavailability

**Symptoms:**
- `TokenServiceUnavailable` critical alert fires
- New credential-requiring sessions fail
- Existing sessions continue until lease expiry

**Diagnosis:**

```bash
# Check Token Service pods
kubectl get pods -n lenny-system -l app=lenny-token-service

# Check Token Service logs
kubectl logs -n lenny-system -l app=lenny-token-service --tail=50

# Check circuit breaker state
# Query: lenny_token_service_circuit_state
```

**Resolution:**

1. Check Token Service pod health and restart if necessary
2. Verify KMS connectivity (Token Service requires KMS for decryption)
3. Check ServiceAccount permissions for KMS access
4. Verify mTLS certificates between gateway and Token Service

---

### Recycling Pool Does Not Reuse Pods

On a `keep` pod the runtime process lives as long as the pod, unless `DemoteSDK` ends it, and on a `restart` pod each runtime process lives from its launch to the next whole-pod scrub ([Pod Lifecycle](../runtime-author-guide/lifecycle.md#runtime-process-lifetime)). Under either lifetime reuse depends on the runtime serving sequential sessions, and a pool under `recycle.runtimeProcess: keep` also needs the matching acknowledgment.

**Symptoms:**
- `lenny_pod_session_reuse_count` p50 is 1 on a pool with `recycle.enabled: true` and `recycle.maxSessionsPerPod` above 1
- Gateway `Info` records `recycle: pod retired at the recycle boundary` carry `reason=runtime_not_live`
- A pool create or update is refused with `400 VALIDATION_ERROR` naming `acknowledgeProcessLevelIsolation`
- Pods drain after a pool update, and gateway `Info` records carry `reason=kept_runtime_outside_rule`

**Diagnosis:**

```bash
# Retirement reasons recorded at the recycle boundary
kubectl logs -n lenny-system -l app=lenny-gateway --tail=500 | grep "retired at the recycle boundary"

# Drains of pods refused after a pool update
kubectl logs -n lenny-system -l app=lenny-gateway --tail=500 | grep kept_runtime_outside_rule
```

**Resolution:**

1. Retirements with `reason=runtime_not_live` mean the adapter reported at the recycle boundary that the runtime cannot serve the next session. The common cause is a runtime process that exits after each session, which no lifetime tolerates: a runtime does not exit at the end of a session. Fix the runtime so it keeps running and serves each later session keyed by `sessionId`. `reason=runtime_not_live` also follows every other cause of the adapter's not-live state, such as a hung runtime or a failed launch, end, or sweep by the runtime supervisor, which the [Pod Lifecycle](../runtime-author-guide/lifecycle.md#runtime-supervisor) page lists; read the adapter container's log of a retired pod for the cause.
2. A `400 VALIDATION_ERROR` naming `acknowledgeProcessLevelIsolation` means the pool is concurrent (`maxConcurrentSessions` above 1), or recycles with `maxSessionsPerPod` above 1, a `scrubProfile` other than `vm-restart`, and `recycle.runtimeProcess: keep`. Set `sessionPolicy.acknowledgeProcessLevelIsolation: true`. On a sequential pool, `recycle.runtimeProcess: restart`, `recycle.maxSessionsPerPod: 1`, or `recycle.scrubProfile: vm-restart` also removes the requirement. The `restart` value requires a restartable runtime, which carries `command`, runs in `session` mode, and does not declare `capabilities.preConnect: true`. The `maxSessionsPerPod: 1` and `scrubProfile: vm-restart` alternatives also require removing `recycle.runtimeProcess`, because pool admission rejects the field on a pool that does not reuse pods. Pool admission currently refuses `recycle.runtimeProcess: restart` on every pool with `400 VALIDATION_ERROR`, so the remedies available today are `acknowledgeProcessLevelIsolation: true`, `recycle.maxSessionsPerPod: 1`, and `recycle.scrubProfile: vm-restart`. <!-- interim: remove this sentence together with the pool-admission refusal of recycle.runtimeProcess: restart -->
3. Pods draining with `reason=kept_runtime_outside_rule` after an update that ended process reuse (`recycle.enabled: false`, `maxSessionsPerPod: 1`, `scrubProfile: vm-restart`, or a sequential pool's change of `recycle.runtimeProcess` from `keep` to `restart`) are expected. The gateway places no later session on a pod that served an earlier session and that the updated configuration no longer admits, which is every such pod when the pool no longer reuses pods and each `keep` pod after the change to `restart`, and drains each such pod an acquisition reads, so each tenant's next session starts on a fresh pod.

---

### PoolConfigDrift Alert

**Symptoms:**
- `PoolConfigDrift` warning alert fires
- Pool configuration in Postgres doesn't match CRD state
- `lenny_pool_config_reconciliation_lag_seconds` is high

**Diagnosis:**

```bash
# Check sync status
lenny-ctl admin pools sync-status --pool <name>

# Check PoolScalingController health
kubectl get pods -n lenny-system -l app=lenny-pool-scaling-controller
kubectl logs -n lenny-system -l app=lenny-pool-scaling-controller --tail=50
```

**Resolution:**

1. Check if PoolScalingController leader election has stalled
2. Verify RBAC permissions for CRD updates
3. Check for CRD validation errors in controller logs
4. If stale CRDs, follow the [CRD upgrade procedure](upgrades.html#crd-upgrades)

---

## Circuit Breaker Management

### Operator-Managed Circuit Breakers

Operator-managed circuit breakers are Redis-backed and propagate across all gateway replicas. They provide platform-wide request rejection for infrastructure-wide outages.

```bash
# List all circuit breakers
lenny-ctl admin circuit-breakers list

# Open a circuit breaker (rejects matching admission requests platform-wide).
# --limit-tier + --scope declare what the breaker matches against (see §11.6).
# Scope is immutable across the breaker's lifecycle — to change it, close the
# breaker and open a new one under a different name.
lenny-ctl admin circuit-breakers open <name> \
  --limit-tier runtime \
  --scope runtime=runtime_python_ml \
  --reason "runtime degraded — upstream 5xx"

# operation_type values come from the closed set:
#   uploads | delegation_depth | session_creation | message_injection
lenny-ctl admin circuit-breakers open uploads-paused \
  --limit-tier operation_type \
  --scope operation_type=uploads \
  --reason "storage provider incident INC-123"

# Close a circuit breaker (body is empty; persisted scope is retained across
# open→closed→open cycles for the same name).
lenny-ctl admin circuit-breakers close <name>
```

### Per-Replica Automatic Circuit Breakers

Each gateway subsystem has its own per-replica automatic circuit breaker. These are not shared across replicas -- each replica independently discovers failures.

**Behavior:**
- Clients may see non-deterministic 503s during the convergence window
- All replicas converge to open state within seconds
- Clients should retry on 503; load balancer distributes retries

### SDK-Warm Circuit Breaker

Pools with `preConnect: true` have an SDK-warm circuit breaker that trips when SDK warm startup systematically fails:

```bash
# Override SDK-warm circuit breaker state
lenny-ctl admin pools circuit-breaker --pool <name> --state disabled

# Restore automatic control
lenny-ctl admin pools circuit-breaker --pool <name> --state auto
```

---

## Orphan Reconciliation

### Automatic Reconciliation

The gateway runs a periodic orphan reconciler every 60 seconds that:

1. Detects sessions with no responsive pod
2. Detects pods with no corresponding session
3. Transitions orphaned sessions to `failed` state
4. Cleans up orphaned `PodClaim` resources

Monitor via:
- `lenny_orphan_session_reconciliations_total` -- orphaned sessions cleaned up
- `lenny_orphaned_claims_total` -- orphaned claims deleted
- `lenny_orphan_tasks_active` -- active orphan tasks awaiting cleanup

### Manual Investigation

```bash
# Investigate a specific session
lenny-ctl admin sessions get <session-id>

# Force-terminate a stuck session
lenny-ctl admin sessions force-terminate <session-id>
```

### Orphan Task Alerts

| Alert | Condition | Action |
|---|---|---|
| `PodClaimOrphanRateHigh` | > 10 orphans in 15 min | Check gateway stability and the gateway log for pod releases that failed or did not run. The controller drains the pod of an orphaned claim once the claim's last binding change is older than the claim orphan timeout (`controller.claimOrphanTimeoutSeconds`, default 15 minutes) and no session uses the pod, where a session that has ended counts until the gateway releases its pod, for at most the claim orphan timeout. |
| `OrphanTasksPerTenantHigh` | > 80% of `maxOrphanTasksPerTenant` | Check for misbehaving orchestrator |

---

## Emergency Procedures

### Emergency Credential Revocation

When a credential is compromised:

```bash
# Revoke a single credential (terminates all active leases)
lenny-ctl admin credential-pools revoke-credential \
  --pool <pool-name> \
  --credential <credential-id> \
  --reason "Credential compromised -- incident INC-1234"

# Revoke an entire pool
lenny-ctl admin credential-pools revoke-pool \
  --pool <pool-name> \
  --reason "All keys in pool potentially compromised"
```

### Emergency Pool Drain

To immediately stop new sessions on a pool:

```bash
lenny-ctl admin pools drain --pool <pool-name>
```

This:
- Stops new session assignments
- Returns estimated drain completion time
- New requests receive `503 POOL_DRAINING` with `Retry-After`
- Existing sessions complete normally

### Force-Terminate Stuck Sessions

```bash
# Identify stuck sessions
lenny-ctl admin sessions get <session-id>

# Force terminate
lenny-ctl admin sessions force-terminate <session-id>
```

### Quota Reconciliation After Redis Recovery

After a Redis restart or extended outage:

```bash
lenny-ctl admin quota reconcile --all-tenants
```

This re-aggregates in-flight session usage from Postgres into Redis.

### Audit Partition Management

If the SIEM forwarder is stalled and audit partitions are being held:

```bash
# Check held partitions (look for AuditPartitionDropBlocked alerts)

# Force-drop a partition (acknowledges data loss)
lenny-ctl audit drop-partition <partition-name> --force --acknowledge-data-loss
```

The forced drop deletes past-retention rows only up to the tenant's first non-`gdpr.*` row that is still inside the retention window, because the chain verifiers need every row after that row. A past-retention row after it stays until the younger rows before it age out, and the SIEM held-row count no longer counts it. The forced drop also keeps the tenant's newest row, whatever its age. The `AuditRetentionHeld` alert reports rows that stay past retention for 24 hours; the [audit-retention-held runbook](../runbooks/audit-retention-held.md) describes the causes.

---

## Diagnostic Commands Quick Reference

| Task | Command |
|---|---|
| Check system pods | `kubectl get pods -n lenny-system` |
| Check agent pods | `kubectl get pods -n lenny-agents` |
| Check warm pools | `kubectl get podsets -A` |
| Check sandbox status | `kubectl get agentpods -A` |
| Gateway health | `kubectl exec deploy/lenny-gateway -- wget -qO- http://localhost:8080/healthz` |
| Pool status | `lenny-ctl admin pools get <name>` |
| Pool sync status | `lenny-ctl admin pools sync-status <name>` |
| Session investigation | `lenny-ctl admin sessions get <id>` |
| Credential pool health | `lenny-ctl admin credential-pools get --pool <name>` |
| Migration status | `lenny-ctl migrate status` |
| Run preflight | `lenny-ctl preflight --config values.yaml` |
| Circuit breaker list | `lenny-ctl admin circuit-breakers list` |
