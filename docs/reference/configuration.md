---
layout: default
title: Configuration Reference
parent: Reference
nav_order: 4
---

# Configuration Reference
{: .no_toc }

Complete reference for all Helm `values.yaml` configuration fields, organized by component. Each field includes its type, default value, description, and validation rules.

<details open markdown="block">
  <summary>Table of contents</summary>
  {: .text-delta }
- TOC
{:toc}
</details>

---

## Gateway configuration

### Core gateway settings

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `gateway.maxSessionsPerReplica` | int | 50 (Starter), 200 (Growth), 400 (Scale/Platform) | Maximum concurrent sessions per gateway replica. Used for `GatewaySessionBudgetNearExhaustion` alert (capacity ceiling, not an HPA trigger). Values are provisional -- must be calibrated by the first-working-slice benchmark harness. The Scale-size value (400) assumes the gateway's LLM routing subsystem has been extracted to a dedicated service. | Must be > 0. |
| `gateway.maxCreatedStateTimeoutSeconds` | int | 300 | Maximum time a session can remain in `created` state before automatic cleanup. Also governs the upload token lifetime, which the session row records as the token's expiry. | Must be > 0. |
| `gateway.maxSuspendedPodHoldSeconds` | int | 900 | Platform-wide ceiling on how long a session suspended by an interrupt holds its pod. When the hold ends, the gateway checkpoints the workspace and releases the pod, and the session stays `suspended`. When the checkpoint fails, the gateway keeps the pod held, emits `session.suspension_checkpoint_failed`, and retries the checkpoint at the next evaluation 60 seconds later. When the session's dead-letter queue holds a message the gateway accepted after the session entered `suspended`, the gateway resumes the session rather than releasing the pod. When the concurrent-session admission check refuses that resume, the gateway still checkpoints the workspace and releases the pod, the session stays `suspended`, and the gateway leader resumes it at a later `gateway.suspendedBacklogRecheckSeconds` evaluation once the check admits it. An idle suspension holds no pod. Deployer-set; tenant policy may further restrict. | Must be > 0. |
| `gateway.maxSuspendedSessionSeconds` | int | 604800 | Suspended-session lifetime. A session that stays `suspended` this long after entering `suspended`, with or without its pod, is transitioned to `expired` with the `max_idle_time` reason. Default 7 days. | Must be > 0, and less than `delegation.budgetKeyTTLSeconds`. |
| `gateway.suspendedBacklogRecheckSeconds` | int | 300 | Interval at which the gateway leader evaluates each `suspended` session whose pod was released. The leader resumes the session when it was idle-suspended and its dead-letter queue or inbox holds a message, or when it was suspended for another reason, such as an interrupt, and its dead-letter queue holds a message the gateway accepted after the session entered `suspended`. The concurrent-session admission check governs each resume, and the leader evaluates a refused session again at the next interval. | Must be >= 30. |
| `gateway.partialRecoveryThresholdFraction` | float | 0.5 | Fraction of expected manifest entries that must be recovered during partial-manifest recovery before the gateway declares recovery successful. Values below this fraction leave the gateway in degraded mode and emit `lenny_gateway_partial_recovery_below_threshold_total`. | 0.0-1.0. |

### Subsystem concurrency limits

Each gateway subsystem has independently configurable concurrency and queue-depth settings.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `gateway.subsystems.streamProxy.maxConcurrent` | int | Varies by deployment size (see Deployment Topology) | Maximum concurrent goroutines for the Stream Proxy subsystem. | Must be > 0. |
| `gateway.subsystems.uploadHandler.maxConcurrent` | int | Varies by deployment size | Maximum concurrent goroutines for the Upload Handler subsystem. | Must be > 0. |
| `gateway.subsystems.mcpFabric.maxConcurrent` | int | Varies by deployment size | Maximum concurrent goroutines for the MCP Fabric subsystem. | Must be > 0. |
| `gateway.subsystems.llmProxy.maxConcurrent` | int | Varies by deployment size | Maximum concurrent goroutines for the gateway's LLM routing subsystem. | Must be > 0. |

### Extraction thresholds

Configurable thresholds for subsystem extraction decisions. All values are provisional and must be calibrated by the first-working-slice benchmark harness.

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `gateway.extractionThresholds.streamProxy.queueDepth` | int | 500 | Queue depth threshold for Stream Proxy extraction consideration. |
| `gateway.extractionThresholds.streamProxy.p99AttachLatencyMs` | int | 800 | P99 attach latency threshold (ms). |
| `gateway.extractionThresholds.uploadHandler.activeConcurrent` | int | 200 | Active upload threshold. |
| `gateway.extractionThresholds.mcpFabric.activeDelegations` | int | 1000 | Active delegation threshold. |
| `gateway.extractionThresholds.mcpFabric.p99OrchestrationLatencyMs` | int | 2000 | P99 orchestration latency threshold (ms). |
| `gateway.extractionThresholds.llmProxy.activeConnections` | int | 2000 | Active upstream LLM connection threshold. |

### LLM Proxy

For pools configured with `deliveryMode: proxy` (the default), the gateway's LLM routing subsystem terminates OpenAI/Anthropic requests coming from agent pods and talks to the upstream LLM provider on the pods' behalf. This keeps real provider API keys out of pod memory — keys are held only in the gateway process, and credential rotation does not interrupt traffic. Pools configured with `deliveryMode: direct` bypass this subsystem: the gateway materializes a short-lived credential onto the pod and the runtime calls the provider itself, so the settings below do not apply to that traffic. For deployers who want to route through a shared external LLM gateway (LiteLLM, Portkey, cloud-managed), see [external LLM proxy](../operator-guide/external-llm-proxy.md).

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `gateway.llmProxy.proxyDialects` | string[] | `["openai", "anthropic"]` | Proxy dialects enabled for runtime-facing endpoints. Must cover every `Runtime.credentialCapabilities.proxyDialect` in use. | Subset of `openai`, `anthropic`. |
| `gateway.llmProxy.anthropicVersion` | string | (latest stable as of each Lenny release) | Default `anthropic-version` header value the translator injects when the runtime does not supply one. | Valid Anthropic API version string. |
| `gateway.llmProxy.upstreamTLSVerify` | bool | `true` | Verify upstream provider TLS certificates on outbound calls from the gateway process. | -- |
| `gateway.leaseExtension.proxyExtensionWaitTimeout` | duration | `5s` | For a proxy-mode session that exhausts its token budget, how long the gateway waits in-path for an automatic lease extension to resolve before returning `BUDGET_EXHAUSTED` for the current request. A fast automatic or quick-approval extension resolves within this window and stays transparent to the runtime; a slower human approval continues out of band, and the session recovers on a later request once the extension resolves. Operator-tunable. | Valid Go duration; must be > 0. |

---

## Pool configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `pool.minWarm` | int | Per-pool | Minimum number of idle warm pods to maintain. The PoolScalingController reconciles toward this target. | Must be >= 0. |
| `pool.isolationProfile` | string | `sandboxed` | Isolation profile for pods in this pool. One of `standard` (runc — dev only, requires `allowStandardIsolation: true`), `sandboxed` (gVisor — default), `microvm` (Kata). | Must be one of the three profile names. |
| `pool.runtimeClass` | string | Derived from `isolationProfile` | Explicit Kubernetes `RuntimeClass` override. Normally leave unset and let `isolationProfile` select the default: `runc` | `gvisor` | `kata`. | Must be a valid `RuntimeClass` name on the cluster. |
| `pool.resources.cpu` | string | `"250m"` (request), `"2"` (limit) | CPU request and limit for agent containers. | Valid Kubernetes resource quantity. |
| `pool.resources.memory` | string | `"256Mi"` (request), `"2Gi"` (limit) | Memory request and limit for agent containers. | Valid Kubernetes resource quantity. |
| `pool.executionMode` | string | `session` | Pod execution mode: `session` (a managed session bound to a claimed pod, parameterized by `sessionPolicy`) or `service` (each message routed to any ready replica). | One of `session`, `service`. |

### sessionPolicy (session mode)

The `sessionPolicy` block parameterizes session mode. `taskPolicy` and `concurrentWorkspacePolicy` are removed; their fields are relocated here. Service mode does not use `sessionPolicy`; it keeps a per-pod [slot](glossary#slot) bound through `pool.maxConcurrent`.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `sessionPolicy.maxConcurrentSessions` | int | 1 | Simultaneous sessions per pod. | `> 1` requires `acknowledgeProcessLevelIsolation: true`. |
| `sessionPolicy.acknowledgeProcessLevelIsolation` | bool | `false` | Acknowledges process-level co-tenancy, and on a recycling pool under `recycle.runtimeProcess: keep` acknowledges that a later session can run in the runtime process that served an earlier one. | Required when `maxConcurrentSessions > 1`, and on a pool with `recycle.enabled: true`, `recycle.maxSessionsPerPod` above 1, a `recycle.scrubProfile` other than `vm-restart`, and `recycle.runtimeProcess: keep`; pool admission refuses such a pool without it. |
| `sessionPolicy.recycle.enabled` | bool | `false` | Reuse the pod across sequential sessions with a whole-pod scrub at the occupancy-zero boundary. | `true` requires `acknowledgeBestEffortScrub: true`. |
| `sessionPolicy.recycle.acknowledgeBestEffortScrub` | bool | `false` | Acknowledges that the recycle scrub is best-effort. | Required when `recycle.enabled: true`. |
| `sessionPolicy.recycle.maxSessionsPerPod` | int | none | Sessions served before the pod retires. Counts every session served. | Required when `recycle.enabled: true`. |
| `sessionPolicy.recycle.maxPodUptimeSeconds` | int | unset | Wall-clock uptime cap before the pod retires. | Optional; must be `> 0` when set. |
| `sessionPolicy.recycle.maxScrubFailures` | int | 3 | Cumulative scrub failures before the pod retires. | Must be `> 0`. |
| `sessionPolicy.recycle.onScrubFailure` | string | `warn` | Disposition on a failed scrub below the limit. | One of `warn`, `fail`. |
| `sessionPolicy.recycle.scrubProfile` | string | `standard` | Scrub procedure. `vm-restart` retires the pod at the recycle boundary and provisions a fresh replacement pod, which is a fresh guest VM, from the warm pool; `in-place` runs the standard scrub inside the continuing VM guest. | One of `standard`, `vm-restart`, `in-place`. |
| `sessionPolicy.recycle.runtimeProcess` | string | none | The runtime-process lifetime of the pods the pool creates. `keep` keeps a pod's runtime process across the recycle boundary; `restart` ends it in each whole-pod scrub, and the next session runs in a newly launched process. Each pod keeps the lifetime it was created with. See [Runtime process lifetime](execution-modes.md#runtime-process-lifetime). | One of `keep`, `restart`. Required, with no default, when `recycle.enabled: true`, `recycle.maxSessionsPerPod` is above 1, and `scrubProfile` is not `vm-restart`; rejected on every other pool. `restart` is rejected on a runtime that is not restartable (one that carries no `command`, runs in `service` mode, or declares `capabilities.preConnect: true`). |
| `sessionPolicy.recycle.acknowledgeMicrovmResidualState` | bool | `false` | Acknowledges that guest-kernel residual state persists across the pinned tenant's sessions in the continuing guest. | Required when `scrubProfile: in-place`. |
| `sessionPolicy.recycle.allowCrossTenantReuse` | bool | `false` | Applies only to the sequential-reuse path under `microvm` isolation. A recycled pod stays pinned to its tenant and is never reused across tenants (see [Multi-Tenancy](../operator-guide/multi-tenancy.md)). | Requires `isolationProfile: microvm`; never permitted when `maxConcurrentSessions > 1`. |
| `sessionPolicy.cleanupCommands` | string[] | `[]` | Deployer cleanup commands run at the recycle boundary. On a sidecar pod of a `type: agent` runtime the runtime supervisor runs them in the runtime image at the agent UID, with the workspace base as working directory; on every other pod the adapter runs them in its own container. | -- |
| `sessionPolicy.cleanupTimeoutSeconds` | int | 60 | Timeout for `cleanupCommands` plus the scrub-report grace. | Must be `> 0`. |
| `sessionPolicy.maxSessionAgeSeconds` | int | 7200 | Active-time session age cap. Paused while the session is `suspended` and in the recovery states. | Must be `> 0`. |
| `sessionPolicy.maxClientIdleSeconds` | int | 900 | Inactivity bound before idle suspension, or before expiry for a session that cannot be idle-suspended. | Must be `> 0`. |
| `sessionPolicy.slotRetries` | int | 1 | Retries for failed slots when `maxConcurrentSessions > 1`. | Must be `>= 0`. |
| `sessionPolicy.onPoolExhausted` | string | `reject` | Pool-exhaustion behavior. `queue` holds the request in the per-pool FIFO. | One of `reject`, `queue`. |
| `sessionPolicy.maxQueueWaitSeconds` | int | 30 | Queue wait bound when `onPoolExhausted: queue`. | Must be `> 0`. |
| `pool.maxConcurrent` | int | none | Service-mode per-pod slot bound; readiness-driven routing selects a new pod when a pod reaches capacity. | Service mode only. |

### Checkpointing configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `pool.checkpointing.enabled` | bool | `true` | Enable periodic workspace checkpointing. | -- |
| `pool.checkpointing.interval` | int | 600 | Alias for `periodicCheckpointIntervalSeconds`. | Must be > 0 when enabled. |
| `pool.checkpointing.workspaceSizeLimitBytes` | int | 536870912 (512 Mi) | Maximum workspace size for checkpointing. Workspaces exceeding this limit skip checkpoint and log a warning. The pre-checkpoint size probe increments `lenny_checkpoint_size_exceeded_total`. | Must be > 0. |
| `pool.periodicCheckpointIntervalSeconds` | int | 600 | Interval between periodic checkpoint attempts for active sessions. | Must be > 0 when checkpointing enabled. |

### Elicitation policy

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `pool.elicitationDepthPolicy` | string | `suppress_at_depth: 3` | Controls which elicitation types are allowed at each delegation depth. Options: `allow_all`, `suppress_at_depth: N` (suppress at depth N+), `block_all`. | Valid policy string. |
| `pool.urlModeElicitation.enabled` | bool | `false` | Enable URL-mode elicitation for agent-initiated OAuth flows. | -- |
| `pool.urlModeElicitation.domainAllowlist` | string[] | `[]` | Allowed domains for URL-mode elicitation. Required when `enabled: true`. Returns `URL_MODE_ELICITATION_DOMAIN_REQUIRED` if empty when enabled. | Non-empty when `enabled: true`. |

### Scaling policy

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `pool.scalingPolicy.podWarmupSecondsBaseline` | int | 30 | Expected pod warmup duration. Used to compute `WarmPoolReplenishmentSlow` alert threshold (2x this value). | Must be > 0. |
| `pool.scalingPolicy.sdkConnectTimeoutSeconds` | int | 60 | Maximum time for SDK warm connection establishment before marking pod as failed. | Must be > 0. |
| `pool.maxWorkspaceSealDurationSeconds` | int | 300 | Maximum retry window for workspace seal-and-export. | Must be > 0. The gateway refuses to start when the seal window it runs with (the gateway flag `--workspace-seal-max-duration-seconds`) is not greater than the usage quiescence timeout set by the gateway flag `--delegation-usage-quiescence-timeout-seconds` (default 5 s). Pool admission does not refuse a pool on this bound. |

---

## Runtime configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `runtime.name` | string | Required | Unique name for the runtime. | Non-empty, alphanumeric with hyphens. |
| `runtime.image` | string | Required | Container image reference (digest recommended for production). | Valid image reference. |
| `runtime.type` | string | `agent` | Runtime type: `agent` (participates in Lenny's task lifecycle) or `mcp` (hosts an MCP server; no task lifecycle, no `capabilities`). | One of `agent`, `mcp`. |
| `runtime.executionMode` | string | `session` | Execution mode: `session` (a managed session bound to a claimed pod, parameterized by `sessionPolicy`) or `service` (each message routed to any ready replica with no conversation continuity). | One of `session`, `service`. |
| `runtime.capabilities` | object | `{}` | Runtime capability declarations. | See capabilities table below. |
| `runtime.agentInterface` | object | `{}` | A2A-style agent card metadata published for clients: `description`, `inputModes`, `outputModes`, `supportsWorkspaceFiles`, `skills`, `examples`. Not a protocol selector. | -- |
| `runtime.publishedMetadata` | object | `{}` | Metadata published in the runtime registry for client discovery. | -- |
| `runtime.sdkWarmBlockingPaths` | string[] | `["CLAUDE.md", ".claude/*"]` | Glob patterns for files that trigger SDK-warm demotion. Empty list disables demotion. Uses Go `path.Match` with `**` support. | Valid glob patterns. |
| `runtime.delegationPolicyRef` | string | `null` | Reference to a named `DelegationPolicy` resource. | Must reference an existing policy if set. |

### Runtime capabilities

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `capabilities.preConnect` | bool | `false` | Enable SDK-warm mode. Requires adapter to implement `DemoteSDK` RPC. |
| `capabilities.midSessionUpload` | bool | `false` | Allow file uploads during active sessions. |
| `capabilities.checkpoint` | bool | `false` | Support for workspace checkpointing. |
| `capabilities.injection` | object | `{ supported: false }` | Whether the runtime accepts injected (mid-session) messages. When unsupported, the gateway rejects injection attempts at the API level. |

---

## Session configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `session.maxSessionAgeSeconds` | int | 7200 | Maximum active time of a session before automatic expiry. Age counts while the session is `starting`, `running`, or `input_required`, and is paused while it is `suspended`, `resume_pending`, `resuming`, or `awaiting_client_action`. | Must be > 0. |
| `session.maxClientIdleSeconds` | int | 900 | Maximum time a `running` session goes without qualifying activity. When it elapses, the gateway idle-suspends the session: it checkpoints the workspace, releases the pod or slot, and the session stays `suspended` until a message or a resume call. A session that cannot be idle-suspended (a `type: mcp` runtime or an `executionMode: service` pool) is expired with the `max_idle_time` reason instead. A session whose runtime adapter observed activity within the window, including a runtime's `busy` report, stays `running`. Qualifying events: a message the runtime adapter writes to the runtime, a tool approval or denial, an elicitation response, an attach, an `agent_output` or `tool_use` event, a `lenny/await_children` call and each partial result from its stream, each upstream LLM chunk proxied to the pod (proxy delivery mode), and each `ReportUsage` pull that returns a non-zero token delta (direct delivery mode). Not evaluated during `input_required`; paused during `suspended`, `resume_pending`, `resuming`, and `awaiting_client_action`. | Must be > 0. |
| `session.maxElicitationsPerSession` | int | 50 | Maximum elicitation requests per session. Prevents agents from spamming the user. | Must be > 0. |
| `session.maxElicitationWait` | int | 600 | Maximum time (seconds) a session waits for a human response to an elicitation. If exceeded, the elicitation is dismissed and the pod receives a timeout error. | Must be > 0. |
| `session.maxResumeWindowSeconds` | int | 900 | Maximum time a session stays in `resume_pending` before it moves to `awaiting_client_action`. | Must be > 0. |
| `session.maxAwaitingClientActionSeconds` | int | 900 | Maximum time in `awaiting_client_action` before automatic expiry. Timer starts fresh on entry. | Must be > 0. |
| `session.maxRequestInputWaitSeconds` | int | 600 | Maximum time a `lenny/request_input` call blocks before timeout. | Must be > 0. |
| `session.retryPolicy.maxRetries` | int | 2 | Maximum automatic retry attempts for retryable failures. | Must be >= 0. |

---

## Scaling configuration (HPA)

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `scaling.hpa.minReplicas` | int | Varies by deployment size | Minimum gateway replicas. | Must be > 0. |
| `scaling.hpa.maxReplicas` | int | Varies by deployment size | Maximum gateway replicas. | Must be >= minReplicas. |
| `scaling.hpa.targetUtilization` | int | 80 | CPU target utilization percentage for the Horizontal Pod Autoscaler (HPA). | 1-100. |
| `scaling.hpa.requestQueueDepth.target` | int | 10 | Target `averageValue` for `lenny_gateway_request_queue_depth` HPA metric. | Must be > 0. |

### HPA defaults by deployment size

| Parameter | Starter | Growth | Scale | Platform |
|:----------|:--------|:-------|:------|:---------|
| `maxSessionsPerReplica` | 50 | 200 | 400 | 400 |
| HPA target utilization | 80% | 80% | 80% | 80% |

---

## Messaging configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `messaging.defaultScope` | string | `direct` | Default messaging scope for sessions without overrides. | One of `direct`, `siblings`. |
| `messaging.maxScope` | string | `siblings` | Absolute ceiling -- no tenant or runtime can widen beyond this. | One of `direct`, `siblings`. |
| `messaging.durableInbox` | bool | `false` | Use Redis-list-backed inbox instead of in-memory. Provides durability across coordinator crashes. | -- |
| `messaging.maxInboxSize` | int | 500 | Maximum messages per session inbox. Overflow drops oldest message. | Must be > 0. |
| `messaging.maxDLQSize` | int | 500 | Maximum messages in dead-letter queue per session. | Must be > 0. |

---

## EventBus / CloudEvents transport

Inter-subsystem events use a CloudEvents v1.0.2 envelope over Redis pub/sub (`RedisEventBus` is the shipped implementation). `type` values follow `dev.lenny.<short_name>`.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `eventBus.source` | string | `https://lenny.example.com` | CloudEvents `source` attribute. Should be the deployment's canonical URL. | Valid URI-reference. |
| `eventBus.typePrefix` | string | `dev.lenny` | Prefix for CloudEvents `type` values. Concrete events append a short name (`dev.lenny.session_completed`, `dev.lenny.session_state_changed`, `dev.lenny.alert_fired`, etc). | Non-empty, reverse-DNS style. |
| `eventBus.datacontenttype` | string | `application/json` | CloudEvents `datacontenttype` for payloads on this bus. | Valid MIME type. |
| `eventBus.redis.channelPrefix` | string | `lenny:events` | Redis pub/sub channel prefix. Per-topic channels are `<prefix>:<topic>`. | Non-empty. |
| `eventBus.publishQueueDepth` | int | 2048 | In-memory publish buffer. Overflow drops events and increments `lenny_event_bus_publish_dropped_total`. | Must be > 0. |

---

## Storage configuration

### Postgres

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `postgres.connectionString` | string | Required | PostgreSQL connection string. Supports DSN format. | Valid DSN. |
| `postgres.connectionPooler` | string | `pgbouncer` | Connection pooler mode: `pgbouncer` (self-managed, supports `connect_query` sentinel) or `external` (cloud-managed proxy; activates the `lenny_tenant_guard` migration for row-level security). Defaults to `external` when the top-level `backends` answer-file value is `cloud-managed`. | One of `pgbouncer`, `external`. |

### Redis

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `redis.connectionString` | string | Required | Redis connection string. | Valid Redis connection string. |

### MinIO / Object storage

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `minio.endpoint` | string | Required | MinIO endpoint URL. Supports S3, GCS, or Azure Blob with appropriate configuration. | Valid URL. |
| `minio.accessKey` | string | Required | MinIO access key. | Non-empty. |
| `minio.secretKey` | string | Required | MinIO secret key. | Non-empty. |

---

## Security configuration

### TLS

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `tls.enabled` | bool | `true` | Enable TLS for all external and internal communication. |
| `tls.certManager.enabled` | bool | `true` | Use cert-manager for automatic certificate lifecycle. |
| `tls.certManager.issuerRef` | string | -- | Reference to cert-manager Issuer or ClusterIssuer. |

### OIDC / OAuth

Lenny authenticates client requests with OIDC (OpenID Connect), the standard identity-provider layer on top of OAuth 2.0.

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `auth.oidc.issuerUrl` | string | Required outside dev mode | Identity-provider issuer URL used to validate client tokens. The chart renders it into the gateway flag `--oidc-issuer-url`. |
| `auth.oidc.clientId` | string | Required outside dev mode | Identity-provider client ID. Every identity-provider token the gateway accepts must carry it as an audience. The chart renders it into the gateway flag `--oidc-client-id`. |

### Token exchange (`/v1/oauth/token`)

`/v1/oauth/token` is the canonical endpoint for token issuance, rotation, and delegation token minting via RFC 8693. Grant type URN: `urn:ietf:params:oauth:grant-type:token-exchange`.

A rotation or scope-narrowing request that carries no `expires_in` issues a JWT whose holder obtains a new token before expiry, and that JWT receives the default lifetime that `auth.capabilityTokenTtlSeconds` sets (see [Web Playground configuration](#web-playground-configuration)). A request that carries `expires_in` of at least 60 seconds receives that lifetime, and a smaller value is rejected with `invalid_request`. The issued token's lifetime is then capped by the subject token's expiry and by the per-dialect cap. A delegation child token minted with an `actor_token` and no `expires_in` does not take the `auth.capabilityTokenTtlSeconds` default: its lifetime is the earliest of the subject token's expiry, the actor token's expiry, and the per-dialect cap. A delegation child token minted with `expires_in` is also capped by the actor token's expiry. Tokens whose holder has no refresh path do not take the default.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `tokenExchange.rateLimitPerUser` | int | 60 | Maximum `/v1/oauth/token` requests per user per minute. Token rotation and `a2a_delegation` child-token minting share this budget. | Must be > 0. |
| `tokenExchange.requireActorToken` | bool | `true` | Require `actor_token` on `a2a_delegation` child-token minting. Enforces the parent→child chain of custody. | -- |
| `tokenExchange.supportedSubjectTokenTypes` | string[] | `["urn:ietf:params:oauth:token-type:access_token", "urn:ietf:params:oauth:token-type:jwt"]` | Accepted `subject_token_type` values. | Subset of IANA-registered token types. |

### Token revocation

Each gateway replica keeps the revoked tokens in memory and reads them again from Postgres every 30 seconds and each time Redis confirms its revocation subscription, at startup and after each reconnect. The reconnect spacing bounds how often a Redis connection that keeps dropping starts such a read. See [Security](../operator-guide/security.md) for how the reads bound the time a replica accepts a revoked token.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `auth.revocationReconnectSpacing` | string | `5s` | The reconnect spacing: the minimum interval between the starts of two revocation reads that subscription confirmations start on one gateway replica. A confirmation inside the spacing waits until it has passed; the 30-second reads keep their schedule. `0s` starts every such read at once. The chart renders it into the gateway flag `--revocation-reconnect-spacing`. | A non-negative duration with a unit, such as `500ms`, `5s`, or `1m`. |

---

### KMS

Lenny uses a Key Management Service (KMS) to wrap and unwrap data-encryption keys for sensitive at-rest data and to sign every Lenny-issued JWT with ES256. The gateway and the Token Service sign with one key, and the gateway, the Token Service, and `lenny-ops` verify with the public keys they fetch from the KMS at startup. See [JWT key rotation](../runbooks/jwt-key-rotation.md) for the rotation procedure.

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `kms.provider` | string | `local` | KMS provider: `aws`, `gcp`, `azure`, or `local`. `local` derives its keys from a master key and is for development only; the gateway, the Token Service, and `lenny-ops` refuse to start with `local` in a production deployment. |
| `kms.aliases` | string | `""` | Comma-separated `alias=key` mapping. Two entries are reserved for JWT signing: `platform:jwt-signing` names the P-256 key that signs every Lenny-issued JWT, and the optional `platform:jwt-verify` names a second key that verifies and never signs, which is mapped only during a key rotation. Two more entries are reserved for the redaction receipt key: `platform:audit-signing` names the P-256 key that signs every redaction receipt, and a gateway on a cloud provider does not start without it; the optional `platform:audit-verify` names the previous receipt key after a rotation ([Security](../operator-guide/security.md#redaction-receipt-signing-key)). On a cloud provider each of these entries must name an immutable key version: an AWS key ID or key ARN, a GCP CryptoKeyVersion name ending in `/cryptoKeyVersions/<n>`, or an Azure key identifier with a non-empty `@<version>` suffix. A process refuses to start when one of them names a repointable reference, such as an AWS alias, a GCP CryptoKey without a version, or an Azure key without a version. A key-encryption key entry, such as `platform:credential-leases`, is not a signing key and may name a repointable reference. |
| `kms.signQuotaPerSecond` | int | -- | The provider's asymmetric `Sign` quota per second for the account and region. Required when `kms.provider` is not `local`, and the chart refuses to render without it. It has no default because provider quotas vary by account and region. The `KMSSignQuotaApproaching` alert fires when the fleet sign rate exceeds 80% of this value. Must be at least 1. |
| `kms.endpointCIDR` | string | `0.0.0.0/0` | Destination CIDR of the KMS HTTPS endpoint (TCP 443). The Token Service egress NetworkPolicy always carries it, and the gateway and `lenny-ops` egress NetworkPolicies carry it when `kms.provider` is not `local`. When `kms.provider` is not `local`, the chart refuses to render while the value is `0.0.0.0/0` or `::/0`, because an unrestricted peer would cancel the private-range and metadata-service exclusions of the external HTTPS egress rule. A cloud deployment sets it to the subnet of the provider's private KMS endpoint. |
| `kms.keyId` | string | -- | KMS key identifier for envelope encryption. |

---

## Observability configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `global.traceSamplingRate` | float | 0.10 | Default probabilistic trace sampling rate (0.0-1.0). 100% for errors, slow requests, and delegation trees. | 0.0-1.0. |
| `slo.validated` | bool | `false` | Set to `true` by the SLO-validation benchmark automation after a Growth-sized load run passes. Suppresses the provisional-values startup warning. | -- |
| `slo.burnRate.fastMultiplier` | int | 14 | Fast-window burn rate multiplier for SLO alerts. | Must be > 0. |
| `slo.burnRate.slowMultiplier` | int | 3 | Slow-window burn rate multiplier for SLO alerts. | Must be > 0. |
| `monitoring.alertOverrides.<AlertName>` | map | `{}` | Fields that replace the matching fields of a bundled alert rule, keyed by alert name; a field an entry leaves out keeps its bundled value, and `enabled: false` removes the rule. For example, `monitoring.alertOverrides.AuditRetentionHeld.for: 72h` changes how long `lenny_audit_retention_held_rows` stays above zero before `AuditRetentionHeld` fires, 24 hours as bundled. | A field of a Prometheus alerting rule, or `enabled`. |

---

## Audit configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `audit.retentionPreset` | string | `soc2` | Audit retention preset. Options: `soc2` (365d), `fedramp-high` (1095d), `hipaa` (2190d), `nis2-dora` (1825d), `custom`. The retention sweep deletes a tenant's rows past the window only up to the first non-`gdpr.*` row it keeps; a later row past the window, `gdpr.*` rows included, stays until every non-`gdpr.*` row before it is deleted. A row with a `created_at` in the future, or one the SIEM delivery guard holds, therefore holds every row after it. A future `created_at` holds rows for at most `audit.maxCreatedAtSkewSeconds`, because the audit trigger refuses a later value. The sweep and the forced partition drop never delete a tenant's newest row, whatever its age, so a tenant with no new event keeps one row past the window. `lenny_audit_retention_held_rows` counts the rows held past the window. | Valid preset name. |
| `audit.retentionDays` | int | 365 | Custom retention days. Used when `retentionPreset: custom`. The sweep applies it as `audit.retentionPreset` describes, including the newest row it keeps. | Must be > 0. |
| `audit.gdprRetentionDays` | int | 2555 | Retention for GDPR erasure receipt rows. Hard minimum floor. | Must be >= 2555. |
| `audit.maxCreatedAtSkewSeconds` | int | 300 | How many seconds an audit row's `created_at` may lie ahead of the database clock at its INSERT. The value also sets part of the margin of `lenny_audit_retention_held_rows`, which counts only rows older than the retention cutoff by more than this skew plus the advisory lock's acquire budget, so a larger value widens that margin. The `lenny_audit_immutability` trigger refuses an INSERT past the bound, for every database role, and the audit write fails. The bound covers the clock difference between a gateway replica and the database, and it limits how long a row with a future `created_at` holds the retention sweep. Deferred and buffered writes carry a past `created_at` and are not affected. The `lenny-migrate` Job passes the value to `lenny-migrate up` as `--audit-max-created-at-skew-seconds` and writes it into the `audit_integrity_settings` table, on which only the migration role holds a privilege, so a change takes effect at the next `helm upgrade`. | Must lie between 1 and 86400. The chart refuses to render, and `lenny-migrate up` exits with code 2, on any other value. |
| `audit.retiredReceiptKeyIds` | list of strings | `[]` | KMS key identifiers of retired redaction receipt signing keys that the chain verifiers keep trusting after neither `platform:audit-signing` nor `platform:audit-verify` names them. Keep each listed key in the KMS and in the list for `audit.gdprRetentionDays`. | Each entry names one key version on a cloud provider; the gateway does not start when it cannot read a listed key from the KMS. |
| `audit.siem.endpoint` | string | -- | External SIEM endpoint for audit event forwarding. Required for regulated `complianceProfile` tenants. | Valid URL when set. |
| `audit.siem.maxDeliveryLagSeconds` | int | 30 | Maximum acceptable SIEM delivery lag before alerting. | Must be > 0. |
| `audit.pgaudit.enabled` | bool | `false` | Enable pgaudit for regulated tenants. Required when `complianceProfile` is `hipaa` or `fedramp`. | -- |
| `audit.pgaudit.sinkEndpoint` | string | -- | pgaudit log forwarding endpoint. Required when `pgaudit.enabled: true`. | Valid URL when enabled. |
| `audit.grantCheckInterval` | duration | `5m` | Interval for periodic audit table grant checks. | Valid duration. |
| `audit.hardFailOnDrift` | bool | `false` | Initiate graceful gateway shutdown on audit grant drift. | -- |

### OCSF wire format

Lenny's audit events leave the Postgres hot tier as OCSF v1.1.0 records. Wrapping in a CloudEvents envelope is applied only when the audit stream crosses the EventBus. The hash chain (`prev_hash`) is computed over the canonical pre-OCSF tuple; see `spec/11_policy-and-controls.md` §11.7.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `audit.ocsf.version` | string | `1.1.0` | OCSF schema version emitted by the audit translator. | Must match a supported OCSF release. |
| `audit.ocsf.productName` | string | `lenny` | Value for `metadata.product.name` in every OCSF record. | Non-empty. |
| `audit.ocsf.productVendorName` | string | Required | Value for `metadata.product.vendor_name` (typically the deploying organization). | Non-empty. |
| `audit.ocsf.includeRawRequest` | bool | `false` | Include the original gateway request body in `enrichments[]`. Raises PII/size concerns; enable only for regulated tenants with explicit sign-off. | -- |

---

## Capacity planning configuration

Workload profile assumptions used by scaling formulas. Operators must update these values before relying on formula-derived sizing.

| Field | Type | Default | Unit | Description |
|:------|:-----|:--------|:-----|:------------|
| `capacityPlanning.avgSessionDurationSeconds` | int | 333 | seconds | Average session duration. Drives warm pool claim rate (Little's Law). |
| `capacityPlanning.delegationParticipationRate` | float | 0.05 | fraction | Fraction of sessions performing at least one delegation. |
| `capacityPlanning.avgDelegationsPerDelegatingSession` | int | 10 | integer | Average child delegations per delegating session. |
| `capacityPlanning.avgChildSessionSeconds` | int | 60 | seconds | Average child delegation session duration. |
| `capacityPlanning.avgWorkspaceSizeMB` | int | 100 | MB | Average workspace size for checkpoint bandwidth estimates. |
| `capacityPlanning.sessionIdleFraction` | float | 0.30 | fraction | Fraction of active sessions that are idle (no active LLM call). |

---

## Billing configuration

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `billing.flushMaxPending` | int | 500 | Maximum in-memory billing events before back-pressure. |
| `billing.redisStreamMaxLen` | int | 50000 (Starter/Growth), 72000 (Scale) | Maximum Redis stream length per tenant. |
| `billing.streamTTLSeconds` | int | 3600 | TTL for billing events in Redis stream. |
| `billing.approvalBacklogAlertMinutes` | int | 60 | Minutes before billing correction backlog alert fires. |

---

## Memory Store configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `memory.maxMemoriesPerUser` | int | 10000 | Maximum number of memories stored per user. When the limit is reached, oldest memories are evicted on new writes. | Must be > 0. |
| `memory.retentionDays` | int | -- | Auto-delete memories older than this many days. When unset, memories are retained indefinitely (subject to `maxMemoriesPerUser`). | Must be > 0 when set. |

---

## Delegation configuration

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `delegation.maxDepth` | int | 10 | Maximum delegation tree depth. Delegations that would exceed this depth are rejected with `BUDGET_EXHAUSTED`. | Must be > 0. |
| `delegation.maxChildrenTotal` | int | 100 | Maximum total children across the entire delegation tree. | Must be > 0. |
| `delegation.maxParallelChildren` | int | 10 | Maximum concurrent children per parent session. | Must be > 0. |
| `delegation.budgetKeyTTLSeconds` | int | 691200 | Redis TTL on a delegation tree's budget keys. The budget reservation script sets it on every budget key it creates, including a per-parent key that a later reservation creates, and the budget return script keeps the remaining TTL of every key it writes. The gateway re-arms it when the root session enters or leaves `suspended`, or leaves `awaiting_client_action` for `resume_pending`. When a root spends longer than the TTL outside `suspended` since the last re-arm, its tree's next `delegate_task` reservation detects `BUDGET_KEYS_EXPIRED`, fails with `INVALID_STATE_TRANSITION`, and the root fails with `BUDGET_KEYS_EXPIRED`. Default 8 days. | Must exceed `gateway.maxSuspendedSessionSeconds`. |
| `delegation.maxTreeMemoryBytes` | int | 2097152 | Memory limit (bytes) for delegation tree metadata tracked on the gateway. Prevents runaway trees from consuming excessive coordinator memory. Default: 2 MiB. | Must be > 0. |
| `gateway.cycleDetection.mode` | string | `enforce` | Outer gate for runtime-identity cycle detection. `enforce`: the §8.2 three-layer self-recursion AND gate decides admission. `warn`: every self-recursive hop is admitted; `delegation.cycle_warning` is audited and `lenny_delegation_would_have_blocked_total{mode="warn"}` is incremented. `permissive`: no check runs (development only; raises the standing `CycleDetectionModeUnsafe` warning alert). | One of `enforce`, `warn`, `permissive`. |
| `gateway.allowSelfRecursion` | string | `yes` | Layer 1 of the §8.2 three-layer AND gate (master platform gate). `no` rejects every self-recursive hop regardless of `Runtime.spec.allowSelfRecursion` or `DelegationPolicy.allowSelfRecursion`. Only consulted when `gateway.cycleDetection.mode: enforce`. Transitions emit a `gateway.allow_self_recursion_changed` audit event; `no → yes` requires Helm `--set gateway.cycleDetection.justification=<text>`. | One of `yes`, `no`. |
| `gateway.cycleDetection.justification` | string | -- | Free-text justification, server-required when `gateway.cycleDetection.mode` is set to `warn` or `permissive`, or when `gateway.allowSelfRecursion` is flipped to `yes` from `no`. Recorded in the corresponding audit event. | Non-empty when required; otherwise the chart fails to render with `CYCLE_DETECTION_MODE_JUSTIFICATION_REQUIRED`. |
| `gateway.delegation.defaultMaxDepth` | int | 10 | Helm fallback for the effective delegation lease `maxDepth` when no narrower value is set on the lease, the resolved `delegationPresets` entry, the runtime's `defaultPoolConfig`, or the `DelegationPolicy`. Always enforced regardless of `gateway.cycleDetection.mode` (cycle-detection mode controls runtime-identity cycle gating, not depth). Transitions emit `gateway.default_max_depth_changed`. | Must be > 0. |

---

## Score storage configuration

Lenny is not an eval platform. The settings below apply only to the basic `/eval` score storage endpoint.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `eval.maxEvalsPerSession` | int | 10000 | Maximum score records stored per session via `/eval`. Exceeding this limit returns `EVAL_QUOTA_EXCEEDED`. | Must be > 0. Max: 100000. |

---

## Experiment targeting (OpenFeature / OFREP)

Lenny routes external variant-assignment lookups through the OpenFeature Go SDK and the OFREP HTTP provider. Percentage-mode is the basic built-in assigner and does not require an OpenFeature provider; for anything beyond simple rollouts, configure an external experimentation platform (LaunchDarkly, Statsig, Unleash) via the settings below.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `experimentTargeting.provider` | string | `percentage` | Provider mode. Built-in: `percentage`. External: `ofrep`, `launchdarkly`, `statsig`, `unleash`, `flagd`, `goff`. | One of the listed values. |
| `experimentTargeting.ofrep.endpoint` | string | -- | OFREP provider endpoint. Required when `provider: ofrep`. | Valid URL when required. |
| `experimentTargeting.ofrep.headers` | map[string]string | `{}` | Additional HTTP headers sent on every OFREP request (e.g., auth tokens). | -- |
| `experimentTargeting.ofrep.timeoutMs` | int | 250 | Per-evaluation request timeout. OFREP is on the session-creation hot path; keep this tight. | Must be > 0. |
| `experimentTargeting.ofrep.cacheTTLSeconds` | int | 30 | Local cache TTL for provider responses, per `(flagKey, evaluationContextHash)`. | Must be >= 0. |

---

## Lenny-ops service configuration

`lenny-ops` is the operability control plane that exposes AI-agent-driven diagnostic and remediation endpoints. Deployed as a separate Deployment alongside the gateway.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `lennyOps.enabled` | bool | `true` | Deploy the `lenny-ops` service. When disabled, operability endpoints under `/v1/ops/*` return `503`. | -- |
| `lennyOps.replicas` | int | 2 | Replica count. `lenny-ops` is stateless; scale for availability, not throughput. | Must be > 0. |
| `lennyOps.image` | string | `lenny/lenny-ops:<lenny-version>` | Container image. Pinned to the main Lenny release. | Valid image reference. |
| `lennyOps.remediationLocks.defaultTTLSeconds` | int | 900 | Default TTL for remediation locks (scaling changes, cordon, pod quarantine). Prevents locks from surviving a crashed operator agent. | Must be > 0. |
| `lennyOps.remediationLocks.maxTTLSeconds` | int | 3600 | Absolute ceiling for remediation-lock TTL. | Must be >= `defaultTTLSeconds`. |
| `lennyOps.scopes.requireExplicit` | bool | `true` | Require scoped tokens (minted via `/v1/oauth/token`) rather than tenant-level OIDC tokens for write operations. | -- |

---

## Web Playground configuration

The web playground is an optional browser-based UI for testing runtimes. It is gated behind `playground.enabled` and is `false` by default. See [Web Playground](../operator-guide/web-playground.md) for protocol details.

| Field | Type | Default | Description | Validation |
|:------|:-----|:--------|:------------|:-----------|
| `playground.enabled` | bool | `false` | When `false`, `/playground/*` returns `404` and the asset bundle is unmounted. | -- |
| `playground.authMode` | string | `oidc` | Authentication mode for the playground UI. One of `oidc` (redirect to OIDC provider), `apiKey` (user pastes a standard gateway bearer token), or `dev` (no auth; dev-mode only). | One of `oidc`, `apiKey`, `dev`. |
| `playground.devTenantId` | string | `default` | Tenant bound to the `tenant_id` claim of the dev-mode playground JWT when `authMode=dev`. Format-gated at startup; tenant existence is Ready-gated per-request, returning a transient `503 LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED` while `lenny-bootstrap` is still running. | Must match `^[a-zA-Z0-9_-]{1,128}$`. |
| `playground.allowedRuntimes` | string[] | `["*"]` | Glob list of runtime IDs visible in the playground runtime picker. | Valid glob patterns. |
| `playground.maxSessionMinutes` | int | 30 | Hard cap on a playground-initiated session's active time. The cap counts active time as `maxSessionAgeSeconds` does: it pauses while the session is `suspended` and resumes when the session returns to `running`. | Must be > 0. |
| `playground.maxIdleTimeSeconds` | int | 300 | Hard override of the runtime's `maxClientIdleSeconds` for playground-initiated sessions. The effective bound is `min(runtime.maxClientIdleSeconds, playground.maxIdleTimeSeconds)`. When it elapses, the gateway idle-suspends the session and releases its pod, or expires a session that cannot be idle-suspended. | `60 <= v <= runtime.maxClientIdleSeconds`. |
| `playground.oidcSessionTtlSeconds` | int | 3600 | Lifetime of the server-side playground session record and the `lenny_playground_session` cookie. | Must be > 0. |
| `auth.capabilityTokenTtlSeconds` | int | 900 | Default lifetime, in seconds, of every Lenny-issued JWT whose holder obtains a new token before expiry by requesting one: the MCP bearer tokens minted by `POST /v1/playground/token`, and the JWTs `POST /v1/oauth/token` issues from a request without `expires_in`. A token's expiry is fixed at mint and never extended. The gateway and the Token Service refuse to start outside the bounds. | `120 <= ttl <= 3600`. |
| `playground.sessionLabels` | map[string]string | `{origin: "playground"}` | Labels applied to playground sessions for audit and accounting. | -- |
| `playground.acknowledgeApiKeyMode` | bool | `false` | Set `true` to acknowledge the `apiKey`-mode paste-form phishing surface. When `playground.enabled=true`, `playground.authMode=apiKey`, and `global.devMode=false`, `lenny-preflight` emits a non-blocking `WARNING` unless this value is `true`. Acknowledgement is install-time only; the gateway does not gate startup on it. | -- |

---

## Feature flags

Feature-gated Helm values control which admission webhooks and subsystem templates are rendered. These are tied to the build-sequence phases: `false` omits the webhook/subsystem from the render AND excludes it from the `lenny-preflight` expected-set enumeration. Flipping a flag from `true` to `false` after a phase has been reached is an invalid downgrade.

| Field | Type | Default | Description | Gates | First-deploy phase |
|:------|:-----|:--------|:------------|:------|:-------------------|
| `features.llmProxy` | bool | `false` | Enable the gateway's LLM routing subsystem (direct-mode isolation). | `lenny-direct-mode-isolation` admission webhook | Phase 5.8 |
| `features.drainReadiness` | bool | `false` | Enable pre-drain MinIO health check before pod eviction. | `lenny-drain-readiness` admission webhook | Phase 8 |
| `features.compliance` | bool | `false` | Enable data residency and T4 node isolation validators for regulated-tenant workloads. | `lenny-data-residency-validator`, `lenny-t4-node-isolation` admission webhooks | Phase 13 |

Five webhooks are unconditionally rendered and always expected regardless of flag state: `lenny-label-immutability`, `lenny-podclaim-guard`, `lenny-pool-config-validator`, the `lenny-crd-conversion` conversion webhook, and `lenny-ephemeral-container-cred-guard`. These form the Phase 3.5 baseline per [§17.2](../../spec/17_deployment-topology.md#172-namespace-layout).

<!-- The rows of the region below are generated from the specification's catalogs by `go run ./scripts/specshift defs generate`. Edit the definition blocks in the specification to change them. -->
<!-- generated:reference-settings -->

<!-- /generated:reference-settings -->

---

## Capacity sizing

| Parameter | Starter | Growth | Scale | Platform |
|:----------|:--------|:-------|:------|:---------|
| Max concurrent sessions | 100 | 1,000 | 10,000 | 100,000 |
| Session creation rate (sustained) | 5/s | 30/s | 200/s | 2,000/s |
| Gateway RPS (all endpoints) | 500 | 5,000 | 50,000 | 500,000 |
| Delegation fan-out (concurrent) | 10 | 100 | 500 | 5,000 |
| Active tenants | 5 | 50 | 500 | 5,000 |
| LLM proxy concurrent streams | 50 | 500 | 5,000 | 50,000 |
| `maxSessionsPerReplica` | 50 | 200 | 400 | 400 |

Starter through Scale sizes are achievable with horizontal scaling of the standard platform components. Platform size requires swapping scaling extension interfaces (PostgresPodRegistry, multi-shard StoreRouter, durable EventBus).
