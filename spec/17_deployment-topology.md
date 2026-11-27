## 17. Deployment Topology

### 17.1 Kubernetes Resources

| Component               | K8s Resource                              | Notes                                                                                                                                                      |
| ----------------------- | ----------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Gateway                 | Deployment + Service + Ingress            | HPA, multi-zone, topology spread. **PodDisruptionBudget**: `maxUnavailable: 1` at **every tier** (hard ceiling of one concurrent voluntary eviction regardless of replica count). **Rolling update strategy**: `maxUnavailable: 1, maxSurge: 25%`. Rationale: the gateway preStop hook ([§10.1](10_gateway-internals.md#101-horizontal-scaling) preStop stage 2 and the CheckpointBarrier fan-out) fans out CheckpointBarrier to up to 400 pods per replica. **The PDB and the rolling-update strategy govern independent disruption axes** — the rolling-update strategy bounds Deployment-initiated rollouts (image bumps, spec changes), while the PDB bounds every other voluntary disruption (`kubectl drain`, cluster-autoscaler node consolidation, preemption). With the Kubernetes default `maxUnavailable: 25%` at Tier 3 (~20 replicas), up to 5 replicas drain concurrently during a rollout = up to 2,000 simultaneous MinIO checkpoint uploads; with a replica-proportional PDB (e.g., `minAvailable: ceil(replicas/2)`), up to 10 replicas may evict concurrently during a multi-node drain = up to 4,000 simultaneous uploads. Both cases exceed the [§10.1](10_gateway-internals.md#101-horizontal-scaling) per-replica 400-pod budget and the [§17.8.2](#1782-capacity-tier-reference) MinIO throughput budget. The flat `maxUnavailable: 1` on both the PDB and the rolling-update strategy caps the fan-out to one replica's 400-pod quota at a time across both axes, and — being a constant integer — side-steps two YAML-expressibility and tier-sizing pitfalls: (a) a formula like `ceil(replicas/2)` is not valid PDB syntax (PDB accepts only integers or percentages), and (b) `minAvailable: 2` at Tier 1 (`minReplicas: 2`) would leave zero disruption budget and block every node drain indefinitely. **Scale-down consequence.** Because HPA-driven evictions are voluntary disruptions, the same PDB also governs scale-down throughput: the effective scale-down rate is bounded at one pod per `pod_termination_seconds` (≈ 60–120s including the preStop tiered cap and connection drain), not by the HPA `scaleDown` policy. The HPA policy at every tier is therefore pinned to `1 pod / 60s` so Kubernetes does not attempt evictions the PDB cannot satisfy (see [§17.8.2](#1782-capacity-tier-reference) "Scale-down rate is PDB-bound"); the trade-off — slower trough recovery in exchange for bounded checkpoint fan-out — is an explicit availability-over-elasticity choice, observable via `lenny_pdb_blocked_evictions_total` ([§16.1](16_observability.md#161-metrics)). **Node-drain consequence.** The same PDB also serializes evictions during `kubectl drain` of any node hosting more than one gateway pod (worst-case single-node drain time = `pods_on_node × terminationGracePeriodSeconds`); operators draining Tier 3 nodes must size drain-tool timeouts accordingly and SHOULD apply a hostname-level `podAntiAffinity` rule to cap co-location at one pod per node — see [§17.8.2](#1782-capacity-tier-reference) "Tier 3 node-drain expectations". Single-container pod — the LLM Proxy subsystem and its native Go translator run inside the gateway binary ([§4.9](04_system-components.md#49-credential-leasing-service) Native translator). No sidecar, no separate container, no intra-pod loopback listener. |
| Token Service | Deployment + Service + PDB                | 2+ replicas, stateless; separate SA with KMS access; PDB `minAvailable: 1`                                                                                 |
| Warm Pool Controller    | Deployment (2+ replicas, leader election) | Manages pod lifecycle via `PoolManager` interface (default implementation: `kubernetes-sigs/agent-sandbox` CRDs)                                           |
| PoolScalingController   | Deployment (2+ replicas, leader election) | Reconciles pool config from Postgres into CRDs; manages scaling intelligence                                                                               |
| Agent Pods              | Pods owned by `AgentPod` CRD               | RuntimeClass per pool; preStop checkpoint hook for active pods; optional PDB per pool on warm (idle) pods holding a warm floor of `minWarm - 1` during voluntary disruption (no PDB below `minWarm` 2) |
| Postgres                | StatefulSet or managed service            | HA: primary + sync replica; connection pooling required (PgBouncer for self-managed, provider proxy for cloud-managed — see [Section 17.9](#179-deployment-answer-files))                  |
| Redis                   | StatefulSet or managed service            | HA: Sentinel (3 nodes) for self-managed, managed cache service for cloud — see [Section 17.9](#179-deployment-answer-files); TLS + AUTH required                                           |
| MinIO                   | StatefulSet or managed service            | Artifact/checkpoint storage; S3/GCS/Azure Blob for cloud-managed — see [Section 17.9](#179-deployment-answer-files)                                                                        |
| `lenny-ops`             | Deployment + Service + Ingress + PDB      | **Mandatory in every tier.** 1–2 replicas with K8s Lease leader election (`lenny-ops-leader`); leader handles webhook delivery and backup scheduling; followers serve read traffic. Runs the operability control plane ([§25.4](25_agent-operability.md#254-the-lenny-ops-service)). PDB `minAvailable: 1`. |
| `lenny-gateway-pods`    | Headless Service (`clusterIP: None`)      | Per-replica DNS so `lenny-ops` can fan out health/recommendation/event queries to every gateway replica individually ([§25.3](25_agent-operability.md#253-gateway-side-ops-endpoints)).                                                                         |
| `lenny-backup` Jobs     | K8s Jobs (created on-demand by `lenny-ops`) | Transient Jobs using the `lenny-backup` image for Postgres/MinIO backup, restore, and verification ([§25.11](25_agent-operability.md#2511-backup-and-restore-api)). Scheduled via `ops_backup_schedule`; ServiceAccount `lenny-backup-sa` (distinct from `lenny-ops-sa`). |
| NetworkPolicies         | `lenny-ops-deny-all-ingress`, `lenny-ops-allow-ingress-from-ingress-controller`, `lenny-ops-egress`, `lenny-backup-job` | Rendered by the chart ([§25.4](25_agent-operability.md#254-the-lenny-ops-service)). Deny-all-ingress is the baseline; allow-from-ingress-controller references `ingress.controllerNamespace` + `ingress.controllerLabel`. Egress allows Postgres, Redis, MinIO, Prometheus, and the KMS endpoint when `kms.provider` is not `local`. |
| Admission / Lease       | Lease `lenny-ops-leader`                  | Created at runtime by the first `lenny-ops` pod on startup via the K8s Lease API; RBAC grants `lenny-ops-sa` permissions on `leases.coordination.k8s.io` in `{Release.Namespace}`.                                                                          |
| `ServiceMonitor` / `PodMonitor` / `PrometheusRule` (Prometheus Operator CRDs) or ConfigMap | Rendered by chart, gated by `monitoring.format` | One `ServiceMonitor` covers gateway/controller/token-service; one `PodMonitor` covers `lenny-ops`; one `PrometheusRule` emits the bundled alert catalog from `pkg/alerting/rules` ([§16.9](16_observability.md#169-prometheus-scrape-targets-and-crds), [§25.13](25_agent-operability.md#2513-bundled-alerting-rules)). Values: `prometheusrule`, `configmap`, `both`. Falls back to `configmap` when the operator CRDs are absent. |
| Secrets (chart-rendered) | `lenny-backup-postgres`, `lenny-backup-minio`; optionally `lenny-ops-tls` when `ops.tls.internalEnabled: true` | Backup connection strings (narrowly-scoped DB role; bucket-scoped access key). When cert-manager is present, a `Certificate` object renders the TLS secret automatically. |

### 17.2 Namespace Layout

```
lenny-system/         # Gateway, token service, controller, lenny-ops, stores
lenny-credentials/    # Credential Secrets only (credentials.namespace); no pods
lenny-agents/         # Agent pods (gVisor/runc isolation boundary)
lenny-agents-kata/    # Kata pods (separate node pool with dedicated hardware)
```

**Credentials namespace.** The credentials namespace holds credential Secrets and nothing else, and no pod runs in it ([Section 4.9](04_system-components.md#49-credential-leasing-service) **Credentials namespace.**).

**Operability-vs-agent boundary.** `lenny-ops` ([§25.4](25_agent-operability.md#254-the-lenny-ops-service)) lives in `{Release.Namespace}` (default `lenny-system`) alongside the rest of the control plane, never in the agent namespaces. Agent pods are tenant-supplied code and must not reach the operational control plane — the `lenny-ops-deny-all-ingress` NetworkPolicy and per-namespace egress defaults enforce this. Runbook examples that reference `kubectl get agentpods -n lenny-agents` ([§25.7](25_agent-operability.md#257-operational-runbooks)) inspect the agent namespace from the operability surface; they do not execute inside it.

**Pod Security Standards:** The `lenny-agents` and `lenny-agents-kata` namespaces use a **split enforcement model** based on RuntimeClass:

- **runc (`standard`) pods:** Full Restricted PSS compliance is **enforced** via RuntimeClass-aware admission policies (OPA/Gatekeeper or Kyverno). The `seccompType: RuntimeDefault` requirement is meaningful for runc (the host kernel seccomp filter is active), and all controller-generated runc pods already satisfy Restricted PSS constraints (non-root, all caps dropped, read-only rootfs). The admission policy rejects any runc pod that does not meet Restricted PSS, ensuring non-compliant pods fail at admission rather than silently running with weaker security.
- **gVisor and Kata pods:** The admission policies apply **relaxed, RuntimeClass-specific** constraints. Restricted PSS `enforce` is unsuitable because its `seccompType: RuntimeDefault` requirement is a no-op under gVisor (gVisor intercepts syscalls in userspace, making the host seccomp profile meaningless) and conflicts with some Kata device plugins that require relaxed `allowPrivilegeEscalation` constraints. With namespace-level PSS `enforce`, non-compliant pods are silently rejected by the API server, which would cause warm pool deadlock: the controller observes a missing pod, recreates it, and the replacement is rejected again in a tight loop. Instead, gVisor pods skip the seccomp profile check while still requiring non-root, all-caps-dropped, and read-only rootfs (the controls listed in [Section 13.1](13_security-model.md#131-pod-security)). Kata pods permit the specific privilege escalation paths needed by their device plugins but enforce all other Restricted constraints.

This approach preserves the same security properties (non-root UID, all capabilities dropped, read-only root filesystem, gateway-mediated file delivery) via admission policy controllers rather than the built-in PSS enforce mode, while applying the strictest possible constraints per RuntimeClass.

**Admission policy manifests** (OPA/Gatekeeper ConstraintTemplates or Kyverno ClusterPolicies, plus Lenny-authored `ValidatingAdmissionWebhook` resources) are included in the Helm chart under `templates/admission-policies/` and deployed as part of the chart install. This directory is the canonical enumeration for every admission gate shipped by Lenny; Helm-chart authors must cross-check this list against the rendered manifests. The full set of policies and webhooks rendered under `templates/admission-policies/` is:

1. **Full Restricted PSS enforcement for runc pods** (OPA/Gatekeeper ConstraintTemplate or Kyverno ClusterPolicy).
2. **RuntimeClass-specific relaxed enforcement for gVisor and Kata pods** (see the split-enforcement rationale above).
3. **Host-sharing validation policy** that rejects pods in agent namespaces with any of `shareProcessNamespace: true`, `hostPID: true`, `hostNetwork: true`, or `hostIPC: true` (see [Section 13.1](13_security-model.md#131-pod-security)). Rejections carry the rejection label `POD_SPEC_HOST_SHARING_FORBIDDEN` (see **Rejection labels.** below).
4. **Label-based namespace targeting** via `.Values.agentNamespaces` (ensures the above policies scope to Lenny-managed agent namespaces only).
5. **`lenny-label-immutability`** `ValidatingAdmissionWebhook` — enforces immutability of the `lenny.dev/managed: "true"`, `lenny.dev/delivery-mode`, `lenny.dev/egress-profile`, and `lenny.dev/runtime-process` labels on agent pods, plus the `lenny.dev/tenant-id` transition rules (see NET-003 in [Section 13.2](13_security-model.md#132-network-isolation) and [Section 5.2](05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes)).
6. **`lenny-direct-mode-isolation`** `ValidatingAdmissionWebhook` — rejects pools/pods whose configuration combines either (a) `deliveryMode: direct` with `isolationProfile: standard`, or (b) `deliveryMode: proxy` with `spiffeBinding: disabled`, when `tenancy.mode: multi` is set (see [Section 6.2](06_warm-pod-model.md#62-pod-state-machine), [Section 13.2](13_security-model.md#132-network-isolation), and [Section 4.9](04_system-components.md#49-credential-leasing-service) SPIFFE-binding deployment note).
7. **`lenny-podclaim-guard`** `ValidatingAdmissionWebhook` — per-pod claim uniqueness at `PodClaim` `CREATE` (double-claim prevention); it admits `PATCH` and `PUT` without inspection (see [Section 4.6.1](04_system-components.md#461-warm-pool-controller-pod-lifecycle)).
8. **`lenny-data-residency-validator`** `ValidatingAdmissionWebhook` — enforces `dataResidencyRegion` constraints on tenant-scoped CRDs (see [Section 12.8](12_storage-architecture.md#128-compliance-interfaces)).
9. **`lenny-pool-config-validator`** `ValidatingAdmissionWebhook` — applies the semantic budget rules ([§10.1](10_gateway-internals.md#101-horizontal-scaling) agent-pod grace floor and BarrierAck floor) to every `PodSet.spec` write and additionally applies the `userInfo`-based authorization-denial rule to manual writes (see [Section 4.6.3](04_system-components.md#463-crd-field-ownership-and-write-boundaries)).
10. **`lenny-t4-node-isolation`** `ValidatingAdmissionWebhook` — enforces T4 dedicated-node placement (see [Section 6.4](06_warm-pod-model.md#64-pod-filesystem-layout)).
11. **`lenny-drain-readiness`** `ValidatingAdmissionWebhook` — pre-drain MinIO health check before pod eviction (see [Section 12.5](12_storage-architecture.md#125-artifact-store) and NET-037 in [Section 13.2](13_security-model.md#132-network-isolation)).
12. **`lenny-crd-conversion`** CRD conversion webhook — rendered from the same template directory (`templates/admission-policies/conversion-webhook.yaml`) and co-managed with the admission webhooks for lifecycle purposes; see [Section 15](15_external-api-surface.md) and [Section 10.5](10_gateway-internals.md#105-upgrade-and-rollback-strategy) for the upgrade procedure. Unlike the `Validating` webhooks above, this is a `CustomResourceDefinition.spec.conversion.webhook` endpoint, but it shares the same HA and preflight requirements.
13. **`lenny-ephemeral-container-cred-guard`** `ValidatingAdmissionWebhook` — scoped to the `pods/ephemeralcontainers` subresource in every agent namespace (matched via `.Values.agentNamespaces`). Rejects any ephemeral-container request on any of **four** conditions: (i) the ephemeral container's `securityContext.runAsUser` equals the target pod's adapter UID or agent UID, (ii) `securityContext.runAsGroup` or `securityContext.supplementalGroups` includes the `lenny-cred-readers` GID, (iii) any of `runAsUser`, `runAsGroup`, or `supplementalGroups` is absent on the ephemeral container's `securityContext` (absent values would inherit pod-level defaults, including the fsGroup that grants `/run/lenny/slots/{sessionId}/credentials.json` read access), or (iv) the ephemeral container's `volumeMounts` reference the pod-level credential tmpfs volume by name, or any entry has a `mountPath` equal to `/run/lenny` or beginning with the prefix `/run/lenny/`. Condition (iv) closes the fsGroup-inheritance side-channel that conditions (i)–(iii) cannot close on their own (see [Section 13.1](13_security-model.md#131-pod-security) for the full four-condition rationale). Rejections carry the rejection label `EPHEMERAL_CONTAINER_CRED_UID_FORBIDDEN` (see **Rejection labels.** below). Closes the ephemeral-container credential-boundary bypass noted in [Section 13.1](13_security-model.md#131-pod-security).

**Rejection labels.** The admission gates that validate the spec of an agent pod, or of an ephemeral container added to one, are the policies of items 1 to 3, `lenny-t4-node-isolation` (item 10), `lenny-ephemeral-container-cred-guard` (item 13), and the `lenny-pod-security`, `lenny-cosign-verify`, and `lenny-registry-digest` webhooks, which this list does not enumerate. When one of these gates names the violated rule with an uppercase rejection label, such as `POD_SPEC_HOST_SHARING_FORBIDDEN` or `EPHEMERAL_CONTAINER_CRED_UID_FORBIDDEN`, the label is a reason inside the gate's Kubernetes admission denial message. The denial returns to the Kubernetes API client that submitted the pod or ephemeral-container request, such as the warm pool controller or an operator running `kubectl debug`. No Lenny REST, MCP, or admin API response carries one of these labels, so these labels are absent from the error code catalog in [Section 15.1](15_external-api-surface.md#151-rest-api) and have no error category or HTTP status of their own. Logs and `lenny-preflight` findings match on the label.

**High-availability requirement applies to every entry above.** The `replicas: 2` + `podDisruptionBudget.minAvailable: 1` HA requirement stated in the "Admission webhook failure mode" paragraph below applies uniformly to **every** webhook and CRD conversion webhook enumerated in this list — not only to the RuntimeClass-aware admission policy webhook. The Helm chart configures `replicas: 2` and `podDisruptionBudget.minAvailable: 1` on the Deployment backing each webhook Service (`lenny-label-immutability`, `lenny-direct-mode-isolation`, `lenny-podclaim-guard`, `lenny-data-residency-validator`, `lenny-pool-config-validator`, `lenny-t4-node-isolation`, `lenny-drain-readiness`, `lenny-crd-conversion`, `lenny-ephemeral-container-cred-guard`). Every one of these Deployments carries the `lenny.dev/component: admission-webhook` pod label so that the single `podSelector` in the `lenny-system` admission-webhook NetworkPolicy row ([§13.2](13_security-model.md#132-network-isolation)) matches every webhook pod; the canonical-selector requirement in §13.2 (NET-047/NET-050) forbids per-webhook label variants on that canonical key, and the `lenny-preflight` Job fails the install if any of the enumerated Deployments' pods are missing the `lenny.dev/component: admission-webhook` label. **Additive per-webhook labels for egress-narrowing (NET-068).** In addition to the canonical label, the `lenny-drain-readiness` Deployment carries an additive per-webhook pod label `lenny.dev/webhook-name: drain-readiness` — applied only to that Deployment's pods — so that the §13.2 admission-webhook NetworkPolicy row can render a narrower sub-rule that grants Gateway internal-port egress (TCP `{{ .Values.gateway.internalPort }}`, default 8080) exclusively to the drain-readiness pods. Without this additive label, the shared canonical selector would grant that egress to every admission-webhook Deployment, violating least privilege (the `lenny-drain-readiness` and `lenny-podset-deletion-guard` Deployments carry a documented per-webhook egress label and a corresponding §13.2 gateway-egress sub-rule; the remaining webhooks are purely in-process validators with no legitimate need to reach the gateway's internal admin port). The additive label is permitted by Exception 2 of the NET-047/NET-050 canonical-selector invariant ([§13.2](13_security-model.md#132-network-isolation)) and MAY appear only in egress allow-lists paired with the canonical `lenny.dev/component: admission-webhook` key; it MUST NOT appear on the ingress side of any NetworkPolicy rule. Chart authors MUST NOT add per-webhook labels to any webhook other than `lenny-drain-readiness` and `lenny-podset-deletion-guard` (the two that now carry the additive label) unless a future egress-narrowing need is documented in §13.2 alongside a corresponding sub-rule; the `lenny-preflight` audit treats unreferenced additive labels as lint-level warnings. The `lenny-podset-deletion-guard` Deployment (the §10.5 runtime-upgrade safety webhook, deployed with the same `replicas: 2` and `podDisruptionBudget.minAvailable: 1` HA guarantee as the webhook Deployments above) carries the additive per-webhook label `lenny.dev/webhook-name: podset-deletion-guard`, applied only to that Deployment's pods, so that the §13.2 admission-webhook NetworkPolicy row can render a narrower sub-rule granting Gateway internal-port egress (TCP `{{ .Values.gateway.internalPort }}`, default 8080) exclusively to the deletion-guard pods for its `GET /internal/runtime-upgrade/active` runtime-upgrade probe. Without this additive label, the shared canonical selector would grant that egress to every admission-webhook Deployment, violating least privilege. Like `lenny-pod-security` and `lenny-tenant-label-immutability`, the deletion-guard is a baseline fail-closed webhook that is not enumerated in the numbered admission-policies catalogue above and has no dedicated per-webhook §16.5 alert; it is not covered by the `AdmissionWebhookUnavailable` alert, whose `up{job="lenny-admission-policy-webhook"}` expression is scoped to the RuntimeClass-aware policy webhook. The additive label is permitted by Exception 2 of the NET-047/NET-050 canonical-selector invariant ([§13.2](13_security-model.md#132-network-isolation)) and MAY appear only in egress allow-lists paired with the canonical `lenny.dev/component: admission-webhook` key. All fail-closed webhooks (`failurePolicy: Fail`) — which includes every webhook in the list above — must maintain the 99.9% availability SLO; an availability drop below this threshold triggers the per-webhook unavailability alerts enumerated in [Section 16.5](16_observability.md#165-alerting-rules-and-slos) (`PodClaimGuardUnavailable`, `DataResidencyWebhookUnavailable`, `PoolConfigValidatorUnavailable`, `LabelImmutabilityWebhookUnavailable`, `DirectModeIsolationWebhookUnavailable`, `T4NodeIsolationWebhookUnavailable`, `DrainReadinessWebhookUnavailable`, `CrdConversionWebhookUnavailable`, `EphemeralContainerCredGuardUnavailable`, and the common `AdmissionWebhookUnavailable`). Each of the nine webhook Deployments and the `lenny-crd-conversion` CRD conversion webhook has a 1:1 alert in this list, ensuring operators receive paging/warning signals on unavailability of any admission plane component.

**Preflight enumeration check (`lenny-preflight`).** The `lenny-preflight` Job ([§17.9](#179-deployment-answer-files) — `Checks performed`) enumerates the deployed `ValidatingWebhookConfiguration` and `CustomResourceDefinition.spec.conversion.webhook` resources in the target cluster and verifies that the expected set is present before allowing the install or upgrade to proceed. The check is **fail-closed**: any missing webhook causes the Job to fail with `"expected ValidatingWebhookConfiguration '<name>' not found; chart-rendered webhook is missing — re-render with the current chart or run 'helm template' and diff against the expected set"`. This prevents a Helm chart author from shipping an incomplete chart that silently omits one of the fail-closed webhooks whose absence would go undetected at runtime.

**Feature-gated chart inventory (single source of truth).** The expected set is **not** a hard-coded list of all nine webhooks; it is derived from the same Helm feature flags that gate the rendering of the webhook templates under `templates/admission-policies/`, so that "expected" and "rendered" are always in lockstep throughout the [§18](18_build-sequence.md) build sequence. The chart defines three feature-flag Helm values (with the defaults shown):

| Helm value                    | Default | Gates (`templates/admission-policies/`)                                 | First-deploy phase |
| ----------------------------- | ------- | ----------------------------------------------------------------------- | ------------------ |
| `features.llmProxy`           | `false` | `lenny-direct-mode-isolation` (item 6)                                  | Phase 5.8          |
| `features.drainReadiness`     | `false` | `lenny-drain-readiness` (item 11)                                       | Phase 8            |
| `features.compliance`         | `false` | `lenny-data-residency-validator` (item 8), `lenny-t4-node-isolation` (item 10) | Phase 13   |

The five remaining webhooks — `lenny-label-immutability` (item 5), `lenny-podclaim-guard` (item 7), `lenny-pool-config-validator` (item 9), the `lenny-crd-conversion` conversion webhook (item 12), and `lenny-ephemeral-container-cred-guard` (item 13) — are unconditionally rendered and always expected; they are the Phase 3.5 baseline that every subsequent phase builds on. The `lenny-preflight` Job reads the same three feature-flag Helm values (injected into the Job's ConfigMap at template time) and composes its expected set by union: baseline five ∪ `{lenny-direct-mode-isolation}` if `features.llmProxy` ∪ `{lenny-drain-readiness}` if `features.drainReadiness` ∪ `{lenny-data-residency-validator, lenny-t4-node-isolation}` if `features.compliance`. A flag that is `false` causes the corresponding webhook template to be **omitted** from the render AND causes the preflight expected set to **exclude** that webhook — so a Phase 3.5 install (all three flags `false`) expects exactly the five baseline entries (four validating webhooks plus the conversion webhook) and passes, while a Phase 13 install (all three flags `true`) expects all nine entries. Flipping a flag from `true` to `false` after a phase has been reached is an invalid downgrade (the [§16.5](16_observability.md#165-alerting-rules-and-slos) per-webhook unavailability alerts and associated runtime enforcement paths depend on the webhook's continued presence), and the downgrade prohibition is **actively enforced at four layers** — persisted phase-stamp ConfigMap, fail-closed chart render-time validation, `lenny-preflight` phase-stamp consistency check (`PREFLIGHT_PHASE_STAMP_MISMATCH`, the primary enforcement for GitOps deployers), and a runtime `AdmissionPlaneFeatureFlagDowngrade` Warning alert — per the "Feature-flag downgrade enforcement" sub-section below. This closes the narrative-without-enforcement gap where a `helm upgrade` with a reverted `values.yaml` would silently vanish a fail-closed admission webhook, producing an invisible admission-plane regression whose runtime `*Unavailable` alerts would also fall silent (because the `PrometheusRule` template is gated on the same flag that removed the webhook Deployment).

**High-availability contract applies to every rendered webhook.** The uniform HA contract stated above (`replicas: 2`, `podDisruptionBudget.minAvailable: 1`, `failurePolicy: Fail`, canonical `lenny.dev/component: admission-webhook` pod label) applies to every webhook that is rendered in the current phase — never more, never less. Per-webhook unavailability alerts fire only for webhooks whose feature flag is `true` (chart templating gates both the `ValidatingWebhookConfiguration` and the corresponding `PrometheusRule` on the same flag), so a pre-Phase-13 install does not produce spurious paging for webhooks that have not yet been deployed.

**Feature-flag downgrade enforcement (phase-stamp ConfigMap + render-time validation + preflight mismatch check + runtime alert).** The narrative prohibition above ("flipping a flag from `true` to `false` … is an invalid downgrade") is actively enforced by four cooperating layers; an operator attempting a downgrade hits the render-time fail-closed gate before the upgrade reaches the cluster, and any silent drift that bypasses the chart (e.g., out-of-band `kubectl delete` of a `ValidatingWebhookConfiguration`) is caught by the runtime alert. The four layers are:

1. **Persisted phase-stamp ConfigMap (`lenny-deployment-phase-stamp`).** The chart renders a namespace-scoped ConfigMap in `{Release.Namespace}` named `lenny-deployment-phase-stamp` with the following schema: one data key per feature flag (`features.llmProxy`, `features.drainReadiness`, `features.compliance`, plus any future flag added to the [Feature-gated chart inventory table above](#172-namespace-layout)); each value is a two-field object `{ "enabled": true, "enabledAt": "<RFC3339 timestamp>" }` serialized as JSON. **Write semantics are strictly append-only**: a chart render writes a new key only when the flag transitions `false → true`, and re-renders preserve the original `enabledAt` timestamp (`lookup` reads the existing value and passes it through); the chart MUST NOT overwrite or remove a key whose `enabled` is already `true`. Ownership is the Helm chart (labeled `helm.sh/release-name` + `helm.sh/release-namespace`), not a controller — no component mutates the ConfigMap at runtime. The ConfigMap is rendered at `helm.sh/hook-weight: "-20"` (earlier than `lenny-preflight` at `-10`) so it exists before the preflight Job runs. RBAC on the ConfigMap is read-only for `lenny-preflight-sa` and `lenny-ops-sa`; no `update` / `patch` / `delete` verbs are granted to any Lenny component (operators with cluster-admin can still `kubectl delete configmap lenny-deployment-phase-stamp` to perform the explicit, audited reset described below).

2. **Fail-closed chart render-time validation (`helm install` / `helm upgrade` only).** On every `helm install` and `helm upgrade`, a pre-render template function reads the existing phase-stamp ConfigMap via Helm's `lookup "v1" "ConfigMap" .Release.Namespace "lenny-deployment-phase-stamp"` primitive and fails the render with the error code `PHASE_STAMP_FEATURE_FLAG_DOWNGRADE` if any feature flag that is recorded in the phase-stamp with `enabled: true` is being rendered as `false` in the incoming values. **Scope limitation:** per Helm's documented semantics, `lookup` returns an empty map under `helm template` (including `helm template --dry-run`) because those commands do not connect to a live cluster; the render-time guard is therefore effective only during `helm install` and `helm upgrade`. **GitOps deployers** (ArgoCD with Helm-based rendering, Flux Helm Controller using `helm template`, or any pipeline that uses `helm template` to produce manifests for Server-Side Apply) MUST rely on the `lenny-preflight` Job's `Phase-stamp consistency` check (§17.9 row `PREFLIGHT_PHASE_STAMP_MISMATCH`) as the fail-closed pre-Sync gate — this check runs against the live cluster and is the effective enforcement layer when the render path is `helm template`. Operators running GitOps SHOULD invoke `lenny-ctl preflight --config <values.yaml>` (the CLI equivalent of the preflight Job, see §17.9 "CLI equivalent") as a pre-Sync hook in ArgoCD/Flux so the downgrade is rejected before the Sync operation begins. The fail-closed message format is: `"PHASE_STAMP_FEATURE_FLAG_DOWNGRADE: feature flag '<flag>' was enabled at <enabledAt> per lenny-deployment-phase-stamp but is being rendered as false; admission-plane feature-flag downgrade is prohibited. To proceed with an explicit, audited downgrade, set --set acceptFeatureFlagDowngrade.<flag>=true, which emits `deployment.feature_flag_downgrade_acknowledged` audit event (catalogued in [§16.7](16_observability.md#167-section-25-audit-events)) and retains the phase-stamp entry — the accompanying webhook will stop rendering but the phase-stamp will still flag the posture as degraded for the runtime alert."`. The `acceptFeatureFlagDowngrade.<flag>=true` override is the sole authorized path and requires an operator to explicitly acknowledge the degraded admission-plane posture; the override does NOT clear the phase-stamp entry (so the runtime alert continues to fire until the operator either re-flips the flag to `true` or issues `kubectl delete configmap lenny-deployment-phase-stamp` and re-installs the chart, matching the `POST /v1/admin/tenants/{id}/compliance-profile/decommission` pattern in [§11.7](11_policy-and-controls.md#117-audit-logging)). The `lookup` returns an empty result on the initial `helm install` (before the ConfigMap exists), in which case the render proceeds and the ConfigMap is rendered for the first time with the install's initial `true`-flagged set. An integration test (`tests/integration/phase_stamp_downgrade_test.go`) parameterises every `(from, to)` flag combination and asserts that (a) `true → false` without the override fails the render **under `helm install` / `helm upgrade`**, (b) `true → false` with the override succeeds and emits the audit event, (c) `false → true` re-renders correctly with a preserved or newly-written `enabledAt`, and (d) `true → true` preserves the original `enabledAt`. A companion test asserts that under `helm template` the `lookup` returns empty and the render-time guard does NOT fail, verifying that the preflight Job's `PREFLIGHT_PHASE_STAMP_MISMATCH` check is the sole enforcement in the GitOps code path.

3. **`lenny-preflight` mismatch check (primary enforcement for GitOps; also catches out-of-band mutation between phase-stamp and Helm render).** The `lenny-preflight` Job gains a new `Phase-stamp consistency` check that compares the feature-flag values in the Job's ConfigMap (injected from `.Values.features.*` at template time) against the current `lenny-deployment-phase-stamp` ConfigMap: for every flag with `enabled: true` recorded in the phase-stamp, the preflight Job's flag value MUST also be `true`, unless the operator has set `acceptFeatureFlagDowngrade.<flag>: true` (same value as used by the chart render-time override above). On mismatch, the Job fails with `PREFLIGHT_PHASE_STAMP_MISMATCH: flag '<flag>' is recorded as enabled in lenny-deployment-phase-stamp but the incoming values render it as disabled without acceptFeatureFlagDowngrade.<flag>=true`. This check is the **sole fail-closed enforcement** in the GitOps deployment path (where `helm template` is the rendering primitive and the layer-2 render-time `lookup` guard is a no-op per its scope limitation above); in the `helm install` / `helm upgrade` code path it additionally catches (a) the narrow race window where the phase-stamp ConfigMap was deleted between render and apply, and (b) out-of-band mutations (e.g., `kubectl delete configmap lenny-deployment-phase-stamp`) that occurred after render but before the Job executed. The Job runs at `helm.sh/hook-weight: "-10"` which places it after the phase-stamp ConfigMap (`-20`) but before the webhook Deployments, so a mismatch aborts the install before any webhook-gated resource is applied.

4. **`AdmissionPlaneFeatureFlagDowngrade` Warning alert ([§16.5](16_observability.md#165-alerting-rules-and-slos)).** Catches runtime drift where the phase-stamp ConfigMap records `enabled: true` for a flag but the corresponding `ValidatingWebhookConfiguration` (from the Feature-gated chart inventory above) is absent from the cluster. **The canonical PromQL expression, its per-`(flag, webhook)`-pair rule decomposition, the labelling mechanism via chart-rendered `kube_configmap_labels` metric labels on the phase-stamp ConfigMap, and the mandatory `kube-state-metrics --metric-labels-allowlist=configmaps=[lenny.dev/flag-*]` operator configuration are all defined at [§16.5](16_observability.md#165-alerting-rules-and-slos) `AdmissionPlaneFeatureFlagDowngrade`, which is the single source of truth for this alert — this layer describes only the enforcement posture the alert serves, not its expression body.** Fires with severity Warning (not Critical) because the flag-flip is typically an operator mistake, not an ongoing attack; the `*Unavailable` per-webhook alerts would NOT fire (their gating `PrometheusRule` also vanishes when the flag flips to `false`), so this alert is the sole signal for the class of drift described in the iter7 KIN-028 finding. Cross-references the `docs/runbooks/admission-plane-feature-flag-downgrade.md` runbook ([§17.7](#177-operational-runbooks)) which enumerates the remediation sequence: (a) determine whether the flag-flip was intentional (audit log — `deployment.feature_flag_downgrade_acknowledged` event), (b) if unintentional, re-flip the flag to `true` and `helm upgrade` (the phase-stamp still records `enabled: true`, so the upgrade is a no-op on the ConfigMap but re-renders the webhook Deployment + `ValidatingWebhookConfiguration` + gated `PrometheusRule`), (c) if intentional and the downgrade is permanent, issue `kubectl delete configmap lenny-deployment-phase-stamp -n {{ .Release.Namespace }}` to reset the posture and re-run `helm upgrade` (the chart will render a fresh phase-stamp reflecting the new current state).

**Interaction with the baseline (always-rendered) webhooks.** The five baseline webhooks (`lenny-label-immutability`, `lenny-podclaim-guard`, `lenny-pool-config-validator`, `lenny-crd-conversion`, `lenny-ephemeral-container-cred-guard`) have no feature-flag gate and therefore have no phase-stamp entry — they are always expected from Phase 3.5 onward, and their absence is caught by the existing `lenny-preflight` admission-webhook inventory check ([§17.9](#179-deployment-answer-files) `Checks performed`) rather than by the phase-stamp mechanism. The SEC-017 addition of `lenny-ephemeral-container-cred-guard` (item 13) is part of this baseline set; its phase-stamp is effectively the Phase 3.5 baseline and is not recorded separately.

An **integration test suite** (`tests/integration/admission_policy_test.go`) verifies that controller-generated pod specs for each RuntimeClass pass the deployed admission policies, preventing policy/spec drift from causing warm pool deadlock. A companion suite (`tests/integration/admission_webhook_inventory_test.go`) is **parameterised by the same three `features.*` flags**: the test table runs four cases — (1) all flags `false` (Phase 3.5 baseline: five entries expected), (2) `features.llmProxy=true` only (Phase 5.8: six entries), (3) `features.llmProxy=true, features.drainReadiness=true` (Phase 8: seven entries), (4) all flags `true` (Phase 13 and beyond: nine entries) — and asserts that the rendered webhook set and the preflight-computed expected set match in each configuration. This prevents regression in either direction: a chart template gated on the wrong flag and a preflight expected-set computation that disagrees with the chart are both caught in CI. A parallel suite (`tests/integration/core_deployment_inventory_test.go`) covers the unconditional core-Deployment inventory — the `lenny-ops` Deployment and its supporting resources from [§17.8.5](#1785-mandatory-lenny-ops-deployment) (headless `lenny-gateway-pods` Service, `lenny-ops-leader` Lease, `lenny-backup-sa` ServiceAccount, the four NetworkPolicies, and the `lenny-ops` PodDisruptionBudget) — and fail-closes on absence so a chart-author omission of a mandatory core deployment cannot ship silently the way iter3/iter4 caught for gated webhooks; this suite requires no feature-flag parameterisation because `lenny-ops` is present in every phase from 3.5 onward.

**Elicitation content integrity platform floor (phase-stamp ConfigMap co-tenant).** The `lenny-deployment-phase-stamp` ConfigMap (whose feature-flag schema is defined above) carries one additional data key — `security.elicitationContentIntegrity.floor` — that records the deployment-scope minimum-enforcement floor for the per-tenant elicitation content integrity enforcement mode ([§9.2](09_mcp-integration.md#92-elicitation-chain)). The value is a scalar string `"enforce" | "detect-only" | "off"` (default `"off"`) rendered from `.Values.security.elicitationContentIntegrity.floor` at `helm install`/`helm upgrade` time. Unlike the feature-flag keys on the same ConfigMap — whose write semantics are strictly append-only and which are phase-advance signals — the floor key is rewritten on every render (the floor may legitimately be raised or lowered by operator intent, and each transition is separately audited on the `platform.elicitation_content_integrity_floor_changed` audit event catalogued in [§16.7](16_observability.md#167-section-25-audit-events)). The gateway reads this key at startup and on ConfigMap change events and applies it as the lower bound of every tenant's effective enforcement mode: `effective_mode = max(floor, tenant_stored_mode)` under ordering `off < detect-only < enforce`. No chart render-time downgrade guard is applied to this key (lowering the floor is a legitimate, operator-audited posture change — not an invalid phase downgrade); the `ElicitationContentIntegrityWeakened` warning alert ([§16.5](16_observability.md#165-alerting-rules-and-slos)) fires continuously whenever the effective mode is weaker than `enforce` for any tenant, which is the runtime steady-state signal that the deployment is operating below the maximum-integrity posture. RBAC on the floor key mirrors the feature-flag keys on the same ConfigMap (read-only for `lenny-preflight-sa` and `lenny-ops-sa`; no `update`/`patch`/`delete` grants to any Lenny component; only `helm upgrade` or direct operator `kubectl` action changes the value). A floor change that raises the effective mode for one or more tenants also emits one `tenant.elicitation_content_integrity_floor_clamp` audit event per affected tenant ([§16.7](16_observability.md#167-section-25-audit-events)) for full audit traceability of the fanout.

**Admission webhook failure mode:** All RuntimeClass-aware admission policy webhooks (OPA/Gatekeeper `ConstraintTemplate` admission controller or Kyverno admission controller) **must** be configured with `failurePolicy: Fail`. If the admission controller webhook is unavailable, pod admission is denied (fail-closed). This prevents pods from being scheduled without security constraints during webhook outages. The Helm chart configures `failurePolicy: Fail` on all admission policy `ValidatingWebhookConfiguration` objects. The admission controller deployment **must** maintain a minimum availability SLO of 99.9% (measured over a rolling 30-day window); the Helm chart deploys the admission controller with `replicas: 2` (configurable via `.Values.admissionController.replicas`) and `podDisruptionBudget.minAvailable: 1` to preserve availability during voluntary disruptions. Alert `AdmissionWebhookUnavailable` fires when the webhook has been unreachable for more than 30 seconds. Note: namespace-level PSS `enforce` cannot serve as a defense-in-depth fallback here because it cannot distinguish RuntimeClasses — gVisor and Kata pods would be incorrectly rejected (see rationale above). The `failurePolicy: Fail` + high-availability SLO combination is the primary mechanism ensuring pods cannot be admitted without security constraints during a webhook outage.

Namespace-level PSS labels remain at `warn` + `audit` (not `enforce`) because PSS enforcement is namespace-scoped and cannot distinguish RuntimeClasses — enforcement is handled by the RuntimeClass-aware admission policies above:

```
pod-security.kubernetes.io/warn: restricted
pod-security.kubernetes.io/audit: restricted
```

**Node isolation:** Kata (`microvm`) pods **must** run on dedicated node pools and **must** use hard scheduling constraints — not merely taints/tolerations — to guarantee they never share nodes with `standard` (runc) pods. A kernel compromise via an runc escape on a shared node would put co-located Kata pods at risk. The following controls are required:

1. **RuntimeClass `nodeSelector`:** The `kata-microvm` RuntimeClass definition **must** include `scheduling.nodeSelector` (e.g., `lenny.dev/node-pool: kata`). Any pod that references this RuntimeClass is automatically constrained to matching nodes at admission time, with no additional pod-level configuration needed.
2. **Hard node affinity:** As a defense-in-depth measure, the controller **must** inject a `requiredDuringSchedulingIgnoredDuringExecution` node affinity rule on every Kata pod, matching the same `lenny.dev/node-pool: kata` label. This ensures scheduling fails rather than falling back to an unsuitable node. Note: `IgnoredDuringExecution` is the strongest node affinity semantic Kubernetes offers — there is no `RequiredDuringExecution` variant. If a node's label is removed after scheduling, the pod is not evicted. However, the dedicated-node taint (control 3 below) independently prevents non-Kata workloads from scheduling onto Kata nodes regardless of label state, so label drift alone cannot cause Kata and runc pods to share a node.
3. **Dedicated-node taint:** Kata node pools **must** carry the taint `lenny.dev/isolation=kata:NoSchedule`. Only pods with the corresponding toleration (added automatically by the RuntimeClass or controller) can schedule onto these nodes, preventing non-Kata workloads from landing on Kata-dedicated hardware.

**Resource governance:** Each agent namespace (`lenny-agents`, `lenny-agents-kata`) includes a `ResourceQuota` and a `LimitRange` deployed by the Helm chart. These prevent runaway pod creation (e.g., from a controller bug or misconfigured `minWarm`) from exhausting cluster resources.

- **ResourceQuota** (configurable via `.Values.agentNamespaces[].resourceQuota`): caps total pods, aggregate CPU requests, aggregate memory requests, and aggregate ephemeral storage per namespace. Defaults are tier-scaled — see the "ResourceQuota tier defaults" table in [Section 17.8.2](#1782-capacity-tier-reference) for the per-tier values and the sizing formula. The **Tier 1** defaults for the `lenny-agents` namespace are `pods: 200`, `requests.cpu: "400"`, `requests.memory: "800Gi"`, `requests.ephemeral-storage: "2Ti"`; Tier 2 and Tier 3 defaults are larger by the factors published in the tier table (Tier 3 ships `pods: 15000` because a single Tier 3 hot pool already requires `minWarm ≈ 1,260` and up to ~3,400 with the delegation burst term, plus up to 10,000 active session pods — see [§17.8.2](#1782-capacity-tier-reference) "Warm pool sizing" and "Delegation fan-out sizing"). The sizing floor for any namespace is: `pods >= (sum of all pool maxWarm for pools targeting the namespace) + (tier session-concurrency limit × 1.2) + (tier concurrent delegation fan-out cap)`; CPU/memory/ephemeral-storage scale from the same headcount times the per-pod request envelope from [Section 17.8.1](#1781-operational-defaults--quick-reference). Operators selecting a capacity tier **must** set `.Values.capacityPlanning.tier` to the matching value — the chart renders the tier-specific ResourceQuota defaults from that input rather than silently falling through the Tier 1 example. If the quota is lower than the pool's target size, the warm pool controller will be unable to create pods; the `lenny_warmpool_warmup_failure_total{error_type="resource_quota_exceeded"}` counter increments and the `PoolScaleoutBlockedByQuota` alert ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)) fires. ResourceQuota changes in Kubernetes take effect at the next admission decision but do not evict existing pods, so a post-hoc quota raise unblocks further scale-up without disturbing already-running pods.
- **LimitRange** (configurable via `.Values.agentNamespaces[].limitRange`): sets default resource requests and limits for containers in agent pods, ensuring no pod is scheduled as BestEffort QoS class. Default container values: `defaultRequest.cpu: "250m"`, `defaultRequest.memory: "256Mi"`, `default.cpu: "2"`, `default.memory: "2Gi"`. These defaults apply only to containers that do not specify their own resource requirements — controller-generated pods already include explicit resource requests ([Section 17.8](#178-capacity-planning-and-defaults)), so the LimitRange acts as a safety net for any manually created or misconfigured pods.

The `lenny-preflight` Job validates that both `ResourceQuota` and `LimitRange` exist in each agent namespace and that the quota's pod limit is at least as large as the sum of `minWarm` across all pools targeting that namespace. If the check fails, the preflight Job reports: `"ResourceQuota in namespace '<ns>' allows <n> pods but configured pools require at least <m>; increase agentNamespaces[].resourceQuota.pods"`.

### 17.3 Disaster Recovery

**RPO/RTO targets:**

| Component                        | RPO                                                                                  | RTO                                                                  |
| -------------------------------- | ------------------------------------------------------------------------------------ | -------------------------------------------------------------------- |
| Postgres (session state, tokens) | 0 (sync replication)                                                                 | < 30s (auto failover)                                                |
| Redis (cache, leases)            | Ephemeral — rebuild from Postgres                                                    | < 15s (Sentinel failover)                                            |
| MinIO (artifacts, checkpoints)   | Near-zero (erasure coding + site replication) or last backup (daily) for single-site | < 30s (surviving nodes serve reads); < 5 min (full node replacement) |

**Cross-zone requirements:**

- Postgres: primary and sync replica in different availability zones
- Redis: Sentinel nodes spread across zones
- Gateway: replicas spread via topology spread constraints
- Agent pods: spread via pool-level topology constraints (see [Section 5.2](05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes))

**Backup schedule:**

- Postgres: continuous WAL archival + daily base backups to object storage (see [§25.11](25_agent-operability.md#2511-backup-and-restore-api) for the backup pipeline, Helm values, and agent-operable API).
- MinIO ArtifactStore: **continuous asynchronous bucket replication** to an off-cluster destination (see [§25.11](25_agent-operability.md#2511-backup-and-restore-api) "ArtifactStore Backup"). RPO is expressed as replication lag (15m at Tier 2/3, monitored via `lenny_minio_replication_lag_seconds`); RTO matches the Postgres RTO because target-promotion is a Helm-values change. Daily-snapshot-as-backup is **not** sufficient for v1 because it leaves the RPO misaligned with Postgres and exposes compliance-relevant object retrieval (legal hold, erasure receipts) to a full day of data loss.
- Restore testing recommended monthly (configurable by deployer via CronJob schedule) via `lenny-restore-test` CronJob that: (1) creates a temporary Postgres instance from the latest base backup + WAL, (2) verifies schema integrity and row counts against the primary, (3) runs a smoke query (e.g., list recent sessions), (4) exercises the ArtifactStore replication target via sampled HEAD reads ([§25.11](25_agent-operability.md#2511-backup-and-restore-api) "Test restore"), (5) records elapsed restore time and emits `lenny_restore_test_success` / `lenny_restore_test_duration_seconds` metrics, and (6) tears down the test instance. Alert if measured RTO exceeds targets (< 30s Postgres, < 5min MinIO) or if the ArtifactStore sampled-HEAD success rate drops below 99%. MinIO restore is validated in the same job via a test bucket restore and object checksum comparison.

**Zone failure blast radius:** Loss of one zone causes:

- Gateway: surviving replicas absorb traffic (PDB ensures minimum availability)
- Postgres: automatic failover to sync replica in another zone
- Agent pods: sessions on lost pods enter retry flow; warm pods in surviving zones serve new requests
- No data loss for committed transactions

**Agent-operability recovery paths.** The prose above is the human-operator summary. [Section 25.11](25_agent-operability.md#2511-backup-and-restore-api) (Backup and Restore API) and [Section 25.15](25_agent-operability.md#2515-failure-mode-analysis) (Total-Outage Recovery) are the canonical API-driven and break-glass recovery paths used by autonomous agents — both for routine DR verification and for operator-led total-outage recovery. 25.11's tier-parameterized RTO/RPO targets take precedence over the table above and MUST be honored when planning capacity for higher tiers.

### 17.4 Local Development Mode (`lenny-dev`)

For local use Lenny provides **three local-dev modes**. Embedded Mode is the primary path for deployers evaluating or using Lenny on a workstation; Source Mode and Compose Mode are developer-oriented paths for contributors working on Lenny itself or authoring runtime adapters. These local-dev mode names (Embedded / Source / Compose) are distinct from the **capacity tiers** (Tier 1 / Tier 2 / Tier 3) defined in [§17.8.2](#1782-capacity-tier-reference); the two labels name orthogonal axes and never collide.

#### Embedded Mode: `lenny up` — Single-binary embedded stack

```
lenny up                                  # Brings up a full Lenny stack on localhost.
                                          # The first lenny up imports the platform and runtime
                                          # images once and may take longer; subsequent bring-ups
                                          # reuse the persisted substrate and image store and are
                                          # well under a minute. lenny up reports the gateway ready
                                          # when it answers; the seeded runtime's pool warms shortly
                                          # after, so the first session against a still-warming pool
                                          # may briefly return a pool-warming response.
lenny session new --runtime=echo --attach "hello"
lenny down                                 # Tear everything down
```

A single statically-linked binary — `lenny` — embeds every Lenny component needed to run a complete installation on one host. On Linux no external dependency is required beforehand: no Kubernetes cluster, no Postgres operator, no cert-manager, no OIDC provider. On macOS and Windows the embedded k3s needs a Linux kernel that the binary cannot embed, so Docker Desktop is a prerequisite and supplies that kernel through its Linux VM. Intended audience: operators evaluating Lenny, developers building **against** Lenny (workload authors and runtime authors), and anyone who wants a functioning deployment on their laptop.

**Embedded components.** The binary ships with:

| Dependency     | Embedded option                                                  | Notes                                                                     |
|----------------|------------------------------------------------------------------|---------------------------------------------------------------------------|
| Kubernetes     | [k3s](https://k3s.io) (single-node, rootless where supported)    | On Linux, the pinned k3s binary (`v1.31.4+k3s1`) is downloaded on first `lenny up` into `~/.lenny/k3s/` and supervised as a managed child process. On macOS and Windows, the same pinned k3s version runs as a container under Docker Desktop's Linux VM with the identical cluster-disabling flag set, so the embedded cluster is the same k3s distribution on every host. Rootless mode applies to the Linux child-process launcher. |
| Postgres       | In-process in-memory store inside the gateway pod                | Ephemeral; lost on gateway pod restart or `lenny down`. Durable local state requires pointing the gateway at an external Postgres (a single plain Postgres pod, no operator), out of scope for the default profile |
| Redis          | In-process in-memory store inside the gateway pod                | Ephemeral; lost on gateway pod restart or `lenny down`                     |
| KMS            | Local provider (`kms.provider: local`)                           | Keyed by a master key Secret that `lenny up` generates when the embedded cluster has none, so the key persists with the substrate; derives KEKs and the ES256 JWT signing key from that master key ([§10.2](10_gateway-internals.md#102-authentication)). Refused in a production deployment; operators MUST NOT use this for production |
| OIDC provider  | Dev bearer-trust path on the in-cluster gateway                  | The CLI mints the dev bearer from a persisted dev key and the in-cluster gateway trusts it through its dev-mode bearer-trust hook (`--bearer-trust-hmac-key-file`) rather than running a separate embedded OIDC pod |
| Object storage | In-process in-memory blob store inside the gateway pod           | Ephemeral; lost on gateway pod restart or `lenny down`                     |
| TLS            | Self-signed certs rotated per `lenny up` (valid for 24h)         | The in-cluster gateway serves plaintext HTTP (its production listener). It is reachable from the host through a loopback-only host-side forwarder that binds `127.0.0.1` and fails closed per `EMBEDDED_MODE_LOCAL_ONLY` on any non-loopback bind. The forwarder terminates TLS on the `127.0.0.1:8443` host port with the per-`lenny up` self-signed leaf and relays plaintext HTTP on the `127.0.0.1:8080` host port, so the documented `https://localhost:8443` and `http://localhost:8080` addresses stay correct |

**Same platform code path as production.** Embedded Mode runs the production gateway and controllers as pods inside the embedded Kubernetes cluster, rendered from the production chart under a development profile, so the gateway places each session on an agent pod over the [Section 4.7](04_system-components.md#47-runtime-adapter) adapter boundary exactly as it does in a production cluster. The development profile and the per-host substrate provisioning are confined to the layer below the gateway and controllers, which run from their unmodified production images, so there are no mode-dependent code splits in business logic. Within a host, the development backends are selected by the chart values the development profile sets rather than a host platform flag. The embedded Kubernetes substrate is provisioned per host operating system (a managed k3s child process on Linux, a Docker-backed k3s container on macOS and Windows), and that provisioning is confined to the substrate layer below the gateway, controllers, CRDs, and storage interfaces, which stay identical across operating systems.

**Local isolation fidelity.** The embedded single-node cluster cannot reproduce the full production isolation surface on any host. The `sandboxed` (gVisor) and `microvm` (Kata) isolation profiles ([§5.3](05_runtime-registry-and-pool-model.md#53-isolation-profiles)) degrade to `standard` (runc) locally: gVisor degrades because the embedded cluster installs no gVisor RuntimeClass or `runsc` containerd-shim, and Kata degrades because it requires hardware virtualization the local substrate cannot nest. This matches the dev-mode fallback to runc ([§5.3](05_runtime-registry-and-pool-model.md#53-isolation-profiles), dev mode fallback). The embedded k3s runs with NetworkPolicy enforcement disabled, so the default-deny egress isolation ([§13.2](13_security-model.md#132-network-isolation)) is not exercised locally, consistent with the dev-mode preflight skip of CNI NetworkPolicy support ([§17.6](#176-packaging-and-installation) preflight, dev mode). The development profile also disables the admission-webhook and mTLS stack, a gap of the same class as the NetworkPolicy and isolation-profile gaps above. These gaps apply to all three local-dev modes and to both the Linux and Docker-backed substrates, so an evaluator should not mistake local behavior for the production isolation boundary.

**Reference runtimes pre-installed.** `lenny up` installs all reference runtimes from [Section 26](26_reference-runtime-catalog.md) as platform-global records and auto-grants access to the `default` tenant so the developer sees the catalog. The placeholder-pinned Section 26 records register but do not start a session until a runnable image digest, a Runtime CRD instance, and a warm pool exist for them; once those three artifacts are present the runtime's image is pulled on first session start and subsequent sessions reuse the cached image. The Section 26 records are seeded with no warm pool to keep resource usage low on laptops, so a session against one does not start until a runnable digest, an applied Runtime CRD instance, and a warm pool exist for it.

The Section 26 records register through the gateway registry so the developer sees the catalog, but they ship with a placeholder image digest, apply no Runtime CRD instance, and seed no warm pool, so a session against one returns a session-creation failure rather than starting: the gateway routes every session through the pod path, finds no warm pool for the runtime, and fails the create. Starting a session against a Section 26 record requires three artifacts. First, register a runnable image digest on the record (re-register it with the published digest, or import a local image with `lenny image import` and re-register the record under that image). Second, apply a Runtime CRD instance for the runtime carrying the deployment model the embedded substrate runs, because the AgentPod controller resolves the runtime from a Runtime CRD by name and the bootstrap registry-only seed creates no such instance. Third, create a warm pool for the runtime. Importing an image alone supplies a pullable image but applies no CRD and creates no pool, and re-pinning the registry digest and creating a pool without applying a Runtime CRD leave the warm pod creation failing because the AgentPod controller cannot resolve a Runtime CRD that the registry-only seed never creates. In addition to those records, `lenny up` seeds the built-in echo runtime (the [Section 15.4.4](15_external-api-surface.md#1544-sample-echo-runtime) conformance exemplar, Basic-level) with a runnable image digest, an applied Runtime CRD carrying `deploymentModel: embedded`, and a single-pod warm pool, so a credential-free session runs on an in-cluster pod over the [Section 4.7](04_system-components.md#47-runtime-adapter) boundary. Because the gateway itself runs as an in-cluster pod, there is no host gateway process to fall back to: a substrate that does not come up makes `lenny up` report the substrate failure and the gateway does not start.

**Command surface.**

| Command               | Behavior                                                                                                    |
|-----------------------|-------------------------------------------------------------------------------------------------------------|
| `lenny up`            | Starts the embedded stack. Idempotent — subsequent invocations are no-ops if already running.              |
| `lenny down`          | Gracefully terminates all components. The in-memory application stores are ephemeral and not preserved across `lenny down`; the persisted substrate and imported-image store survive a non-`--purge` `lenny down`, and `--purge` removes them. |
| `lenny status`        | Prints component health and active session count.                                                           |
| `lenny logs [<component>]` | Tails merged logs or filters to one pod-backed log source (`gateway`, `controller`, `ops` (the mandatory in-cluster `lenny-ops` Deployment), the `k3s` substrate, and `runtime-<name>` agent pods). |
| `lenny session ...`   | Session CLI ([§24.17](24_lenny-ctl-command-reference.md#2417-session-operations)); targets the local stack. |

**Production warning banner.** On every `lenny up` the binary prints a prominent, non-suppressible banner: `"Embedded Mode. NOT for production use. Credentials, KMS master key, and identities are insecure."` The in-cluster gateway runs in dev mode and trusts the dev bearer the CLI mints from the persisted dev key through its dev-mode bearer-trust hook; it refuses any token whose `aud` claim is not `dev.local` even when the token is signed by the trusted dev key, and it rejects externally-issued tokens. Any attempt to expose the gateway outside localhost (e.g., by binding `0.0.0.0`) fails closed with `EMBEDDED_MODE_LOCAL_ONLY`.

**State and resets.**

- The surviving state is the persisted substrate and imported-image store (under `~/.lenny/k3s/` on the Linux launcher and inside the k3s container or Docker VM on the Docker-backed launcher). The application data stores (Postgres, Redis, artifacts) are in-process in-memory inside the gateway pod and are ephemeral. `lenny down --purge` clears the persisted substrate.
- Upgrades: the in-memory development backend carries no schema and no Postgres, so the default profile has no schema-migration step. `lenny up` on a newer binary re-imports and re-applies the embedded manifests on a CLI-version/image-tag mismatch, and `lenny down --purge` resets state. The durable schema-migration semantics ([§10.5](10_gateway-internals.md#105-upgrade-and-rollback-strategy)) apply only when the gateway is pointed at an external Postgres. Rollback is **not** supported in Embedded Mode — the user is expected to `lenny down --purge` and start fresh if they need to revert.

**Binary-vs-symlink.** The `lenny` binary is the same executable as `lenny-ctl` ([§24](24_lenny-ctl-command-reference.md#24-lenny-ctl-command-reference)) installed under a short name. When invoked as `lenny`, the binary defaults to Embedded Mode ergonomics (local stack, no `--api-url` required); when invoked as `lenny-ctl`, it targets a remote gateway (`--api-url` required). Every command is available under both names; docs use the short form in local/developer contexts and the long form in operator contexts.

#### Source Mode: `make run` — Zero-dependency developer mode

```
make run   # Starts: gateway + controller-sim + single agent container (single binary)
```

A developer-oriented local entry point for **contributing to the Lenny platform itself**. Unlike Embedded Mode (which uses the released `lenny` binary and embedded k3s), Source Mode runs the Lenny source tree directly without Kubernetes:

- **Embedded SQLite** replaces Postgres for session and metadata storage
- **In-memory caches** replace Redis for pub/sub and ephemeral state
- **Local filesystem directory** (`./lenny-data/`) replaces MinIO for artifact storage
- Gateway, controller-sim, and a single agent container run as goroutines in one process

No Postgres, Redis, MinIO, Kubernetes, or Docker required. Suitable for:

- Lenny platform contributors iterating on gateway or controller code
- Runtime adapter authors testing their adapter against the gateway contract without full pod scheduling
- First-time contributors getting oriented with the codebase
- CI test jobs that need the full platform surface without cluster provisioning

Deployers evaluating Lenny as an end user should prefer Embedded Mode (`lenny up`) — it exercises the real Kubernetes code path and installs reference runtimes.

#### Compose Mode: `docker compose up` — Full local stack

```
docker compose up   # Starts: gateway, controller-sim, single agent pod, Postgres, Redis, MinIO
```

Production-like local environment with real infrastructure dependencies:

- Gateway: single replica, no HPA, no mTLS (plain HTTP by default — **unsupported for TLS-related development**; use `make compose-tls` instead)
- Controller simulator: manages a single "pod" (Docker container) instead of CRDs
- Stores: real Postgres + Redis (lightweight containers)
- MinIO: single container for artifact storage
- Agent pod: single Docker container with runtime adapter + agent binary

> **Warning — plain HTTP and real credentials.** The default Compose Mode profile transmits all traffic — including LLM provider API keys injected via credential pools — over plain HTTP between the gateway and agent containers. **Do not configure real LLM credentials in docker-compose unless TLS is enabled** (see credential-testing profile below). This applies to both interactive development and CI environments that run integration tests with real API keys.

Suitable for:

- Lenny core developers iterating on gateway/controller logic
- Integration testing against real storage backends
- CI integration tests
- Production-like local environment validation

#### Credential-testing profile

When testing with real LLM provider credentials locally, or when exercising the mTLS code path, use the `credentials` docker-compose profile via the `make compose-tls` shorthand, which enables TLS by default:

```
make compose-tls                          # Alias for: docker compose --profile credentials up
docker compose --profile credentials up   # Enables LENNY_DEV_TLS=true automatically
```

This profile sets `LENNY_DEV_TLS=true` (which requires `LENNY_DEV_MODE=true`, already set in all dev profiles) and generates self-signed mTLS certificates on first run. All gateway-to-agent traffic is encrypted. Use this profile whenever real API keys are configured in credential pool definitions, and whenever developing or testing TLS-related logic — the plain-HTTP default (`docker compose up`) does not exercise the mTLS code path and must not be used for TLS-related development.

**Self-signed certificate trust setup.** When `LENNY_DEV_TLS=true` is active, the gateway generates a self-signed CA and leaf certificates in `./lenny-data/certs/`. To allow API clients (CLI tools, test harnesses, CI scripts) to verify the gateway's TLS certificate:

1. **macOS:** `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain ./lenny-data/certs/ca.crt`
2. **Linux:** `sudo cp ./lenny-data/certs/ca.crt /usr/local/share/ca-certificates/lenny-dev-ca.crt && sudo update-ca-certificates`
3. **Per-process (any OS):** Set `SSL_CERT_FILE=./lenny-data/certs/ca.crt` or use `--cacert ./lenny-data/certs/ca.crt` with curl.
4. **CI environments:** Option 3 (per-process) is recommended to avoid modifying system trust stores in CI runners.

The certificates are regenerated if deleted; no manual key management is required.

#### Observability in dev mode

Compose Mode (`docker compose up`) includes optional observability containers: Prometheus (metrics scraping), Grafana (pre-built Lenny dashboard), and Jaeger (distributed tracing). Enable with `docker compose --profile observability up`. Source Mode (`make run`) outputs traces to stdout and exposes Prometheus metrics on `:9090/metrics`.

#### Zero-credential mode

In both Source Mode and Compose Mode, the gateway can operate without LLM provider credentials by using a **built-in echo/mock agent runtime** that does not require an LLM provider. The echo runtime replays deterministic responses, allowing contributors to test platform mechanics (session lifecycle, workspace materialization) without providing any API keys. This is the default runtime in Source Mode and can be selected explicitly in Compose Mode via `LENNY_AGENT_RUNTIME=echo`. Note: the echo runtime cannot invoke MCP tools; delegation flow testing requires the `delegation-echo` test runtime introduced in Phase 9 ([Section 18](18_build-sequence.md)), which executes scripted tool call sequences including `lenny/delegate_task`.

#### Dev mode guard rails

Dev mode relaxes security defaults (TLS, dev bearer trust) for local convenience, but hard guard rails prevent accidental use outside development:

1. **Hard startup assertion:** The gateway **refuses to start** with TLS disabled unless the environment variable `LENNY_DEV_MODE=true` is explicitly set. Any other value, or absence of the variable, causes an immediate fatal error at startup. This ensures a misconfigured staging or production deployment cannot silently run without encryption.
2. **Prominent startup warning:** When `LENNY_DEV_MODE=true` is set, the gateway logs at `WARN` level on every startup: `"WARNING: TLS disabled — dev mode active. Do not use in production."` The warning is repeated every 60 seconds while the process is running.
3. **Unified security-relaxation gate:** The `LENNY_DEV_MODE` flag is the single gate for all security relaxations in dev mode, including TLS bypass, the gateway's dev bearer-trust hook (`--bearer-trust-hmac-key-file`), and any future relaxations. No individual security feature can be disabled independently without this flag.

**Development header path.** In dev mode the gateway serves a request that carries no `Authorization: Bearer` header under the identity its headers name, and authenticates nothing. The subject is the value of the `X-Lenny-User-ID` header. The tenant is resolved from the `X-Lenny-Tenant-ID` header as [§10.2](10_gateway-internals.md#102-authentication) **`tenant_id` extraction** resolves it from a claim, and in multi-tenant mode a request without the header is served as a request without credentials. Outside dev mode the gateway deletes those headers from every request. The rotation chain of a principal on this path is the fixed value `dev`, so every request of one subject on this path shares a rotation chain in the idempotency record scope of [§11.5](11_policy-and-controls.md#115-idempotency) **Record scope.**, and a retry with the same `Idempotency-Key` on the same route replays the stored response.

Setting `LENNY_DEV_TLS=true` (requires `LENNY_DEV_MODE=true`) enables self-signed mTLS certificates that are auto-generated on first run. This is **required when testing with real LLM credentials** in Compose Mode (use the `credentials` docker-compose profile, which sets this automatically) and is also useful for adapter authors testing certificate validation, rotation, and error handling without a full cert-manager setup. See "Credential-testing profile" and "Self-signed certificate trust setup" above for details.

#### Smoke test

Both Source Mode and Compose Mode include a built-in smoke test: `make test-smoke` (Source Mode) or `docker compose run smoke-test` (Compose Mode) creates a session with the echo runtime, sends a prompt, verifies a response, and exits. This validates the entire pipeline (gateway, controller-sim, runtime adapter, agent binary) in under 10 seconds.

#### Plugging in a custom runtime

After reading the echo runtime sample ([Section 15.4.4](15_external-api-surface.md#1544-sample-echo-runtime)), runtime authors can substitute their own binary in any local-dev mode. **Embedded Mode is the recommended primary path for runtime authors** — it exercises the real Kubernetes code path and the production gateway/controllers against the embedded stack, so a runtime that passes Embedded Mode registration is the closest local approximation to how it will behave in a real cluster.

**Embedded Mode (`lenny up`) — register against the embedded gateway (primary path):**

```bash
# 1. Bring up the embedded stack (if not already running)
lenny up

# 2. Build your runtime image into the embedded cluster's image store
docker build -t my-agent:dev .
lenny image import my-agent:dev     # Loads the image into the embedded k3s containerd store
                                    # See §24.19.1 for full reference (Embedded Mode only)

# 3. Register the runtime via lenny-ctl against the embedded gateway
cat > runtime.yaml <<'EOF'
apiVersion: lenny.dev/v1
kind: Runtime
metadata:
  name: my-agent
spec:
  type: agent
  image: my-agent:dev
  integrationLevel: basic  # see §5.1 integrationLevel field: basic | standard | full
EOF
lenny-ctl runtime register --file runtime.yaml

# 4. The embedded gateway's CRD controller picks the registry record up
#    automatically. A session against the runtime starts on a pod only once a
#    Runtime CRD instance is applied for it and a warm pool exists for it; the
#    registry-only register in step 3 creates neither.

# 5. Materialize the runtime's Runtime, PodSet CRD
#    set against the embedded kubeconfig through the dynamic-apply path, so the
#    AgentPod controller resolves the runtime by name and the in-cluster
#    WarmPoolController reconciles the pool and schedules the pod with no Postgres
#    and no PoolScalingController. The CRD set carries the deployment model the
#    registered my-agent runtime runs; for a custom Basic-level image built by
#    docker build this defaults to sidecar, so the WarmPoolController stamps the
#    development-profile lenny-adapter container onto the warm pod.
cat > runtime-crds.yaml <<'EOF'
apiVersion: lenny.dev/v1alpha1
kind: Runtime
metadata:
  name: my-agent
spec:
  image: my-agent:dev
  integrationLevel: basic
  deploymentModel: sidecar
  command: ["/usr/local/bin/my-agent"]
EOF
lenny runtime apply --file runtime-crds.yaml   # Applies the Runtime/PodSet
                                               # CRD set against the embedded kubeconfig

# 6. Test with POST /v1/sessions via curl or the bundled Go/TS client SDK. The
#    curl reaches the gateway on the loopback forwarder port (https://localhost:8443).
#    `lenny token print` emits a short-lived bearer for the embedded built-in user;
#    see §24.9 for full reference (Embedded Mode only).
curl -k -X POST https://localhost:8443/v1/sessions \
  -H "Authorization: Bearer $(lenny token print)" \
  -H "Content-Type: application/json" \
  -d '{"runtime": "my-agent", "input": [{"type": "text", "inline": "hello"}]}'
```

No rebuild of the Lenny platform is required — `lenny up` runs the released `lenny` binary, and `lenny-ctl runtime register` is the same admin API used in production clusters. Basic-level runtimes can stop here; Standard- and Full-level authors proceed to the MCP and CH-RUNTIMEOPS samples in [Section 15.4.4](15_external-api-surface.md#1544-sample-echo-runtime).

**Source Mode (`make run`) — override the agent binary path (platform contributor path):**

```
make run LENNY_AGENT_BINARY=/path/to/my-agent-binary
```

Use Source Mode when you need to modify the gateway or controller source alongside your runtime. The controller-sim spawns the specified binary as a single agent container. The binary must implement the stdin/stdout JSON Lines protocol ([Section 28.5.3](28_communication-channels.md#2853-intra-pod)). No runtime registration is required in Source Mode — the binary is used directly.

**Compose Mode (`docker compose up`) — register a custom runtime and point to your binary:**

```bash
# 1. Build your runtime image
docker build -t my-agent:dev .

# 2. Register the runtime via the admin API (after stack is up)
curl -X POST http://localhost:8080/v1/admin/runtimes \
  -H "Content-Type: application/json" \
  -d '{"name": "my-agent", "type": "agent", "image": "my-agent:dev"}'

# 3. Start a session using your runtime
LENNY_AGENT_RUNTIME=my-agent docker compose up
```

Alternatively, add your runtime to the bootstrap seed file (`lenny-data/seed.yaml`) and restart. The controller-sim picks up the registered runtime on next pool warm cycle. The seed file is applied idempotently on every `docker compose up`.

> **macOS and Windows note:** The abstract Unix sockets that Standard- and Full-level runtimes use (`@` prefix names) are a Linux kernel feature and are not available to a host-side adapter on macOS or Windows. `make run` (Source Mode) runs the adapter on the host, so it supports macOS for Basic-level runtimes only (stdin/stdout binary protocol). Embedded Mode (`lenny up`) runs the adapter inside an in-cluster pod — under Docker Desktop's Linux VM on macOS and Windows — so abstract sockets are available there and Standard- and Full-level runtime authors on macOS and Windows can use Embedded Mode. A macOS or Windows developer who prefers Source Mode for Standard- or Full-level work should use `docker compose up` (Compose Mode) instead, which runs the adapter inside a Linux container. See [Section 15.4.3](15_external-api-surface.md#1543-runtime-integration-levels) for level definitions.

### 17.5 Cloud Portability

The design avoids baking in cloud-specific assumptions:

- Storage backends are pluggable
- Network policies are standard Kubernetes
- RuntimeClass works with any conformant runtime
- No cloud-specific CRDs required

### 17.6 Packaging and Installation

**Helm chart** is the primary installation mechanism for the platform. The chart packages all Lenny components: gateway, token service, warm pool controller, CRD definitions, RBAC, NetworkPolicies, admission policies (OPA/Gatekeeper or Kyverno manifests per [Section 17.2](#172-namespace-layout)), and cert-manager resources. The `lenny-ctl` CLI is published separately through two release channels ([§24](24_lenny-ctl-command-reference.md#240-packaging-and-installation)): signed standalone binaries (`lenny-ctl`) and a [krew](https://krew.sigs.k8s.io/) kubectl plugin (`kubectl-lenny`). Both forms are produced from the same tagged release. The release automation opens a `krew-index` pull request with the updated `plugin.yaml` (platform binaries + SHA-256 checksums) on every tag.

> **Krew binary-naming contract.** `kubectl` discovers plugins by searching `$PATH` for binaries whose filename matches `kubectl-<plugin_name>`. The krew-published artifact MUST therefore be a file literally named `kubectl-lenny` — not a symlink to `lenny-ctl` and not `lenny-ctl` copied verbatim — because `kubectl lenny <subcommand>` looks up the fixed filename. The release automation produces two separate binaries from the same build: (1) `lenny-ctl`, distributed via the standalone archive and Homebrew, and (2) `kubectl-lenny`, referenced in the krew `plugin.yaml`. CI verifies the invariant after every release by running `kubectl krew install lenny` against a disposable kind cluster and asserting that `kubectl lenny --version` succeeds and reports the release tag.

Key Helm values:

- `global.devMode` — enables `LENNY_DEV_MODE` for local development
- `global.noEnvironmentPolicy` — platform-wide default for tenant RBAC `noEnvironmentPolicy` (valid values: `deny-all` or `allow-all`). **Required — no runtime default.** The gateway treats this Helm value as the sole source of the platform default; it does not infer `deny-all` on its own. An omitted value causes the gateway to refuse to become Ready at startup with `LENNY_CONFIG_MISSING{config_key=noEnvironmentPolicy, scope=platform}` at `FATAL` level (see [Section 10.3](10_gateway-internals.md#103-mtls-pki) startup-configuration validation). The chart's default `values.yaml` ships this set to `deny-all`; operators must leave it set (either at the default or explicitly overridden to `allow-all`) — stripping the value is a misconfiguration that fails closed at startup rather than silently running with undefined semantics. Tenant-level overrides via the admin API (`PUT /v1/admin/tenants/{id}/rbac-config`) take precedence over this platform default on a per-tenant basis. See the security warning in [Section 10.6](10_gateway-internals.md#106-environment-resource-and-rbac-model) before setting `allow-all` platform-wide in multi-tenant deployments.
- `gateway.replicas` — gateway replica count
- `pools` — array of warm pool configurations (runtime, size, resource limits)
- `agentNamespaces[].resourceQuota` — per-namespace ResourceQuota overrides (pods, CPU, memory caps)
- `agentNamespaces[].limitRange` — per-namespace LimitRange overrides (default container requests/limits)
- `postgres.connectionString` — Postgres DSN
- `redis.connectionString` — Redis DSN
- `minio.endpoint` — object storage endpoint
- `credentials.namespace` — namespace that holds credential Secrets (default `lenny-credentials`); see [Section 4.9](04_system-components.md#49-credential-leasing-service) **Credentials namespace.**
- `playground.devTenantId` — tenant bound to the dev-mode playground JWT `tenant_id` claim when `playground.authMode=dev` (see [§27.2](27_web-playground.md#272-placement-and-gating) / [§27.3](27_web-playground.md#273-authentication)). **Helm `values.schema.json` constraints:** `type: string`, `pattern: ^[a-zA-Z0-9_-]{1,128}$`, `maxLength: 128`, `default: "default"`. Optional at the schema level; required when `playground.authMode == dev` — this cross-field conditional cannot be expressed in JSON Schema alone and is therefore enforced by the preflight row below and, as a startup backstop, by `LENNY_PLAYGROUND_DEV_TENANT_REQUIRED` (see [§27.3](27_web-playground.md#273-authentication)). The format pattern matches the canonical `tenant_id` regex from [§10.2](10_gateway-internals.md#102-authentication) (`TENANT_CLAIM_INVALID_FORMAT`), so a typo such as a trailing whitespace or a `.` character is rejected at `helm install`/`helm upgrade --dry-run` time rather than surfacing as a gateway `CrashLoopBackOff` with `LENNY_PLAYGROUND_DEV_TENANT_INVALID` at pod startup.

CRDs are installed via the chart on initial `helm install` but can be managed separately for GitOps workflows (`helm install --skip-crds` combined with external CRD management).

**CRD upgrade procedure (required — read this before every upgrade).** Helm does not update CRDs on `helm upgrade`. This is a known Helm limitation that causes silent production incidents if CRDs become stale (new fields are stripped by the API server, controllers observe unexpected defaults). **Every Lenny upgrade requires CRD application as a separate step.** The required upgrade sequence is:

1. **Apply CRDs first:** `kubectl apply -f charts/lenny/crds/` (or the equivalent from the release tarball). This updates the CRD schemas in the cluster before any controller code changes.
2. **Run `helm upgrade`:** Proceed with the normal Helm upgrade. Controllers validate the installed CRD schema version on startup (see [Section 10.5](10_gateway-internals.md#105-upgrade-and-rollback-strategy)) and will refuse to start if CRDs are stale.
3. **GitOps workflows:** When using ArgoCD or Flux, configure CRD manifests as a separate sync wave (e.g., ArgoCD `sync-wave: "-5"`) that applies before the main chart resources. **This is not optional** — without a separate sync wave, ArgoCD/Flux will apply controllers and CRDs in arbitrary order, which can produce the same stale-CRD failure.

The `lenny-preflight` Job (above) includes a CRD version check: it compares the `lenny.dev/schema-version` annotation on each installed CRD against the expected version for the chart release. If any CRD is stale, the preflight Job fails with: `"CRD '<name>' schema version is '<installed>'; expected '<expected>'. Apply updated CRDs before running helm upgrade."`

**Helm post-upgrade CRD validation hook.** As a defense-in-depth measure, the Helm chart includes a `lenny-crd-validate` Job (`helm.sh/hook: post-upgrade`, `helm.sh/hook-weight: "-5"`) that runs after `helm upgrade` completes. The Job verifies that every Lenny CRD in the cluster carries the expected `lenny.dev/schema-version` annotation for the chart release. If any CRD is stale, the Job fails with a clear message: `"Post-upgrade CRD validation failed: CRD '<name>' has schema version '<installed>', expected '<expected>'. Run: kubectl apply -f charts/lenny/crds/ && kubectl rollout restart deployment -l app.kubernetes.io/part-of=lenny -n <namespace>. See docs/runbooks/crd-upgrade.md."` This catch-net ensures that even if preflight was skipped (`preflight.enabled: false`) or the operator applied CRDs from an incorrect release, the failure is surfaced immediately rather than manifesting as silent data loss.

**Recovery procedure for stale CRDs after a failed upgrade.** If `helm upgrade` was run without applying CRDs first, or with CRDs from the wrong release version, the following recovery procedure applies:

1. **Symptom identification.** One or more of: (a) controller pods are in `CrashLoopBackOff` with `FATAL: CRD schema version mismatch` in logs, (b) the `lenny-preflight` Job failed with a CRD version mismatch message, (c) the `lenny-crd-validate` post-upgrade hook failed.
2. **Apply the correct CRDs.** Identify the exact chart version that was deployed (`helm list -n <namespace>` shows the chart version). Apply CRDs from that release: `kubectl apply -f charts/lenny/crds/` (from the matching release tarball or git tag). Verify with: `kubectl get crd agentsessions.lenny.dev -o jsonpath='{.metadata.annotations.lenny\.dev/schema-version}'`.
3. **Restart affected controllers.** After CRDs are applied, restart the controllers so they pick up the corrected CRD schemas: `kubectl rollout restart deployment -l app.kubernetes.io/part-of=lenny -n <namespace>`. Wait for rollout to complete: `kubectl rollout status deployment -l app.kubernetes.io/part-of=lenny -n <namespace> --timeout=120s`.
4. **Verify recovery.** Confirm controllers are running: `kubectl get pods -l app.kubernetes.io/part-of=lenny -n <namespace>`. Confirm no CRD mismatch errors in logs: `kubectl logs -l app.kubernetes.io/part-of=lenny -n <namespace> --tail=50 | grep -i "schema version"`. Run the preflight check manually: `lenny-ctl preflight --config <values.yaml>`.
5. **If recovery fails.** If controllers still fail after applying CRDs and restarting, roll back the entire Helm release: `helm rollback <release> <previous-revision> -n <namespace>`, then apply CRDs for the previous version and coordinate a fresh upgrade attempt following the correct procedure above.

**Bootstrap seed mechanism.** After `helm install`, Postgres is empty — no runtimes, pools, tenants, or credentials exist. Lenny provides an idempotent bootstrap mechanism to seed Day-1 configuration:

1. **Helm values: `bootstrap` section.** The chart includes a `bootstrap` values block defining seed resources:

```yaml
bootstrap:
  enabled: true # default: true
  # Seed resources — all optional, all idempotent (upsert by name).
  tenant:
    name: "default"
    displayName: "Default Tenant"
  runtimes: [] # array of Runtime definitions (same schema as POST /v1/admin/runtimes); each may include tenantAccess: ["<tenantId>", ...]
  pools: [] # array of Pool definitions (same schema as POST /v1/admin/pools); each may include tenantAccess: ["<tenantId>", ...]
  credentialPools: [] # array of CredentialPool definitions (tenant-scoped; assigned to the bootstrap tenant above)
  delegationPolicies: [] # array of DelegationPolicy definitions
  environments: [] # array of Environment definitions
```

2. **Init Job: `lenny-bootstrap`.** The Helm chart includes a Kubernetes `Job` (with `helm.sh/hook: post-install,post-upgrade` and `helm.sh/hook-weight: "10"`) that runs after the gateway and database migrations are ready. The Job executes `lenny-ctl bootstrap --from-values /etc/lenny/bootstrap-values.yaml` against the admin API. The bootstrap values ConfigMap is rendered from the `bootstrap` Helm section.

   **Ordering with `playground.devTenantId`.** Because the Job is `post-install`, it runs *after* the gateway Deployment becomes Ready. This is compatible with the `playground.authMode=dev` tenant-id gate by design: per [§10.3](10_gateway-internals.md#103-mtls-pki) (startup-configuration validation table) and [§27.3](27_web-playground.md#273-authentication), the gateway's `playground.devTenantId` tenant-existence check is **Ready-gated at the `/playground/*` route**, not startup-gated. On a fresh `helm install` with `playground.enabled=true` + `playground.authMode=dev`, the gateway pod starts and reports `GET /healthz` Ready even though Postgres holds no tenant rows yet; the bootstrap Job's readiness poll (§17.6) therefore completes and the Job proceeds to seed the default tenant. Until the tenant row commits, `/playground/*` requests return `503 LENNY_PLAYGROUND_DEV_TENANT_NOT_SEEDED` — this is the transient bootstrap-ordering signal, not a misconfiguration. After the Job commits the tenant row the next playground request succeeds without any gateway restart or rollout. This avoids the deadlock that would arise if tenant-existence were a startup gate (gateway refuses to start → post-install hook never runs → tenant is never seeded).

3. **`lenny-ctl bootstrap` CLI command.** The CLI command reads a seed file (YAML, same schema as the Helm `bootstrap` section) and applies each resource via the admin API using upsert semantics (create if absent, skip or update if present with matching name). Behavior:
   - **Idempotent**: safe to run multiple times. Existing resources with matching names are left unchanged unless `--force-update` is passed, in which case item 5 gives the outcome.
   - **Dry-run**: `lenny-ctl bootstrap --dry-run` validates the seed file and reports what would be created/updated without making changes.
   - **Exit codes**: 0 = success (all resources seeded), 1 = validation error, 2 = partial failure (some resources failed, others succeeded — log details which).
   - **Waits for readiness**: the command polls `GET /healthz` on the gateway before applying seeds, with a configurable timeout (`--wait-timeout`, default 120s).

4. **What gets seeded.** The minimum Day-1 seed for a functional deployment:

   | Resource             | Purpose                                                      | Required?                                                 |
   | -------------------- | ------------------------------------------------------------ | --------------------------------------------------------- |
   | Default tenant       | Tenant for initial users                                     | Yes (one tenant required for any API call)                |
   | At least one Runtime | Defines an agent runtime (e.g., echo runtime for smoke test) | Yes (sessions require a runtime)                          |
   | At least one Pool    | Pre-warms pods for the registered runtime                    | Yes (sessions require warm pods)                          |
   | Credential pool      | LLM provider credentials                                     | No (only for real LLM providers; echo runtime needs none) |
   | Delegation policy    | Controls delegation behavior                                 | No (default-deny is safe)                                 |
   | Environment          | Groups runtimes for teams                                    | No (optional organizational construct)                    |
   | Tenant RBAC config   | Sets `noEnvironmentPolicy` for the default tenant            | **Yes if no environments are seeded** (see note below)    |

   > **`noEnvironmentPolicy` bootstrap requirement.** The platform default for `noEnvironmentPolicy` is `deny-all` ([Section 4.2](04_system-components.md#42-session-manager)). Under `deny-all`, any authenticated user who is not a member of at least one environment cannot access any runtime. The full Environment resource (tag-based selectors, member RBAC, `crossEnvironmentDelegation`) is not available until Phase 15. Therefore, **pre-Phase 15 deployments must resolve the access gap by one of the following two approaches in the bootstrap seed:**
   >
   > - **Option A (recommended for development/single-tenant):** Set `noEnvironmentPolicy: allow-all` on the default tenant via the bootstrap seed `rbacConfig` field. This grants all authenticated users in the tenant unrestricted access to all tenant-owned runtimes with no environment membership required. Do not use this in production multi-tenant deployments (see the security warning in [Section 4.2](04_system-components.md#42-session-manager)).
   > - **Option B (recommended for multi-tenant/production pre-Phase 15):** Seed at least one environment that includes all initial users as members (using the `environments` array in the bootstrap seed). Users without environment membership will still be denied. Any user not covered by an environment must be added manually until Phase 15 introduces full environment management.
   >
   > Failure to apply one of these options results in all regular users (`user` platform role) receiving `403 FORBIDDEN` on all runtime access attempts from Phase 5 onward. `platform-admin` and `tenant-admin` roles are not affected because their RBAC allows direct admin API access independent of `noEnvironmentPolicy`.

   The chart ships with a commented-out example seed configuration for a complete deployment with the echo runtime, one pool of 2 warm pods, and the default tenant.

5. **Upsert semantics — full specification.** Every resource type applied by `lenny-ctl bootstrap` uses upsert semantics based on the resource's `name` field (or `id` for tenants). The upsert rules are:

   | Condition | Default behavior (`--force-update` absent) | With `--force-update` |
   |---|---|---|
   | Resource does not exist | **Create** — full resource is created from the seed file. Exit code: 0. | Same — create. |
   | Resource exists with identical fields | **No-op** — resource is left unchanged. Exit code: 0. Logged at `INFO` level: `"resource <type>/<name>: no changes"`. | Same — no-op. |
   | Resource exists with differing fields | **Skip** — resource is left unchanged. Exit code: 0. Logged at `WARN` level: `"resource <type>/<name>: exists with differing fields; skipping (use --force-update to overwrite)"`. The `details.conflictingFields` list is emitted in the log. | **Update** — full resource is replaced with the seed file definition using a PUT (with `If-Match: *` to accept any current version). Exit code: 0. |
   | Resource exists and `--force-update` would overwrite a security-critical field (e.g., tenant `id`, runtime `isolationProfile`) | **Error** — operation is blocked regardless of `--force-update`. Exit code: 1. | **Error** — blocked. |
   | Tenant entry whose `id` is the reserved `platform` ([Section 10.2](10_gateway-internals.md#102-authentication)), or that names an existing tenant in the `deleting` or `deleted` state ([Section 12.8](12_storage-architecture.md#128-compliance-interfaces) **Tenant deletion lifecycle**) | **Error** — no tenant is created or changed. Exit code: 2, or 1 when no entry succeeds. | **Error** — blocked. |

   Running the bootstrap Job twice on a clean cluster is safe (second run is a complete no-op). Running `helm upgrade` with changed bootstrap values uses the skip-by-default behavior — operators must explicitly pass `--force-update` to apply changed seed values to already-existing resources.

6. **Initial admin credential — Kubernetes Secret handling.** The bootstrap Job creates an initial `platform-admin` user (username: `lenny-admin`) with a generated API token. The token is written to a Kubernetes Secret `lenny-system/lenny-admin-token` with the following properties:

   - **Created by the bootstrap Job** using `kubectl create secret` with `--dry-run=client -o yaml | kubectl apply -f -`, which is idempotent: if the Secret already exists (re-run scenario), the `apply` is a no-op. The token is **not regenerated** on re-run — the existing Secret's token is preserved. This ensures that existing integrations (CI pipelines, dashboards) do not break on `helm upgrade`.
   - **Secret shape:**
     ```yaml
     apiVersion: v1
     kind: Secret
     metadata:
       name: lenny-admin-token
       namespace: lenny-system
       labels:
         app.kubernetes.io/managed-by: lenny-bootstrap
     type: Opaque
     data:
       token: <base64-encoded API token>
       created_at: <base64-encoded RFC3339 timestamp>
     ```
   - **Rotation procedure:** To rotate the initial admin token: (1) the operator runs `lenny-ctl admin users rotate-token --user lenny-admin`, which calls the dedicated `POST /v1/admin/users/{user}/rotate-token` route on the gateway; (2) the gateway mints the new token in process, records it, patches the `lenny-admin-token` Secret with the new token value, and then durably revokes the prior token — the CLI does not mint the token or patch the Secret; (3) the old token is immediately invalidated (not a grace period). Any systems using the old token must be updated to read from the Secret.
   - **First-use prompt:** `lenny-ctl bootstrap` prints a post-run message: `"Initial admin token written to Secret lenny-system/lenny-admin-token. Retrieve with: kubectl get secret lenny-admin-token -n lenny-system -o jsonpath='{.data.token}' | base64 -d"`. This is printed only on the first run (when the Secret is newly created); re-runs print `"Admin token Secret already exists — no changes."`.
   - **Security note:** The `lenny-admin-token` Secret is accessible to any principal with `get` access to Secrets in `lenny-system`. RBAC for this namespace must restrict Secret access appropriately (see [Section 17.2](#172-namespace-layout) for namespace RBAC configuration). The bootstrap Job's ServiceAccount has `create`/`get`/`patch` on Secrets in `lenny-system` but no broader access.

7. **Build sequence integration.** The bootstrap Job is part of Phase 4.5 (Admin API foundation) — it depends on the admin API endpoints being available.

**Preflight validation: `lenny-preflight` Job.** Missing or misconfigured infrastructure dependencies (wrong PgBouncer pool mode, absent CNI plugin, missing RuntimeClasses) cause cryptic failures that are difficult to diagnose after installation. The Helm chart includes a `lenny-preflight` Job (`helm.sh/hook: pre-install,pre-upgrade`, `helm.sh/hook-weight: "-10"`) that validates all infrastructure prerequisites before any Lenny component is deployed. The Job runs to completion and blocks the install/upgrade if any check fails.

#### Checks performed

| Check                                 | Validation                                                                                                                                                                                                                                                                                   | Failure Message                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Postgres connectivity                 | Connect to `postgres.connectionString`, execute `SELECT 1`                                                                                                                                                                                                                                   | `Postgres unreachable at <DSN>`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| Postgres version                      | Verify server version ≥ 14                                                                                                                                                                                                                                                                   | `Postgres version <ver> unsupported; minimum 14 required`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| PgBouncer pool mode                   | Query PgBouncer `SHOW CONFIG` and verify `pool_mode = transaction`                                                                                                                                                                                                                           | `PgBouncer pool_mode is '<mode>'; must be 'transaction' for RLS enforcement (Section 12.3)`                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| PgBouncer connect_query               | Verify `connect_query` contains `SET app.current_tenant` sentinel                                                                                                                                                                                                                            | `PgBouncer connect_query missing tenant sentinel; see Section 12.3`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| Cloud-managed pooler sentinel defense | When `postgres.connectionPooler = external`: connect to Postgres, verify the per-transaction tenant validation trigger exists on tenant-scoped tables (query `pg_trigger` for the `lenny_tenant_guard` trigger). If absent, fail.                                                            | `Cloud-managed pooler detected but per-transaction tenant validation trigger 'lenny_tenant_guard' not found; required because cloud-managed proxies cannot enforce the __unset__ sentinel via connect_query — see Section 12.3`                                                                                                                                                                                                                                                                                                                                          |
| Billing/audit trigger enabled         | Query `pg_trigger` for `lenny_billing_immutability` and `lenny_audit_immutability` and verify `tgenabled != 'D'` (not disabled). A superuser can `ALTER TABLE ... DISABLE TRIGGER` to bypass immutability controls without revoking grants. | `Integrity trigger '<name>' is disabled (tgenabled=D) on table '<table>'. A superuser has bypassed billing/audit immutability controls. Re-enable with: ALTER TABLE <table> ENABLE TRIGGER <name>; and investigate (Section 11.2.1, 11.7).` |
| Redis connectivity                    | Connect to `redis.connectionString`, execute `PING`                                                                                                                                                                                                                                          | `Redis unreachable at <DSN>`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Redis AUTH / TLS                      | Verify AUTH succeeds and TLS handshake completes                                                                                                                                                                                                                                             | `Redis AUTH or TLS failed; both are required (Section 12.4)`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| MinIO connectivity                    | Connect to `minio.endpoint`, verify bucket access                                                                                                                                                                                                                                            | `MinIO unreachable at <endpoint>`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| MinIO encryption                      | Verify server-side encryption is enabled on the target bucket                                                                                                                                                                                                                                | `MinIO SSE not enabled; required for production (Section 12.5)`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| Cloud object storage lifecycle rules  | When `objectStorage.provider` is `s3`, `gcs`, or `azure`: verify (a) bucket versioning is enabled and (b) lifecycle rules exist that expire noncurrent versions within ≤ 7 days and expire delete markers (S3/S3-compatible) within ≤ 7 days. Uses provider SDK calls: S3 `GetBucketVersioning` + `GetBucketLifecycleConfiguration`; GCS `storage.buckets.get` (lifecycle field); Azure `BlobServiceProperties.IsVersioningEnabled` + `ManagementPolicy` GET. Skipped when `objectStorage.provider = minio` (MinIO lifecycle is configured by the post-install Job). | `Cloud object storage bucket '<bucket>' is missing required lifecycle rules: <detail>. Configure versioning and lifecycle rules before installing Lenny — see Section 17.9 (Cloud Object Storage Lifecycle Requirements).` |
| RuntimeClasses                        | For each pool in `.Values.bootstrap.pools`, verify the referenced `RuntimeClass` exists in the cluster                                                                                                                                                                                                 | `RuntimeClass '<name>' not found; required by pool '<pool>'`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Agent-sandbox CRDs                    | Verify all four `agent-sandbox` CRDs are installed and at the expected API version: `podsets.lenny.dev`, `agentpods.lenny.dev`, `podclaims.lenny.dev`. For each CRD, checks: (a) CRD exists in the cluster, (b) `spec.versions[*].name` includes the expected version from `charts/lenny/crds/`. A deployment that omits the CRD apply step fails here with a clear error rather than opaque reconciliation errors later. | `agent-sandbox CRD '<name>' not found — apply CRDs before installing Lenny (kubectl apply -f charts/lenny/crds/)` / `CRD '<name>' missing version '<ver>' — CRDs are stale; apply updated CRDs before running helm upgrade` |
| cert-manager                          | Verify cert-manager CRDs (`certificates.cert-manager.io`) are installed and the configured `ClusterIssuer` is Ready                                                                                                                                                                          | `cert-manager not found or ClusterIssuer '<name>' not Ready`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| OTLP TLS handshake (`otlp-tls`) (OTLP-068) | When `observability.otlpEndpoint` is set AND `observability.otlpTlsEnabled: true`: open a TCP connection to the configured endpoint, perform a TLS 1.2+ handshake using the cluster trust bundle plus any deployer-supplied CA (`observability.otlpCaBundle`), and verify the server certificate's SAN covers the endpoint hostname. Fail-closed if the handshake cannot complete or the SAN does not match. Additionally fail if `observability.otlpEndpoint` begins with `http://` while TLS is enabled. Skipped in dev mode. When `observability.otlpTlsEnabled: false`, additionally verify that the `observability.acknowledgeOtlpPlaintext: true` guard is present outside dev mode (mirrors the chart-level `required` guard; fails with the same message if unset). | `OTLP TLS handshake to '<endpoint>' failed: <error>. Trace payloads expose tenant/session metadata; TLS is required (Section 13.2, OTLP-068). Re-point `observability.otlpEndpoint` at a TLS-terminating collector, or set `observability.otlpTlsEnabled: false` with `acknowledgeOtlpPlaintext: true` in dev only.` |
| Ops admin-API TLS handshake (`ops-admin-tls`) (NET-070) | When `ops.tls.internalEnabled: true` (default in non-dev profiles): open a TCP connection to the gateway's internal TLS port (`{{ .Values.gateway.internalTLSPort }}`, default 8443) via the `lenny-gateway` ClusterIP Service, perform a TLS 1.2+ handshake using the cluster trust bundle plus any deployer-supplied CA (`ops.tls.caBundleConfigMap`), and verify the server certificate's SAN covers the ClusterIP hostname. Fail-closed if the handshake cannot complete or the SAN does not match. Additionally fail if `ops.gateway.url` begins with `http://` while `internalEnabled: true`. Skipped in dev mode. When `ops.tls.internalEnabled: false`, additionally verify that the `ops.acknowledgePlaintextAdminAPI: true` guard is present outside dev mode (mirrors the chart-level `required` guard; fails with the same message if unset) — mirrors the `otlp-tls` plaintext-acknowledgment pattern. Symmetric with `otlp-tls` above (NET-070 parity with OTLP-068). | `lenny-ops admin-API TLS handshake to 'lenny-gateway:<port>' failed: <error>. The admin-API link carries platform-admin JWTs and admin payloads; TLS is required (Section 25.4 "TLS", NET-070). Re-verify `ops.tls.certSecretName` points at a cert-manager-issued certificate with a SAN covering 'lenny-gateway', or set `ops.tls.internalEnabled: false` with `ops.acknowledgePlaintextAdminAPI: true` in dev only.` |
| CNI NetworkPolicy support             | Create and delete a test `NetworkPolicy` in the target namespace to verify the CNI plugin supports NetworkPolicy enforcement                                                                                                                                                                 | `CNI plugin does not support NetworkPolicy; install Calico, Cilium, or enable Calico in policy-only mode alongside your cloud CNI — required for agent pod isolation (Section 13.2)`                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Namespace ResourceQuota               | Verify each agent namespace has a `ResourceQuota` and that the quota's pod limit ≥ sum of `minWarm` for pools targeting that namespace                                                                                                                                                       | `ResourceQuota in namespace '<ns>' allows <n> pods but configured pools require at least <m>; increase agentNamespaces[].resourceQuota.pods`                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Namespace LimitRange                  | Verify each agent namespace has a `LimitRange` with default container resource requests                                                                                                                                                                                                      | `LimitRange missing in namespace '<ns>'; required to prevent BestEffort pods (Section 17.2)`                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Kubernetes version                    | Verify server version ≥ 1.27 (minimum for required API features)                                                                                                                                                                                                                             | `Kubernetes version <ver> unsupported; minimum 1.27 required`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| StorageRouter region coverage         | For each region declared in `storage.regions`, verify that Postgres, MinIO, and Redis endpoints are reachable and that at least one pool carries a matching `region` label. When `storage.regions` is non-empty, verify every tenant with a `dataResidencyRegion` maps to a declared region. | `StorageRouter region '<region>' has no reachable <backend> endpoint` / `Tenant '<name>' references dataResidencyRegion '<region>' which is not declared in storage.regions`                                                                                                                                                                                                                                                                                                                                                                                             |
| Legal-hold escrow per-region coverage | When `features.compliance: true`: for each region declared in `storage.regions`, verify that `storage.regions.<region>.legalHoldEscrow.{endpoint, bucket, kmsKeyId, escrowKekId}` is fully populated (no empty scalars) and that the escrow bucket endpoint is reachable and the escrow KMS key is resolvable. When `storage.regions` is empty (single-region deployment), verify `storage.legalHoldEscrowDefault.{endpoint, bucket, kmsKeyId}` is fully populated instead. Fail-closed: any missing field or unreachable endpoint aborts the install/upgrade, matching the `LEGAL_HOLD_ESCROW_REGION_UNRESOLVABLE` runtime failure mode (CMP-054). | `CONFIG_INVALID: storage.regions.<region>.legalHoldEscrow incomplete — field '<field>' is empty or endpoint/KMS unreachable. Required for Phase 3.5 of tenant force-delete lifecycle (Section 12.8). Fail-closed mirror of backup/artifact-replication per-region coverage.` / `CONFIG_INVALID: storage.legalHoldEscrowDefault incomplete in single-region deployment — configure the escrow endpoint, bucket, and KMS key before install.` |
| kube-apiserver CIDR                   | Resolve the `kubernetes.default` Service ClusterIP (via `KUBERNETES_SERVICE_HOST` env var or `kubectl get svc kubernetes -n default`) and verify it falls within `{{ .Values.kubeApiServerCIDR }}`. A wrong value silently breaks gateway egress to the control plane under the `lenny-system` default-deny NetworkPolicy ([Section 13.2](13_security-model.md#132-network-isolation)). Note: this check validates `kubeApiServerCIDR` (used for gateway egress) only. Webhook ingress is governed by `webhookIngressCIDR` (default `0.0.0.0/0`) which requires no validation — any non-empty value is accepted; omitting it falls back to the default. | `kubeApiServerCIDR '<configured>' does not contain the kube-apiserver Service ClusterIP '<actual>'. Gateway egress to the control plane will fail under default-deny NetworkPolicy (Section 13.2). Correct this value with: kubectl get svc kubernetes -n default -o jsonpath='{.spec.clusterIP}'` |
| Internet egress CIDR exclusions       | When any pool uses `egressProfile: internet`: read actual cluster pod and service CIDRs (from node `spec.podCIDR` aggregation and `kubernetes` Service ClusterIP), compare against `egressCIDRs.excludeClusterPodCIDR` and `egressCIDRs.excludeClusterServiceCIDR` Helm values. Fail if either is missing or does not match the cluster's actual CIDRs. | `internet egress CIDR exclusion mismatch: excludeClusterPodCIDR is '<configured>' but cluster reports '<actual>'. Re-run with the correct CIDR to prevent lateral movement (Section 13.2)` |
| Gateway/lenny-ops private-range parity | Parse the rendered `allow-gateway-egress-llm-upstream` NetworkPolicy (§13.2) and the `lenny-ops-egress` NetworkPolicy (§25.4). Assert that every entry in `egressCIDRs.excludePrivate` appears (as an exact string) in both rules' `except` block on the **same-family** `ipBlock` peer (IPv4 entries on the `0.0.0.0/0` peer, IPv6 entries on the `::/0` peer — per NET-062, each rule emits two parallel `ipBlock` peers because K8s NetworkPolicy validation forbids cross-family `except` entries). The two rules are NOT required to be set-equal (gateway legitimately adds cluster pod/service CIDR and IMDS exclusions that do not apply to `lenny-ops-egress`); the check is limited to `excludePrivate` membership on both sides. Guards against future edits that weaken only one of the two SSRF surfaces documented in NET-057. | `SSRF private-range `except` list drift detected: `<cidr>` from `egressCIDRs.excludePrivate` is missing from `<rule_name>`'s `except` block on the `<family>` ipBlock peer. Both `allow-gateway-egress-llm-upstream` (§13.2) and `lenny-ops-egress` (§25.4) MUST render every entry in `egressCIDRs.excludePrivate` into the same-family peer (NET-057, NET-062). Re-run helm install/upgrade after reconciling the values.` |
| NetworkPolicy ipBlock family parity | Enumerate every `ipBlock` in every Lenny-rendered NetworkPolicy and assert that each entry in `except` shares the address family of the enclosing `cidr` (IPv4 entries only on `0.0.0.0/0`-rooted blocks, IPv6 entries only on `::/0`-rooted blocks). Kubernetes `NetworkPolicySpec.egress[].to[].ipBlock` requires per-block family uniformity; strict CNIs (Cilium, Calico) reject cross-family manifests at admission, while lenient CNIs silently drop the off-family entries and admit the manifest, producing a silent SSRF hole (NET-062). Fail-closed is required because the lenient-CNI outcome is the more dangerous one. | `NetworkPolicy `<name>` contains an `ipBlock` whose `cidr: <cidr>` is IPv4 but `except` entry `<except_cidr>` is IPv6 (or vice versa). Kubernetes NetworkPolicy requires each ipBlock's `except` entries to share the enclosing `cidr`'s address family (NET-062). Split the rule into two parallel `ipBlock` peers, one per family, with family-matching `except` entries on each.` |
| NetworkPolicy DNS `podSelector` parity (NET-067) | Enumerate every Lenny-rendered NetworkPolicy egress rule whose `ports` list contains UDP/53 or TCP/53. For each such rule, assert that every peer in the `to:` list pairs a `namespaceSelector` with a destination `podSelector` matching a concrete DNS-server label (`k8s-app: kube-dns` for `kube-system` CoreDNS; `lenny.dev/component: coredns` for the dedicated `lenny-system` CoreDNS). A namespace-only selector resolves to every pod in the target namespace — `kube-system` hosts dozens of system pods (metrics-server, kube-proxy, CSI drivers, cloud-provider controllers), any of which becomes reachable on UDP/TCP 53 without a pod selector. Fail-closed at install/upgrade. | `NetworkPolicy `<name>` has a DNS egress rule (UDP/TCP 53) whose peer omits a destination `podSelector`. DNS egress without a pod selector is a policy violation (NET-067): pair `namespaceSelector: { kubernetes.io/metadata.name: kube-system }` with `podSelector: { matchLabels: { k8s-app: kube-dns } }` for the cluster CoreDNS, or `namespaceSelector: { kubernetes.io/metadata.name: lenny-system }` with `podSelector: { matchLabels: { lenny.dev/component: coredns } }` for the dedicated Lenny CoreDNS.` |
| Checkpoint object-store NetworkPolicy parity (NET-071) | Assert that a rendered `allow-pod-egress-objectstore` with an in-cluster arm is paired with a matching MinIO ingress clause admitting agent-namespace pods on the TLS port, and that neither is rendered without the other. Assert that the cloud-managed arm renders a non-empty `objectStorage.egressCIDRs` list. Fail-closed at install/upgrade. |
| Checkpoint T4 default-encryption configuration | For a `gcs` or `azure` backend serving any `workspaceTier: T4` tenant, assert that the deployment declares the per-tenant bucket CMEK (GCS) or the container default encryption scope with override prevention (Azure) that the presigned `PUT` cannot sign per-request (§12). Fail-closed at install/upgrade, because the mint issues no encryption header on these backends and cannot fail closed at request time. |
| etcd Secret encryption (warning)      | In production mode ([§17.9.1](#1791-composition-dimensions)): emit a non-blocking preflight warning that etcd encryption at rest for Kubernetes Secrets cannot be verified programmatically by the preflight Job (it lacks etcd access).                                                                                      | `WARNING: Kubernetes does not encrypt Secrets in etcd by default. Credential pool API keys stored in Kubernetes Secrets (secretRef) are readable in plaintext from etcd snapshots or backups unless EncryptionConfiguration is enabled. Production deployments MUST configure EncryptionConfiguration with aescbc/aesgcm/kms for the 'secrets' resource type. Cloud-managed clusters: enable envelope encryption via AWS KMS (EKS), GCP Cloud KMS (GKE), or Azure Key Vault (AKS). Self-managed clusters: verify with 'etcdctl get /registry/secrets/<credentials namespace>/<name> \| hexdump'. See Section 4.9.` |
| Node disk encryption (warning)        | In production mode ([§17.9.1](#1791-composition-dimensions)): emit a non-blocking preflight warning that node-level disk encryption cannot be verified programmatically.                                                                                                                                                      | `WARNING: Node-level disk encryption (LUKS/dm-crypt or cloud-provider encrypted volumes) is required for production deployments (Section 6.4) but cannot be verified by Lenny — it depends on the underlying node pool configuration. Verify manually: AWS (EBS encryption on launch template), GCP (CMEK or default encryption on boot/scratch disks), Azure (SSE on managed disks). For T4 workloads, use Kata or gVisor isolation profiles with encrypted scratch volumes.`                                                                                           |
| T4 node isolation webhook             | When `features.compliance: true`: verify that the `lenny-t4-node-isolation` `ValidatingWebhookConfiguration` exists and that its `caBundle` field is non-empty. When `features.compliance: false` (Phase 3.5 through Phase 8), this check is skipped because the webhook is not rendered (see [§17.2](#172-namespace-layout) "Feature-gated chart inventory"). When any pool references a T4 Runtime and the webhook is absent or misconfigured, T4 pods may be admitted to shared nodes.                                   | `lenny-t4-node-isolation ValidatingWebhookConfiguration not found or caBundle empty; required for T4 dedicated-node enforcement (Section 6.4)`                                                                                                                                                                                                                                                                                                                                                                                                                           |
| Drain-readiness webhook               | When `features.drainReadiness: true`: verify that the `lenny-drain-readiness` `ValidatingWebhookConfiguration` exists and that its `caBundle` field is non-empty. When `features.drainReadiness: false` (Phase 3.5 through Phase 5.8), this check is skipped because the webhook is not rendered (see [§17.2](#172-namespace-layout) "Feature-gated chart inventory"). When the webhook is absent or misconfigured, node drains will not check MinIO health before pod eviction.                                                        | `lenny-drain-readiness ValidatingWebhookConfiguration not found or caBundle empty; required for pre-drain MinIO health check (Section 12.5)`                                                                                                                                                                                                                                                                                                                                                                                                                             |
| Admission webhook inventory           | Enumerate deployed `ValidatingWebhookConfiguration` resources and `CustomResourceDefinition.spec.conversion.webhook` endpoints in the cluster. Verify the expected set is present; the expected set is composed at preflight render time from the three chart feature flags `features.llmProxy`, `features.drainReadiness`, and `features.compliance` per the [§17.2](#172-namespace-layout) "Feature-gated chart inventory" rule — baseline entries `lenny-label-immutability`, `lenny-podclaim-guard`, `lenny-pool-config-validator`, the `lenny-crd-conversion` conversion webhook for each Lenny CRD, and `lenny-ephemeral-container-cred-guard` are always expected (the five-entry Phase 3.5 baseline per [§17.2 ](#172-namespace-layout)); `lenny-direct-mode-isolation` is added iff `features.llmProxy`, `lenny-drain-readiness` iff `features.drainReadiness`, and `lenny-data-residency-validator` + `lenny-t4-node-isolation` iff `features.compliance`. For each present `ValidatingWebhookConfiguration`, additionally verify `failurePolicy: Fail` and a non-empty `caBundle`. Fail-closed: any missing entry aborts the install. This prevents chart-author omissions (a webhook dropped from `templates/admission-policies/`) from shipping silently and producing fail-open gaps at runtime, while also allowing pre-Phase-13 chart slices to install cleanly because the expected set tracks the rendered set exactly. See [§17.2](#172-namespace-layout). | `expected ValidatingWebhookConfiguration '<name>' not found; chart-rendered webhook is missing — re-render with the current chart or run 'helm template' and diff against the expected set (Section 17.2 admission-policies enumeration and Feature-gated chart inventory)` / `ValidatingWebhookConfiguration '<name>' has failurePolicy='<value>'; expected 'Fail' for fail-closed behavior` |
| Phase-stamp consistency (KIN-028) | Read the `lenny-deployment-phase-stamp` ConfigMap in `{Release.Namespace}` (the append-only phase-stamp per [§17.2](#172-namespace-layout) "Feature-flag downgrade enforcement"); for every flag with `enabled: true` recorded in the phase-stamp, assert that the Job's injected `features.<flag>` value is `true`, unless `acceptFeatureFlagDowngrade.<flag>: true` is also set (same override as the chart render-time gate). This is the **sole fail-closed downgrade gate for GitOps deployments** (ArgoCD, Flux Helm Controller) because those pipelines render via `helm template`, under which Helm's `lookup` function returns an empty map and the chart-level render-time guard is a no-op. In the `helm install` / `helm upgrade` code path the check additionally catches (a) the narrow race where the phase-stamp ConfigMap was deleted between render and apply (so the render-time `lookup` saw no ConfigMap) and (b) any out-of-band mutation between render and preflight execution. Symmetric with the chart-level `PHASE_STAMP_FEATURE_FLAG_DOWNGRADE` error and closes the iter7 KIN-028 enforcement gap. The Job ignores the phase-stamp entirely on the first install (when the ConfigMap does not exist) — this is the only case in which a `false → true → false` trajectory can be undetected, and by definition the first install is not a downgrade. | `PREFLIGHT_PHASE_STAMP_MISMATCH: flag '<flag>' is recorded as enabled in lenny-deployment-phase-stamp (enabledAt=<ts>) but the incoming values render it as disabled without acceptFeatureFlagDowngrade.<flag>=true. Re-enable the flag or pass --set acceptFeatureFlagDowngrade.<flag>=true to acknowledge the degraded admission-plane posture (Section 17.2 Feature-flag downgrade enforcement).` |
| SIEM endpoint (warning)               | When the deployment runs in production mode ([§17.9.1](#1791-composition-dimensions)) and `audit.siem.endpoint` is not set: emit a non-blocking preflight warning.                                                                                                                                                                                     | `WARNING: audit.siem.endpoint is not configured. Audit logs will be stored in Postgres only. A database superuser can bypass INSERT-only grants. This deployment does not meet compliance-grade audit integrity requirements (SOC2 CC7.2, FedRAMP AU-9, HIPAA §164.312(b)). Configure audit.siem.endpoint before using for regulated workloads (Section 11.7).`                                                                                                                                                                                                          |
| Prometheus reachability               | Verify a Prometheus-compatible endpoint is reachable at `ops.prometheus.url`. Tier-specific severity: INFO at Tier 1, WARN at Tier 2/3. Non-blocking unless `monitoring.acknowledgeNoPrometheus: true` is set ([§25.4](25_agent-operability.md#254-the-lenny-ops-service)).                                                                                                                                                  | `Prometheus endpoint '<url>' unreachable — lenny-ops will fall back to per-replica fan-out for metrics. Set monitoring.acknowledgeNoPrometheus=true to silence, or configure a Prometheus instance.`                                                                                                                                                                                                                                                                                                                                                                             |
| `lenny-ops-sa` RBAC                   | Verify that the `lenny-ops-sa` ServiceAccount has the RBAC permissions documented in [§25.4](25_agent-operability.md#254-the-lenny-ops-service). Uses `kubectl auth can-i` against each rule in the canonical RBAC table (Lease coordination, Deployment patches, CRD reads, ConfigMap reads, Secret reads for backup credentials, Job create/watch). Unconditional from Phase 3.5 onward, per the [§17.8.5](#1785-mandatory-lenny-ops-deployment) mandatory-`lenny-ops` contract — there is no `features.ops` flag because chart validation rejects any attempt to disable `lenny-ops`, so this check fires on every preflight run. | `ServiceAccount lenny-ops-sa is missing required permissions: <rules>. Re-render the chart or apply the Role/ClusterRole templates in deploy/helm/lenny/templates/ops/rbac.yaml`                                                                                                                                                                                                                                                                                                                                                                                              |
| `ops.ingress` ClusterIssuer (warning) | When `ops.ingress` has the `cert-manager.io/cluster-issuer` annotation set: verify the referenced ClusterIssuer exists. Non-blocking warning if missing.                                                                                                                                    | `WARNING: ops.ingress references ClusterIssuer '<name>' which was not found. Lenny-ops will run without TLS until this is corrected.`                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| Monitoring namespace (warning)        | Verify the `monitoring.namespace` exists and contains at least one Prometheus pod matching `monitoring.podLabel`. Non-blocking warning; informational so operators know whether the Helm-rendered `ServiceMonitor` / `PodMonitor` will be picked up.                                         | `WARNING: namespace '<ns>' does not contain a Prometheus pod matching label '<label>'. The rendered PodMonitor/ServiceMonitor may not be discovered by your monitoring stack.`                                                                                                                                                                                                                                                                                                                                                                                                          |
| SPIFFE trust domain uniqueness (NET-064) | Enumerate the `lenny.dev/spiffe-trust-domain` annotation on every existing `lenny-gateway` Deployment in the target cluster and verify the value under installation is absent from that set. Fail-closed: collision aborts the install. Paired with the chart's `required` guard on `global.spiffeTrustDomain` so an unset value fails at templating and a set-but-duplicate value fails at preflight (see [§10.3](10_gateway-internals.md#103-mtls-pki)). | `global.spiffeTrustDomain '<value>' is already in use by Lenny Deployment '<ns>/<name>'. Two deployments sharing a trust domain have overlapping SPIFFE URIs, enabling cross-deployment pod impersonation. Choose a deployment-unique value (e.g. 'lenny-<cluster>-<namespace>') — see Section 10.3 (NET-064).` |
| SA token audience uniqueness (NET-064)   | Enumerate the `lenny.dev/sa-token-audience` annotation on every existing `lenny-gateway` Deployment in the target cluster and verify the value under installation is absent from that set. Fail-closed: collision aborts the install. Paired with the chart's `required` guard on `global.saTokenAudience` so an unset value fails at templating and a set-but-duplicate value fails at preflight (see [§10.3](10_gateway-internals.md#103-mtls-pki)). | `global.saTokenAudience '<value>' is already in use by Lenny Deployment '<ns>/<name>'. A shared audience allows SA tokens minted for one deployment's gateway to be accepted by another's, enabling cross-deployment token replay. Choose a deployment-unique value (e.g. 'lenny-gateway-<cluster>') — see Section 10.3 (NET-064).` |
| `playground.devTenantId` format and presence | When `playground.enabled: true`: (a) verify `playground.devTenantId` (if set) matches `^[a-zA-Z0-9_-]{1,128}$` — mirrors the canonical `tenant_id` regex at [§10.2](10_gateway-internals.md#102-authentication) so the format gate is a single source of truth across OIDC-claim extraction, admin-API tenant creation, and the playground Helm value; (b) when `playground.authMode: dev`, verify the value is non-empty (the JSON Schema cannot express the `authMode == dev ⇒ devTenantId set` cross-field conditional, so preflight is the install-time fail-fast layer); (c) when `playground.authMode: dev` **and** `auth.multiTenant: true`, reject `playground.devTenantId: default` while more than one tenant is seeded in `bootstrap.tenants` (matches the Helm-validate rule in [§27.3](27_web-playground.md#273-authentication)). Runs in all modes (including `global.devMode: true`) because it catches operator typos that otherwise manifest only as gateway `CrashLoopBackOff` with `LENNY_PLAYGROUND_DEV_TENANT_INVALID` / `LENNY_PLAYGROUND_DEV_TENANT_REQUIRED` after `helm install` appears to succeed. Also triggers under `helm install --dry-run` / `lenny-ctl values validate` so GitOps pipelines fail at template time rather than at pod startup. | `playground.devTenantId '<value>' does not match required format '^[a-zA-Z0-9_-]{1,128}$' (Section 27.2, 10.2). Correct the value before re-running helm install.` / `playground.authMode=dev requires playground.devTenantId to be set (Section 27.3). Add playground.devTenantId to values.yaml.` / `playground.authMode=dev with auth.multiTenant=true requires an explicit playground.devTenantId (not 'default') when multiple tenants are seeded; chose one of: <tenant-id-list> (Section 27.3).` |
| `playground.apiKeyMode` (warning) | When `playground.enabled: true` **and** `playground.authMode: apiKey` **and** `global.devMode: false` **and** `playground.acknowledgeApiKeyMode: false`: emit a non-blocking `WARNING`. Rationale: `apiKey` mode ships a bearer-token paste form as its primary UX, which is operationally similar to a credential-phishing web form; operators SHOULD prefer `authMode=oidc` for human-user access ([§27.3](27_web-playground.md#273-authentication), [§27.9](27_web-playground.md#279-security-considerations)). Mirrors the acknowledgement pattern for `monitoring.acknowledgeNoPrometheus` ([§25.4](25_agent-operability.md#254-the-lenny-ops-service)). Non-blocking because `apiKey` is a legitimate production mode for operator-driven / headless workflows post-iter3; the check exists so the operator explicitly acknowledges the human-user phishing-surface tradeoff rather than silently defaulting into it. | `WARNING: playground.authMode=apiKey ships a bearer-token paste form — a standard phishing surface when presented to human users. Prefer playground.authMode=oidc for human-user access (Section 27.3, 27.9). To acknowledge this posture and silence the warning, set playground.acknowledgeApiKeyMode=true in Helm values. Alternatively, set playground.enabled=false or switch to playground.authMode=oidc.` |

**Behavior:**

- **Exit code 0:** All checks passed — Helm proceeds with installation.
- **Exit code 1:** One or more checks failed — Helm aborts. The Job logs each failed check with the failure message and a reference to the relevant spec section.
- **Warnings (non-blocking):** Checks that detect suboptimal but functional configurations (e.g., MinIO without erasure coding, Redis Sentinel with fewer than 3 sentinels, absent SIEM endpoint) log warnings but do not block installation.
- **`--skip-preflight`:** Deployers can disable preflight validation by setting `preflight.enabled: false` in Helm values. This is intended for air-gapped or constrained environments where the Job cannot reach all backends at install time. A warning is logged: `"Preflight validation skipped — infrastructure misconfigurations may cause runtime failures."`
- **Dev mode:** When `global.devMode: true`, the preflight Job skips checks for MinIO encryption, cert-manager, CNI NetworkPolicy support, and PgBouncer (since dev mode uses embedded stores). Only Postgres and Redis connectivity are validated in Compose Mode; Source Mode (`make run`) skips preflight entirely.
- **Timeout:** The Job has a `activeDeadlineSeconds: 120`. If infrastructure is slow to respond, the deployer can increase this via `preflight.timeoutSeconds` in Helm values.
- **Idempotent:** Safe to re-run on `helm upgrade` — all checks are read-only (except the ephemeral NetworkPolicy create/delete test, which cleans up after itself).

**CLI equivalent:** `lenny-ctl preflight --config <values.yaml>` runs the same checks outside of Helm for pre-deployment validation in CI pipelines or manual verification.

**Local dev:** A `docker-compose.yml` is provided as described in [Section 17.4](#174-local-development-mode-lenny-dev). The `make run` target automatically applies the bootstrap seed with the echo runtime and default tenant.

**GitOps:** The Helm chart supports `helm template` rendering for ArgoCD/Flux integration. For GitOps workflows, the bootstrap seed values are committed alongside other Helm values and applied on every sync (idempotent by design).

**Day 0 installation walkthrough — empty cluster to first echo session.** The following is the minimum sequential procedure for a functional Lenny installation. It assumes Kubernetes ≥ 1.27, cert-manager, a CNI with NetworkPolicy support, Postgres ≥ 14, Redis (TLS + AUTH), and MinIO are already provisioned. For local development, use `make run` instead ([Section 17.4](#174-local-development-mode-lenny-dev)) — this walkthrough covers production-style **capacity-Tier 2** installs.

1. **Install CRDs.** CRDs must be applied before the Helm chart:
   ```
   kubectl apply -f https://github.com/lennylabs/lenny/releases/latest/download/crds.yaml
   ```

2. **Create a `values.yaml`.** Minimal annotated example with the echo runtime:
   ```yaml
   global:
     devMode: false               # set true only for local dev (Section 17.4)

   # Infrastructure dependencies — supply your actual DSNs/endpoints
   postgres:
     connectionString: "postgres://lenny:password@pgbouncer:5432/lenny"
   redis:
     connectionString: "rediss://:password@redis:6380"   # rediss:// = TLS
   minio:
     endpoint: "https://minio.example.com"
     bucket: "lenny"
     accessKey: "..."
     secretKey: "..."

   # cert-manager ClusterIssuer to use for mTLS certificates (Section 10.3)
   certManager:
     clusterIssuer: "lenny-selfsigned"

   # kubeApiServerCIDR — must contain the kube-apiserver Service ClusterIP (used for
   # gateway egress NetworkPolicy). Discover with:
   #   kubectl get svc kubernetes -n default -o jsonpath='{.spec.clusterIP}'
   # Use the full service CIDR rather than a /32 (e.g. 10.96.0.0/12 for kubeadm defaults,
   # or the serviceIpv4Cidr from your cloud provider). Validated by lenny-preflight.
   kubeApiServerCIDR: "10.96.0.0/12"   # replace with your cluster's service CIDR

   # webhookIngressCIDR — source CIDR allowed to reach admission webhook pods on TCP 443
   # (i.e., the kube-apiserver egress IP for webhook callbacks). Defaults to 0.0.0.0/0,
   # which is safe within lenny-system's default-deny namespace: no unsolicited traffic
   # can reach webhook pods, and mTLS provides actual caller authentication. Tighten to
   # your control-plane node CIDR or cloud-provider control-plane CIDR if desired.
   # See Section 13.2 (NET-040) for cloud-specific discovery commands.
   # webhookIngressCIDR: "0.0.0.0/0"  # default — omit to use this value

   # Gateway replicas — 1 is sufficient for smoke test; 2+ for HA
   gateway:
     replicas: 1

   # Bootstrap seed: creates the default tenant, echo runtime, and pool on first install.
   # The bootstrap section is the AUTHORITATIVE source for pool definitions — the
   # lenny-bootstrap Job writes pools to Postgres via the admin API, and the
   # PoolScalingController reconciles CRDs from Postgres. Do NOT define a separate
   # top-level `pools` array — it is not consumed by Lenny and would be ignored.
   # CRD-level fields (resources, maxSize) are part of the pool definition in
   # bootstrap.pools and are written through to the CRD by the controller.
   bootstrap:
     enabled: true
     tenant:
       name: "default"
       displayName: "Default Tenant"
     runtimes:
       - name: echo
         type: agent
         image: "ghcr.io/lennylabs/runtime-echo:latest"
         isolationProfile: sandboxed   # gVisor; use 'baseline' for test clusters without gVisor
     pools:
       - name: echo-pool
         runtime: echo
         minWarm: 2
         maxSize: 10
         resources:
           requests: { cpu: "100m", memory: "128Mi" }
           limits:   { cpu: "500m", memory: "256Mi" }
   ```

3. **Run preflight.** Validate all infrastructure prerequisites before installing:
   ```
   lenny-ctl preflight --config values.yaml
   ```
   Fix any reported failures before proceeding. Common first-run issues: wrong `kubeApiServerCIDR`, missing `RuntimeClass` for gVisor, PgBouncer `pool_mode` not set to `transaction`.

4. **Install the Helm chart.**
   ```
   helm repo add lenny https://charts.lenny.dev
   helm install lenny lenny/lenny -n lenny-system --create-namespace -f values.yaml
   ```
   The `lenny-preflight` pre-install Job runs automatically and blocks on failure. The `lenny-bootstrap` post-install Job seeds the default tenant, echo runtime, and pool.

5. **Retrieve the initial admin token.**
   ```
   kubectl get secret lenny-admin-token -n lenny-system \
     -o jsonpath='{.data.token}' | base64 -d
   ```
   Store this token; it is written only once (re-runs are a no-op). Rotate with `lenny-ctl admin users rotate-token --user lenny-admin` after initial setup.

6. **Verify warm pool readiness.** Wait for echo pods to be pre-warmed:
   ```
   lenny-ctl admin pools get echo-pool
   # Expected: warm=2, available=2
   ```

7. **Create a first echo session.**
   ```
   curl -s -X POST https://<gateway>/v1/sessions \
     -H "Authorization: Bearer <admin-token>" \
     -H "Content-Type: application/json" \
     -d '{"runtimeName":"echo","tenantId":"default"}' | jq .sessionId
   ```
   A non-empty `sessionId` confirms the full path from empty cluster to live session is functional.

#### Helm `values.schema.json`

The Lenny Helm chart ships a canonical JSON Schema (Draft 2020-12) describing every documented value at `charts/lenny/values.schema.json`. Helm validates `-f values.yaml` and `--set` inputs against this schema on every `helm install` / `helm upgrade`, rejecting unknown keys, wrong types, and out-of-range values before any Kubernetes resource is applied.

**Generation.** The schema is generated at build time from the Go struct definitions in `pkg/chart/values/` using `invopop/jsonschema` (or an equivalent Go reflection-based generator). The build fails if the committed `values.schema.json` differs from the regenerated output, preventing drift between Go types and the published schema. The same Go structs serve as the source of truth for the `lenny-ctl install` wizard's question engine (below), the `lenny-ctl preflight` config parser, and the OpenAPI-based admin types for `POST /v1/admin/platform/upgrade` ([§25.8](25_agent-operability.md#258-platform-lifecycle-management)).

**IDE integration.** Editors with YAML support (VS Code + Red Hat YAML extension, Neovim + `yamlls`, IntelliJ) auto-complete and validate against the schema when the `values.yaml` file includes the schema reference:

```yaml
# yaml-language-server: $schema=https://schemas.lenny.dev/helm/values/v1.json
```

The schema is served from the Lenny documentation domain at a stable URL, versioned per Lenny release. Deployers who prefer a pinned local reference MAY vendor the schema into their repo.

**`lenny-ctl values validate`.** The CLI exposes a standalone validator ([§24.20](24_lenny-ctl-command-reference.md#2420-installation-wizard)): `lenny-ctl values validate --config values.yaml` exits 0 on success and prints a JSON Schema validation report on failure. This is the recommended check for CI pipelines that render values but do not run `helm install`.

#### Interactive installer (`lenny-ctl install`)

For operators who do not want to hand-write a full `values.yaml`, `lenny-ctl install` provides an interactive installation wizard. It detects cluster capabilities, asks a small number of targeted questions, previews the generated values file, and runs `helm install` on approval.

**Flow.**

1. **Detection phase.** The CLI connects to the target cluster (via current `kubeconfig` context, overridable with `--context`). It probes for: cert-manager CRDs and at least one Ready `ClusterIssuer`; Prometheus Operator CRDs (`ServiceMonitor`, `PrometheusRule`); installed CNI plugin (Calico, Cilium, or other NetworkPolicy-supporting CNI); available `RuntimeClass` objects (gVisor, Kata); Postgres/Redis/MinIO availability via the same probes as `lenny-preflight`; cluster Kubernetes version. Results are presented as a summary before the wizard asks any questions.

2. **Question phase.** The wizard asks a minimum set of questions, with sensible defaults for each:

   | Question                                          | Default / behavior                                                                                 |
   |---------------------------------------------------|----------------------------------------------------------------------------------------------------|
   | Cluster name / release namespace                  | `lenny-system`                                                                                     |
   | Target environment                                | `local` \| `dev` \| `prod` (drives alert thresholds, warm-pool sizes, log verbosity)               |
   | Answer file base                                  | Auto-suggested from detection (e.g., `eks-small-team.yaml` if AWS EKS detected) — see §17.9         |
   | Capacity tier                                     | `tier1` \| `tier2` \| `tier3` — defaults to `tier1` for `local`/`dev`, `tier2` for `prod`          |
   | Gateway domain / TLS strategy                     | `cert-manager` if detected, `bring-your-own` otherwise                                             |
   | Postgres DSN                                      | Prompt for external DSN or opt into embedded mode (`local` profile only)                          |
   | Redis DSN                                         | Same pattern as Postgres                                                                           |
   | Object storage endpoint + credentials             | MinIO defaults for `local`/`dev`; external S3-compatible or cloud-managed for `prod`              |
   | OIDC issuer URL and client ID                     | Optional in `local` (embedded dev OIDC is used); required in `prod`                                |
   | Reference runtimes to install (multi-select)      | All of §26 selected by default; deployer can deselect to minimize image-pull footprint             |

   Each question displays a one-line help string explaining the field and a reference to the relevant spec section. Questions are skipped when their answer is unambiguous from detection (e.g., if only one ClusterIssuer is Ready, no TLS strategy prompt is shown).

   > **Note — independent axes.** `Target environment` (`local` | `dev` | `prod`) and `Capacity tier` (`tier1` | `tier2` | `tier3`) are orthogonal dimensions. Target environment drives alert thresholds, log verbosity, and TLS strictness; capacity tier drives replica counts, warm-pool sizing, and controller rate limiters ([§17.8.2](#1782-capacity-tier-reference)). They compose freely — a `local` environment can run `tier1` sizing, a `prod` environment can run `tier2` or `tier3`, etc. Neither of these labels overlaps with the local-dev modes of [§17.4](#174-local-development-mode-lenny-dev) (Embedded / Source / Compose Mode), which name how the platform is run on a workstation rather than how it is sized or deployed.

3. **Preview phase.** The wizard renders the resulting composite values file — an answer-file base plus a tier preset plus the per-question overrides — to stdout (or `--output-values path.yaml` to write to disk). The operator reviews the file before proceeding.

4. **Preflight.** The wizard runs `lenny-ctl preflight --config <rendered.yaml>` against the target cluster using the same checks as the Helm post-install preflight Job. Any hard failure aborts; warnings are displayed with the option to continue.

5. **Apply phase.** On approval, the wizard runs `helm install lenny lenny/lenny -f <rendered.yaml>`, streams the Helm progress, then runs the `lenny-ctl bootstrap` seed (using the bootstrap values from the composed file) and the standard post-install smoke test (create a session against the `chat` reference runtime — §26.7 — to confirm the full path works end-to-end).

**Non-interactive mode.** `lenny-ctl install --non-interactive --answers=answers.yaml` runs the same flow without prompts. The `answers.yaml` file is a simple key-value mapping of question IDs to answers; the wizard's Go structs serialize to this shape on every interactive run (via `--save-answers`), so operators can capture an interactive session once and replay it in CI/IaC. Example:

```yaml
# answers.yaml — captured from interactive install, replayable
release:
  namespace: lenny-system
  name: lenny
environment: prod
profile: eks-small-team
tier: tier2
domain: lenny.example.com
tls: cert-manager
postgres:
  dsn: "postgres://lenny:${LENNY_PG_PASSWORD}@lenny-pg:5432/lenny"
redis:
  dsn: "rediss://:${LENNY_REDIS_PASSWORD}@lenny-redis:6380"
objectStorage:
  endpoint: "https://s3.us-east-1.amazonaws.com"
  bucket: "acme-lenny-prod"
oidc:
  issuer: "https://auth.example.com"
  clientId: "lenny"
referenceRuntimes: [chat, claude-code, langgraph]
```

Environment-variable interpolation (`${VAR}` syntax) is supported for secret material; values are resolved at render time, never stored in the answer file.

**Airgap / no-network mode.** `lenny-ctl install --offline` skips detection probes that require cluster connectivity beyond reading `kubeconfig`, and uses only defaults and operator-supplied answers. The preflight phase is still run against the target cluster; only the detection phase is affected.

**Relationship to the Helm chart.** The wizard produces a normal `values.yaml`; `helm install` can be run directly from that file at any time. Nothing about the wizard is load-bearing — it is a convenience layer over the chart. Operators who prefer hand-written values retain the full Helm surface.

### 17.7 Operational Runbooks

Lenny must ship with operational runbooks for key failure scenarios as part of the documentation deliverables. The minimum required set:

Each runbook stub below uses a common three-part structure:

- **Trigger** — the alert or symptom that leads an operator to this runbook.
- **Diagnosis** — commands and checks to understand the failure scope.
- **Remediation** — ordered steps to restore service, with rollback guidance.

**Machine-consumable runbook format.** The runbooks below are consumed by both humans and agents. For agent parsing, the structure is formalized in [§25.7](25_agent-operability.md#257-operational-runbooks): each section is delimited by `<!-- access: ... -->` HTML-comment markers (`trigger`, `diagnosis`, `remediation`) and is served as structured JSON at `/v1/admin/runbooks/{name}/steps`. The examples below should be treated as the canonical format — when authoring new runbooks or editing existing ones, add the markers so `/v1/admin/runbooks/*` can parse them without ambiguity. The `issueRunbooks` lookup table maps health-API issue codes to runbook names; the entries for `WARM_POOL_EXHAUSTED`, `WARM_POOL_LOW`, `CREDENTIAL_POOL_EXHAUSTED`, `POSTGRES_UNREACHABLE`, `REDIS_UNREACHABLE`, `MINIO_UNREACHABLE`, `CERT_EXPIRY_IMMINENT`, and `CIRCUIT_BREAKER_OPEN` are required by §25.7 Path B.

---

- **CRD upgrade failure and recovery** (`docs/runbooks/crd-upgrade.md`) — stale CRD detection, recovery procedure, GitOps sync-wave configuration. See [Section 17.6](#176-packaging-and-installation) for the detailed recovery steps.

- **Warm pool exhaustion** (`docs/runbooks/warm-pool-exhaustion.md`)
  - *Trigger:* `WarmPoolLow` / `WarmPoolExhausted` alert fires; `lenny_warmpool_idle_pods` drops to 0 for a pool; session requests return `RUNTIME_UNAVAILABLE`.
  - *Diagnosis:* `kubectl get agentpods -n <agent-ns> -l pool=<pool>` — count pods in `warming` vs `idle` vs `claimed` states. Check `lenny_warmpool_pod_startup_duration_seconds` histogram for elevated pod startup times. Check `lenny_warmpool_warmup_failure_total` for image pull errors or setup command failures. Review PoolScalingController logs: `kubectl logs -l app=lenny-warm-pool-controller --since=10m`.
  - *Remediation:* (1) Emergency scale: `lenny-ctl admin pools set-warm-count --pool <name> --min <N+10>` to force immediate pod creation. (2) If pods are stuck in `warming`, check node resource pressure: `kubectl describe nodes | grep -A5 "Conditions:"` — cordon saturated nodes if needed. (3) If image pull is failing, verify registry credentials and image digest. (4) After service is restored, investigate root cause of pod startup failures and file an incident if recurrence is likely within 24h.

- **Postgres failover** (`docs/runbooks/postgres-failover.md`)
  - *Trigger:* `PostgresReplicationLagHigh` or `SessionStoreUnavailable` alert fires; gateway logs `pq: connection refused` errors.
  - *Diagnosis:* Connect to PgBouncer admin socket: `psql -h <pgbouncer-host> -p 6432 -U pgbouncer pgbouncer -c "SHOW POOLS;"` — verify active connection counts. Check replication lag: `SELECT now() - pg_last_xact_replay_timestamp() AS replication_delay` on the replica. Verify primary health: `SELECT pg_is_in_recovery()` should return `false` on the primary.
  - *Remediation:* (1) If PgBouncer has stale connections to the old primary, reload PgBouncer: `psql -c "RELOAD;" pgbouncer`. (2) Verify the Postgres DSN in Kubernetes Secret `lenny-system/postgres-credentials` points to the new primary (or the load-balanced endpoint). (3) Check PgBouncer pool mode remains `transaction` after failover: `psql -c "SHOW CONFIG;"`. (4) Once connectivity is restored, verify RLS is still active: `SELECT COUNT(*) FROM sessions` with a non-admin user must return only that tenant's rows. (5) Audit for any sessions that may have been lost during the failover window — check `SELECT * FROM sessions WHERE state NOT IN ('completed','failed','cancelled','expired') AND last_checkpoint_at < now() - interval '5 minutes'` and notify affected users.

- **Redis failure and recovery** (`docs/runbooks/redis-failure.md`)
  - *Trigger:* `RedisUnavailable` alert fires; quota enforcement logs switch to fail-open mode; `lenny_quota_redis_fallback_total` counter increments.
  - *Diagnosis:* `redis-cli -h <host> -a <password> --tls PING` — verify Redis reachability. Check Sentinel or Cluster status: `redis-cli CLUSTER INFO` or `redis-cli -p 26379 SENTINEL masters`. Check gateway logs for the fail-open window: `kubectl logs -l app=lenny-gateway --since=5m | grep "redis_unavailable"`.
  - *Remediation:* (1) While Redis is unavailable, the platform operates in fail-open mode with `cached_replica_count` assumption (the gateway uses the last successfully cached gateway replica count, not a hard-coded `1`) — overage exposure is bounded by `lenny_quota_redis_fallback_window` (default 60s). Do not rely on fail-open for more than 5 minutes. (2) If Redis is recoverable, restart the primary or promote a replica. (3) After Redis is restored, trigger quota reconciliation: `lenny-ctl admin quota reconcile --all-tenants` — this re-aggregates in-flight session usage from Postgres into Redis counters, closing any gap from the fail-open window. (4) Review `lenny_quota_redis_fallback_total` counter to quantify overage exposure. Issue billing corrections if any tenant was materially overcharged or undercharged ([Section 11.2.1](11_policy-and-controls.md#1121-billing-event-stream)).

- **Credential pool exhaustion** (`docs/runbooks/credential-pool-exhaustion.md`)
  - *Trigger:* `CredentialPoolExhausted` alert fires; session creation returns `CREDENTIAL_POOL_EXHAUSTED`; `lenny_credential_pool_available` gauge reaches 0.
  - *Diagnosis:* `GET /v1/admin/credential-pools/<name>` — check `availableCount`, `leasedCount`, and `coolingDownCount`. High `coolingDownCount` indicates rate-limit events from the provider. Check `lenny_credential_provider_rate_limit_total` by credential ID to identify hot keys.
  - *Remediation:* (1) If caused by rate limiting, check provider dashboards for rate limit tier. Short-term: extend `cooldownOnRateLimit` to reduce storm. (2) Add credentials: `POST /v1/admin/credential-pools/<name>/credentials` carrying `secretData`, or have a `platform-admin` register a new `secretRef`. (3) If the pool has structural exhaustion (too many concurrent sessions per key), increase `maxConcurrentSessions` if the provider tier allows, or reduce session concurrency via tenant quotas. (4) Rotate any credential that is permanently rate-limited or revoked using the emergency revocation procedure (see emergency credential revocation runbook below).

- **Gateway replica failure** (`docs/runbooks/gateway-replica-failure.md`)
  - *Trigger:* `GatewayNoHealthyReplicas` alert fires; `lenny_gateway_healthy_replicas` drops below tier minimum; stream clients receive connection errors.
  - *Diagnosis:* `kubectl get pods -l app=lenny-gateway -n lenny-system` — identify crashed or `CrashLoopBackOff` pods. `kubectl describe pod <failing-pod>` for OOM, probe failures, or startup errors. Check HPA state: `kubectl get hpa lenny-gateway -n lenny-system`.
  - *Remediation:* (1) If OOM: check `lenny_gateway_memory_bytes` — if consistently near limit, increase memory requests in Helm values and redeploy. (2) If crash-looping on startup, check for CRD schema mismatch (see CRD upgrade runbook). (3) While replicas recover, in-flight streams to the failed replica experience a disconnect — clients must reconnect. Active sessions are not lost (session state is in Postgres/Redis); clients reconnect to a healthy replica and resume the stream. (4) After recovery, verify `lenny_gateway_active_sessions` is consistent with Postgres `SELECT COUNT(*) FROM sessions WHERE state = 'running'`.

- **cert-manager outage** (`docs/runbooks/cert-manager-outage.md`)
  - *Trigger:* `AdmissionWebhookUnavailable` alert or pod certificate rotation failures; `kubectl get certificates -n lenny-system` shows `Ready=False`; warm pool warming stalls because new pods cannot get certificates.
  - *Diagnosis:* `kubectl get pods -n cert-manager` — verify cert-manager is running. `kubectl describe certificate <name> -n lenny-system` for failure reason. Check `kubectl logs -l app=cert-manager -n cert-manager --since=5m` for ACME, DNS, or API errors.
  - *Remediation:* (1) If cert-manager pods are down, restart: `kubectl rollout restart deployment cert-manager -n cert-manager`. (2) If certificates have already expired, warm pool pods cannot receive valid mTLS certs and new pod creation halts — existing running pods are unaffected until their cert TTL expires (default 4h per [Section 17.8.1](#1781-operational-defaults--quick-reference)). Operator has up to 4h to restore cert-manager before session pods begin failing. (3) For emergency manual cert issuance (last resort only), see the cert-manager documentation for `kubectl cert-manager create certificate`. (4) After cert-manager recovers, certificates auto-renew — `kubectl get certificaterequests -n lenny-system` should show `Approved` and `Issued` states within 2 minutes.

- **MinIO failure** (`docs/runbooks/minio-failure.md`)
  - *Trigger:* `MinIOUnavailable` alert fires ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)); workspace upload/download failures; `lenny_artifact_upload_error_total{error_type="minio_unreachable"}` counter increments. Paired signals: `WorkspaceSealStuck` fires if seal-and-export stays in retry beyond `maxWorkspaceSealDurationSeconds` and `CheckpointStorageUnavailable` fires if a checkpoint upload exhausts its retry budget during eviction.
  - *Diagnosis:* `mc admin info <alias>` — check cluster health and erasure set status. `mc admin heal <alias>/lenny-artifacts` — check for healing operations in progress. Review gateway logs for `minio: dial tcp` errors.
  - *Remediation:* (1) Artifact retrieval failures are non-critical for in-flight sessions — sessions continue executing; only artifact upload/download is affected. (2) If MinIO has a quorum of healthy nodes, it is operational — identify and restart the failed node(s). (3) If MinIO is fully unavailable, workspace uploads for new sessions fail with `INTERNAL_ERROR`, and with 503 once the Upload Handler circuit breaker ([Section 4.1](04_system-components.md#41-edge-gateway-replicas)) opens. A session whose uploads completed before the outage fails when its workspace is materialized: at `POST /v1/sessions/{id}/finalize` with the retryable `SESSION_CREATION_FAILED`, or at `POST /v1/sessions/{id}/start` on a concurrent-workspace pool. Inform users that new session creation is degraded. (4) After MinIO recovers, verify bucket access: `mc ls lenny-artifacts/workspaces/` — ensure encryption is still enabled: `mc encrypt info lenny-artifacts`. (5) Sessions that were terminated during the outage may have incomplete artifact uploads — check `SELECT session_id, state FROM sessions WHERE state = 'completed' AND created_at > now() - interval '2 hours'` and verify artifact presence for each.

- **Emergency credential revocation** (`docs/runbooks/credential-revocation.md`) — compromised credential identification, revocation endpoint usage, propagation verification, replacement credential addition. See [Section 4.9](04_system-components.md#49-credential-leasing-service) for the detailed steps.

- **Token Service outage** (`docs/runbooks/token-service-outage.md`)
  - *Trigger:* `TokenServiceUnavailable` alert fires ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)); circuit breaker in open state for > 30s; finalize for credential-requiring pools returns `CREDENTIAL_MATERIALIZATION_ERROR` (the credential lease is materialized at finalize, per §7.1; existing sessions are unaffected until credential lease expiry).
  - *Diagnosis:* (1) Check Token Service pod health: `kubectl get pods -l app=lenny-token-service -n lenny-system` — identify crashed or `CrashLoopBackOff` pods. (2) Inspect recent Token Service logs: `kubectl logs -l app=lenny-token-service -n lenny-system --since=5m` — look for KMS connectivity errors, RBAC denied messages, or OOM kills. (3) Verify KMS reachability from the Token Service pod: `kubectl exec -it <token-service-pod> -n lenny-system -- <kms-health-check>` (command depends on cloud provider). (4) Check the circuit breaker state in gateway metrics: `lenny_gateway_token_service_circuit_state` — value 2 = open. (5) Verify Secret access: `kubectl auth can-i get secrets -n <credentials.namespace> --as=system:serviceaccount:lenny-system:lenny-token-service`, and confirm that the `allow-token-service` NetworkPolicy carries the `kubeApiServerCIDR` egress rule. An RBAC denial or a missing egress rule fails every credential Secret read.
  - *Remediation:* (1) **Existing sessions continue** — sessions holding active leases are unaffected until lease expiry (grace period = lease TTL, typically minutes to hours depending on `credentialLeaseTTL`). Prioritize restoring the Token Service before leases expire to avoid cascading session failures. (2) **Restart the Token Service:** `kubectl rollout restart deployment lenny-token-service -n lenny-system` — resolves transient panics or deadlocks. (3) **KMS unavailability:** If the Token Service cannot reach KMS, verify cloud credentials or IAM role binding for the Token Service ServiceAccount — check IAM event logs for the cloud provider. Restore KMS access before proceeding. (4) **RBAC fix:** If Secret access is denied, run `helm upgrade` to re-render the `lenny-token-service-credentials` Role and its RoleBinding. (5) **After Token Service recovers:** The gateway circuit breaker resets automatically once the Token Service health check succeeds for two consecutive probes (per [Section 11.6](11_policy-and-controls.md#116-circuit-breakers) circuit breaker half-open logic). Verify by checking `lenny_gateway_token_service_circuit_state` returns to 0 (closed). (6) **Assess impact:** Query `SELECT session_id, state FROM sessions WHERE state = 'running' AND created_at > now() - interval '30 minutes'` and verify that sessions created near the outage window are operational — sessions that failed during the window will have `CREDENTIAL_MATERIALIZATION_ERROR` in their termination reason.

- **PgBouncer pool saturation** (`docs/runbooks/pgbouncer-saturation.md`)
  - *Trigger:* `PgBouncerPoolSaturated` alert fires ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)); `cl_waiting_time` exceeds 1s for > 60s (self-managed profile only). Client requests to Postgres are queuing — new sessions and state writes experience elevated latency or timeouts.
  - *Diagnosis:* (1) Connect to the PgBouncer admin socket and inspect pool state: `psql -h <pgbouncer-host> -p 6432 -U pgbouncer pgbouncer -c "SHOW POOLS;"` — check `cl_active`, `cl_waiting`, `sv_active`, and `sv_idle` counts. (2) Compare `cl_active` + `cl_waiting` against `default_pool_size` to confirm saturation. (3) Check `max_client_conn`: `psql -c "SHOW CONFIG;" pgbouncer` — if total client connections approach `max_client_conn`, new connections are rejected. (4) Review `pgbouncer_exporter` metrics: `cl_waiting_time` (average wait) and `avg_query_time` — sustained wait > 1s with non-zero `cl_waiting` confirms pool exhaustion rather than slow queries. (5) Verify Postgres itself is not the bottleneck: `SELECT count(*), wait_event_type, wait_event FROM pg_stat_activity GROUP BY 2,3 ORDER BY 1 DESC LIMIT 20` — high lock waits or I/O waits on the Postgres side require separate diagnosis.
  - *Remediation:* (1) **Immediate relief — increase pool size at runtime:** `psql -c "SET default_pool_size=<new-value>;" pgbouncer` (PgBouncer supports runtime config changes via the admin socket). Calculate new value as `max_connections / pgbouncer_replicas`, leaving ≥10% headroom for superuser and replication connections. (2) **Persistent fix — update Helm values:** Set `pgbouncer.defaultPoolSize` and `pgbouncer.maxClientConn` in `values.yaml` and run `helm upgrade` — this persists the change across PgBouncer restarts. (3) **Scale PgBouncer horizontally:** If a single PgBouncer replica is the bottleneck, scale the Deployment: `kubectl scale deployment lenny-pgbouncer -n lenny-system --replicas=<N>`. Each additional replica adds `default_pool_size` backend connections toward Postgres — verify Postgres `max_connections` is not exceeded. (4) **If Postgres `max_connections` is the hard limit:** Increase `max_connections` on Postgres (requires restart) or reduce gateway replica count temporarily to shed load. (5) **After remediation:** Confirm `cl_waiting_time` drops below 100ms and `cl_waiting` returns to 0 in `SHOW POOLS;`. Verify the `PgBouncerPoolSaturated` alert clears within 2 minutes of pool drain. (6) **Post-incident:** Review `lenny_gateway_db_query_duration_seconds` histogram for the affected window to quantify user impact. If saturation recurred within 7 days, re-evaluate sizing guidance against current Tier targets ([Section 17.8](#178-capacity-planning-and-defaults)).

- **Admission webhook outage** (`docs/runbooks/admission-webhook-outage.md`) — covers both `AdmissionWebhookUnavailable` (RuntimeClass-aware policy webhook) and `CosignWebhookUnavailable` (cosign image-verification webhook). Both are `failurePolicy: Fail` webhooks; when either is unreachable, pod admission is blocked and warm pool replenishment halts.
  - *Trigger:* `AdmissionWebhookUnavailable` fires when the OPA/Gatekeeper or Kyverno admission webhook has been unreachable for > 30s; `CosignWebhookUnavailable` fires when the cosign ValidatingAdmissionWebhook endpoint returns errors for > 60s. Symptom: `WarmPoolBootstrapping` alert fires shortly after (pool cannot replenish); `kubectl get agentpod` shows no new pods being created.
  - *Diagnosis:* (1) Identify which webhook is failing: `kubectl get validatingwebhookconfigurations` — inspect the `lenny-admission-policy` and `lenny-cosign-verify` entries; check `caBundle` and `service` references. (2) Check webhook pod health: `kubectl get pods -n lenny-system -l app=lenny-admission-webhook` and `kubectl get pods -n lenny-system -l app=lenny-cosign-webhook` — look for `CrashLoopBackOff` or `Pending` pods. (3) Inspect recent webhook pod logs: `kubectl logs -l app=lenny-admission-webhook -n lenny-system --since=5m` and `kubectl logs -l app=lenny-cosign-webhook -n lenny-system --since=5m` — look for TLS errors, OOM kills, or connectivity failures. (4) Verify TLS certificate validity: `kubectl get certificate -n lenny-system` — check `Ready` status; a `False` value indicates cert-manager failed to rotate the webhook serving certificate (cross-reference the cert-manager outage runbook). (5) Confirm pod admission is actually blocked: `kubectl describe replicaset <warm-pool-rs> -n lenny-agents` — look for `failed calling webhook` events in the event stream.
  - *Remediation:* (1) **Webhook pod restart:** `kubectl rollout restart deployment lenny-admission-webhook -n lenny-system` or `kubectl rollout restart deployment lenny-cosign-webhook -n lenny-system` — resolves transient panics or deadlocks. Wait for rollout: `kubectl rollout status deployment/<name> -n lenny-system`. (2) **Certificate rotation failure:** If the webhook TLS certificate is expired or `Ready=False`, restart cert-manager and re-trigger issuance: `kubectl rollout restart deployment cert-manager -n cert-manager`; then delete the failing Certificate resource to force re-issuance: `kubectl delete certificate <name> -n lenny-system`. See the cert-manager outage runbook (`docs/runbooks/cert-manager-outage.md`) for the full procedure. (3) **Webhook service endpoint unavailable:** If the webhook Service has no ready endpoints (`kubectl get endpoints <webhook-service> -n lenny-system`), verify the backing Deployment is running and its readiness probe is passing. (4) **Emergency bypass (last resort — use with caution):** If the webhook cannot be restored quickly and warm pool exhaustion is imminent, temporarily set `failurePolicy: Ignore` on the affected `ValidatingWebhookConfiguration`: `kubectl patch validatingwebhookconfiguration lenny-cosign-verify --type=json -p '[{"op":"replace","path":"/webhooks/0/failurePolicy","value":"Ignore"}]'`. This allows unsigned images to be admitted — **acceptable only in a controlled outage window with no untrusted images in the pipeline and only until the webhook is restored.** Restore `failurePolicy: Fail` immediately after webhook recovery. Log the bypass window in the incident record. (5) **After recovery:** Verify warm pool replenishment resumes: check `lenny_warmpool_idle_pods` metric returns to `minWarm` within 2 minutes. Confirm `AdmissionWebhookUnavailable` and `CosignWebhookUnavailable` alerts clear. (6) **Root cause:** Review webhook pod restart history (`kubectl describe pod`) and HPA/VPA settings — if the webhook pod was OOM-killed, increase memory limits in Helm values (`admissionWebhook.resources.limits.memory`).

- **etcd operations** (`docs/runbooks/etcd-operations.md`) — operational procedures for etcd maintenance under sustained CRD write pressure. Covers: (1) defragmentation on a live cluster — single-member defrag procedure (follower-first, then leader), expected write pause duration, how to verify member health between defrags, and guidance for Tier 3 deployments where off-peak windows are narrow. (2) Compaction setting changes — rolling member restart procedure for self-managed clusters; escalation path for managed Kubernetes where etcd flags are provider-controlled. (3) Quota exhaustion recovery — full procedure for recovering from etcd alarm state: defrag all members, verify space reclaimed, `etcdctl alarm disarm`, verify API server write capability restored. (4) Escalation path — when etcd issues cannot be resolved at the Lenny operator level (managed K8s etcd unavailability, persistent quota growth despite defrag), escalation to the cloud provider or cluster admin team with the diagnostic information to collect (`etcd_disk_wal_fsync_duration_seconds`, `etcd_server_proposals_committed_total`, `etcd_debugging_mvcc_db_total_size_in_bytes`). Referenced by `EtcdQuotaNearLimit` and `EtcdUnavailable` alerts ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)).

- **Stuck finalizer remediation** (`docs/runbooks/stuck-finalizer.md`) — safe procedure for removing a stuck `lenny.dev/session-cleanup` finalizer after a `FinalizerStuck` alert fires. Steps:
  1. **Identify the stuck pod:** `kubectl get agentpod -A --field-selector=metadata.deletionTimestamp!='' | grep Terminating` — locate the `AgentPod` resource that has been in `Terminating` state beyond the 5-minute threshold.
  2. **Check for an active PodClaim:** `kubectl get podclaim -A -o json | jq '.items[] | select(.spec.agentPodRef == "<pod-name>")'` — if a claim exists, the session is still logically active. Do **not** remove the finalizer until the claim is resolved.
  3. **Verify session state in Postgres:** Query `SELECT session_id, state, last_checkpoint_at FROM sessions WHERE pod_name = '<pod-name>'` — confirm the session is in a terminal state (`completed`, `failed`, `expired`) or has a recent checkpoint. If the session is still `active` with no checkpoint, coordinate with the gateway to trigger a checkpoint first (`DrainPod` with `checkpointFirst: true`).
  4. **Verify no in-flight artifacts:** Check that the pod's workspace artifacts have been uploaded to object storage: `mc ls lenny-artifacts/workspaces/<session-id>/` — if artifacts are missing and the session is active, do not proceed.
  5. **Remove the finalizer:** `kubectl patch sandbox <pod-name> -n <namespace> --type=json -p '[{"op":"remove","path":"/metadata/finalizers","value":["lenny.dev/session-cleanup"]}]'` — this allows Kubernetes to complete pod deletion.
  6. **Post-removal verification:** Confirm the pod is fully deleted: `kubectl get agentpod <pod-name> -n <namespace>` should return `NotFound`. Verify the warm pool has replenished: check `lenny_warmpool_idle_pods` metric returns to the expected `minWarm` level within 2 minutes. If replenishment does not occur, check WarmPoolController logs for reconciliation errors.
  7. **Root cause investigation:** Examine controller logs for the 5-minute window before the alert: `kubectl logs -l app=lenny-warm-pool-controller --since=10m | grep <pod-name>`. Common causes: controller leader election gap during pod termination, API server throttling on status updates (check `lenny_controller_api_throttle_total`), or a bug in the session cleanup path. File an incident if the stuck finalizer recurs on more than 2 pods within 24 hours.

- **Schema migration failure** (`docs/runbooks/schema-migration-failure.md`)
  - *Trigger:* `lenny-ctl migrate status` shows an unexpected phase (e.g., `phase1_applied` when `phase3_applied` was expected), a migration Kubernetes Job fails, or the `golang-migrate` `schema_migrations` table contains a `dirty` flag.
  - *Diagnosis:* (1) Check migration state: `lenny-ctl migrate status` — look for dirty versions or unexpected phase values. (2) Check advisory lock status: `SELECT * FROM pg_locks WHERE locktype = 'advisory'` — a held lock indicates a migration is still running or crashed mid-way. (3) Inspect the `schema_migrations` table directly: `SELECT version, dirty FROM schema_migrations ORDER BY version DESC LIMIT 5` — a `dirty = true` row means a migration started but did not complete. (4) Check the migration Job logs: `kubectl logs job/lenny-migrate-<version> -n lenny-system` for the specific DDL failure (e.g., dependent views blocking a `DROP COLUMN`). (5) Verify partial DDL application: compare the actual table schema (`\d <table>` in psql) against the expected schema for the migration version.
  - *Remediation:* (1) **Forward-fix (preferred):** If the failure is due to a missing prerequisite (e.g., a dependent view), create and apply a forward-fix migration that resolves the dependency, then re-run the original migration. (2) **Re-run:** If the migration failed due to a transient error (connection timeout, advisory lock contention), clear the dirty flag (`UPDATE schema_migrations SET dirty = false WHERE version = <N>`), release any stale advisory locks, and re-run the migration Job. (3) **Down-migration (last resort):** If forward-fix is not feasible, apply the down migration: `lenny-ctl migrate down --version <N> --confirm` ([§24.13](24_lenny-ctl-command-reference.md#2413-migration-management)) — this launches the down-migration Job using the provided `down.sql` file to reverse the partial DDL. Verify the rollback with `lenny-ctl migrate status`. (4) After recovery, re-run preflight: `lenny-ctl preflight --config <values.yaml>`. Cross-reference: Phase 1.5 deliverable `docs/runbooks/db-rollback.md` covers the broader database rollback procedure; [Section 10.5](10_gateway-internals.md#105-upgrade-and-rollback-strategy) covers the expand-contract migration discipline.

- **Audit pipeline degradation** (`docs/runbooks/audit-pipeline-degraded.md`) — covers `OCSFTranslationBacklog`, `AuditLockContention`, and `EventBusPublishDropped`.
  - *Trigger:* any of (a) `OCSFTranslationBacklog` (`lenny_audit_ocsf_translation_failed_total` rising + `audit_log` rows with `ocsf_translation_state='retry_pending'` exceed `audit.ocsf.alertThreshold`, or any row transitions to `dead_lettered`), (b) `AuditLockContention` (`histogram_quantile(0.99, rate(lenny_audit_lock_acquire_seconds_bucket[5m])) > 0.05` + `lenny_audit_concurrency_timeout_total` rising), (c) `EventBusPublishDropped` (`rate(lenny_event_bus_publish_dropped_total[5m])` > `eventBus.dropAlertThreshold`).
  - *Diagnosis:* (1) `kubectl logs -n lenny-system deploy/gateway --since=15m | grep -E "ocsf_translation|AUDIT_CONCURRENCY|eventbus_publish"` for per-subsystem error messages. (2) Inspect `ocsf_translation_state` distribution: `GET /v1/admin/audit-events?ocsf_translation_state=retry_pending&since=1h` — persistent `retry_pending` rows indicate translator or downstream SIEM pressure; `dead_lettered` rows indicate translator-level rejections already recorded as class 2004 receipts. (3) For lock contention, query `SELECT tenant_id, count(*) FROM pg_stat_activity WHERE query LIKE '%pg_advisory_xact_lock%' GROUP BY tenant_id` to identify hot tenants. (4) For EventBus drops, fetch backlog: `GET /v1/admin/audit-events?eventbus_publish_state=failed&since=<alert_fire_time>`; check Redis pub/sub health and replay-buffer utilization (`lenny_event_bus_replay_buffer_utilization`).
  - *Remediation:* (1) OCSF backlog: verify SIEM endpoint reachability; if transient, no action needed (retries resume automatically). If persistent, raise `audit.ocsf.alertThreshold` temporarily and scale the translator worker pool. Dead-lettered receipts remain in `audit_log` and are visible to `/v1/admin/audit-events` under their class 2004 `unmapped.lenny_dead_letter` extension. (2) Lock contention: reduce new-session pressure on the hot tenant by lowering that tenant's concurrent-session quota ([§11.2](11_policy-and-controls.md#112-budgets-and-quotas)); force-terminate long-running sessions owned by the hot tenant via `lenny-ctl admin sessions force-terminate <id>` ([§24.11](24_lenny-ctl-command-reference.md)) to drain in-flight audit writes; if systemic, increase Postgres connection pool or shard the hot tenant. (3) EventBus drops: reconcile subscribers by replaying `/v1/admin/audit-events?eventbus_publish_state=failed`; restore Redis health before clearing `eventbus_publish_state=failed` markers. Cross-reference: [§11.7](11_policy-and-controls.md#117-audit-logging), [§12.6](12_storage-architecture.md#126-interface-design), [§16.5](16_observability.md#165-alerting-rules-and-slos).

- **Token store unavailable** (`docs/runbooks/token-store-unavailable.md`)
  - *Trigger:* `TokenStoreUnavailable` — `/v1/oauth/token` is returning `503 token_store_unavailable` for > 30s; session creation and credential leasing fail platform-wide.
  - *Diagnosis:* (1) Check Postgres primary reachability: `kubectl exec -n lenny-system deploy/gateway -- psql $TOKEN_STORE_DSN -c '\dt issued_tokens'`. (2) If Postgres is up but writes are blocked, inspect `pg_stat_activity` for blocking queries against `issued_tokens` or advisory locks. (3) Check replica-lag gauge: `lenny_postgres_replication_lag_seconds`; if excessive, the token validation Postgres-fallback path is degraded. (4) Verify write-before-issue is not being starved: `lenny_audit_lock_acquire_seconds` P99.
  - *Remediation:* (1) If Postgres primary is down, follow `postgres-failover.md`; token issuance remains blocked fail-closed until primary is restored — this is correct behavior per §13.3. (2) If a blocking query is identified, cancel it and alert on-call for root cause. (3) If replica lag is the blocker, follow `postgres-failover.md` Replica promotion section. Do NOT bypass Postgres; fail-closed is the correct discipline. Cross-reference: [§13.3](13_security-model.md#133-credential-flow) (Authoritative durability for revocation, Write-before-issue ordering).

- **Gateway rate-limit storm** (`docs/runbooks/gateway-rate-limit-storm.md`)
  - *Trigger:* `GatewayRateLimitStorm` — `sum by (tenant_id) (rate(lenny_oauth_token_rate_limited_sampled_total[1m])) > 50` sustained for 5 minutes. The sampling counter increments only after the first `(tenant_id, sub)` rejection per 10-second window has already been audited, so a sustained rise indicates a brute-force burst or a runaway automation loop against `/v1/oauth/token`.
  - *Diagnosis:* (1) Identify source `sub`(s) from the accompanying `token.exchange_rate_limited` audit events: `GET /v1/admin/audit-events?event_type=token.exchange_rate_limited&tenant_id=<id>&since=15m`. (2) Correlate per-tier pressure: `sum by (limit_tier) (rate(lenny_oauth_token_rate_limited_sampled_total{tenant_id="<id>"}[1m]))` — a `caller_per_second` dominance points at a tight single-caller automation loop, `caller_per_minute` at burst followed by sustained traffic, `tenant_per_second` at coordinated multi-caller pressure. (3) Check replica distribution with `sum by (service_instance_id) (rate(lenny_oauth_token_rate_limited_sampled_total[1m]))`; per-replica local sampling (see [§13.3](13_security-model.md#133-credential-flow) Audit sampling for rate-limit rejections) means each replica emits its own first-rejection audit events, so an apparent N× multiplier across replicas is expected and does not indicate duplicated auditing of the *same* rejection.
  - *Remediation:* (1) If a single `sub` dominates and is a legitimate caller with a buggy retry loop, contact the caller's operator to fix the client. Lenny v1 does not expose a per-subject rate-limit override — the per-caller limits (10/s, 300/min) are platform-wide defaults; the only tunable tenant-level knob is `oauth.rateLimit.tenantPerSecond` in Helm values. (2) If the `sub` is hostile, block it at the upstream IdP (revoke the upstream OIDC session); this denies new Lenny token exchanges because `/v1/oauth/token` requires a valid bearer token per [§13.3](13_security-model.md#133-credential-flow) Client authentication. Existing in-flight Lenny tokens for that `sub` remain valid until `exp`, but rate-limiting bounds the damage window to the token lifetime. For faster containment, enumerate recent `session.created` audit events for the subject (`GET /v1/admin/audit-events?event_type=session.created&actorId=<sub>&since=<token_lifetime>`), then force-terminate each active session with `lenny-ctl admin sessions force-terminate <id>` ([§24.11](24_lenny-ctl-command-reference.md)). (3) If the pressure is tenant-wide, temporarily lower `oauth.rateLimit.tenantPerSecond` via a Helm upgrade and review access patterns. Do NOT disable sampling — it is the protective mechanism preventing audit-write saturation. Cross-reference: [§13.3](13_security-model.md#133-credential-flow) (Rate limiting on `/v1/oauth/token`, Audit sampling for rate-limit rejections), [§24.11](24_lenny-ctl-command-reference.md) (`lenny-ctl admin sessions`).

- **Drift snapshot stale after manual admin-API change** (`docs/runbooks/drift-snapshot-refresh.md`)
  - *Trigger:* `GET /v1/admin/drift` response includes `snapshot_stale: true` (default threshold: `bootstrap_seed_snapshot.written_at` older than `ops.drift.snapshotStaleWarningDays` days; default 7). Typically follows an emergency hotfix or out-of-band admin-API mutation (manual `POST /v1/admin/runtimes`, pool edits, tenant RBAC changes) made between upgrades, when the bootstrap snapshot was not also updated. See [§25.10](25_agent-operability.md#2510-configuration-drift-detection).
  - *Diagnosis:* (1) Inspect the drift response header fields: `snapshot_written_at`, `snapshot_age_seconds`, `snapshot_stale`, and the `snapshot_stale_warning` text. (2) Review recent admin audit events since `snapshot_written_at` to confirm whether intentional changes were made that should become the new desired state: `GET /v1/admin/audit-events?since=<snapshot_written_at>&event_type=runtime.created,runtime.updated,pool.updated,tenant.updated,credential_pool.updated,delegation_policy.updated`. (3) Compare the current Helm values file (GitOps source of truth) against the stored snapshot by calling `POST /v1/admin/drift/validate` with the Helm values as the `desired` body — any reported divergence identifies fields that were changed via admin API but not committed back to Helm values.
  - *Remediation:* (1) **Reconcile source-of-truth first.** If the out-of-band changes should persist, commit them to the Helm values file (or equivalent GitOps source) so future upgrades carry the change forward; if the changes were temporary and should be rolled back, revert them via the admin API before refreshing the snapshot. (2) **Refresh the snapshot:** call `POST /v1/admin/drift/snapshot/refresh` with the reconciled desired state as the body (`{"desired": {...}, "confirm": true}`). The endpoint replaces `bootstrap_seed_snapshot` (id=`live`) atomically and records the refresh in audit (`drift.snapshot_refreshed`). (3) **Verify:** re-run `GET /v1/admin/drift` and confirm `snapshot_stale: false` and that any previously-reported drift for intentional changes is now absent. (4) **Post-hotfix cleanup checklist:** any runbook that instructs the operator to make a direct admin-API mutation as an emergency remediation (e.g., credential rotation, pool resize outside a Helm upgrade, tenant suspension) ends with the step "After the incident is resolved, call `POST /v1/admin/drift/snapshot/refresh` with the current desired state to prevent stale-snapshot warnings on subsequent drift runs." Treat this step as a permanent tail of every hotfix runbook entry in this section.

- **Legal-hold quota pressure** (`docs/runbooks/legal-hold-quota-pressure.md`)
  - *Trigger:* `LegalHoldCheckpointAccumulationProjectedBreach` alert fires ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)) — `(lenny_storage_quota_bytes_used + sum by (tenant_id) (lenny_legal_hold_checkpoint_projected_growth_bytes)) > 0.9 * lenny_tenant_storage_quota_bytes and on(tenant_id) lenny_tenant_legal_hold_active_count > 0`. The 24-hour projection of legal-hold checkpoint accumulation for the affected tenant would cross 90% of `storageQuotaBytes` if current hold rotation-exemption continues. Fires ahead of reactive thresholds (`StorageQuotaHigh` / `CheckpointStorageHigh` at 80%) so that operators see the legal-hold-driven growth component distinctly before the general-purpose quota alerts fire.
  - *Diagnosis:* (1) Enumerate active holds for the tenant via the audit trail: `GET /v1/admin/audit-events?event_type=legal_hold.set&tenant_id=<id>&since=<oldest_open_hold_window>` and subtract `legal_hold.cleared` entries to identify the currently-in-force set; alternatively query `SELECT session_id, set_at, set_by, note FROM sessions WHERE tenant_id = '<id>' AND legal_hold = true` (and the analogous `artifacts` / legal-hold ledger queries for audit-range and workspace-snapshot holds — see [Section 12.8](12_storage-architecture.md#128-compliance-interfaces) Legal hold). (2) Cross-correlate the alert label `root_session_id` with the identified holds to confirm which held session(s) dominate the projected growth. (3) Inspect `lenny_checkpoint_storage_bytes_total{tenant_id="<id>"}` (per-pool breakdown) and `lenny_legal_hold_checkpoint_projected_growth_bytes{tenant_id="<id>"}` (per-session breakdown) to quantify current vs. projected pressure. (4) Check the tenant's configured `storageQuotaBytes` via `GET /v1/admin/tenants/<id>` — compare current + projected against this ceiling.
  - *Remediation:* This runbook is a decision tree, not a service-restoration procedure — the platform does not auto-resolve and must not force deletion during a hold (see [Section 12.8](12_storage-architecture.md#128-compliance-interfaces) Legal hold and checkpoint rotation, "spoliation avoidance"). The operator chooses one path: **(A) Raise the tenant's quota** — if the held evidence is expected to continue accumulating for the remaining hold duration, enlarge `storageQuotaBytes` via `PUT /v1/admin/tenants/{id}` with an increased value that covers the projected 24-hour growth plus additional headroom for non-checkpoint artifacts (workspace snapshots, uploads, transcripts, eviction contexts — all share the same bucket per [Section 12.5](12_storage-architecture.md#125-artifact-store)). Use the per-pod accumulation rates documented in [§12.5](12_storage-architecture.md#125-artifact-store) Checkpoint-storage sizing guidance to size the increase; record the rationale (specific hold IDs, expected duration) alongside the admin action in the audit trail. **(B) Accept the held-session freeze** — if the hold is expected to clear soon or the increase would exceed the deployment's cost envelope, acknowledge that once `storageQuotaBytes` is reached, new checkpoint writes for the held session (and every other write in the tenant) will reject with `STORAGE_QUOTA_EXCEEDED`. The held session's existing checkpoints remain retained until the hold is lifted — rotation stays suspended — but no *newer* forensic state will be captured. Document this choice and the compliance/discovery implications in the incident record; notify legal/compliance stakeholders that freshness of held evidence will degrade until either the hold clears or the quota is raised. **After either path:** If path A was taken, re-check `POST /v1/admin/drift/snapshot/refresh` per the drift-snapshot-refresh runbook so the bootstrap snapshot reflects the elevated quota. If path B was taken and the alert remains active, suppress the alert for the tenant for a bounded operator-chosen window (not a permanent silence) so subsequent re-assessments still page on-call.

- **Admission-plane feature-flag downgrade** (`docs/runbooks/admission-plane-feature-flag-downgrade.md`)
  - *Trigger:* `AdmissionPlaneFeatureFlagDowngrade` — phase-stamp ConfigMap records `features.<flag>.enabled=true` (with an `enabledAt` RFC3339 timestamp) but the corresponding `ValidatingWebhookConfiguration` is absent from the cluster for > 2 minutes (see [Section 16.5](16_observability.md#165-alerting-rules-and-slos)). Fail-closed condition: the admission plane is no longer enforcing a policy it previously enforced, violating the phase-stamp append-only invariant established in [§17.2](#172-namespace-layout) "Feature-flag downgrade enforcement".
  - *Diagnosis:* (1) Read the committed phase-stamp: `kubectl -n lenny-system get configmap lenny-deployment-phase-stamp -o jsonpath='{.data}'`. (2) List currently-installed webhooks: `kubectl get validatingwebhookconfiguration -l app.kubernetes.io/name=lenny`. (3) Reference the flag-to-webhook mapping from [§17.2](#172-namespace-layout) feature-gated chart inventory — `features.llmProxy` → `lenny-direct-mode-isolation`; `features.drainReadiness` → `lenny-drain-readiness`; `features.compliance` → `lenny-data-residency-validator` AND `lenny-t4-node-isolation` (both must be present when the flag is true). (4) Identify whether a legitimate downgrade acknowledgement was recorded: `GET /v1/admin/audit-events?event_type=deployment.feature_flag_downgrade_acknowledged&since=24h` — if the acknowledgement is present but the webhook is still missing, the chart render committed but the admission object failed to install (retry the upgrade); if no acknowledgement is present, the divergence is unauthorized and requires immediate remediation.
  - *Remediation:* (1) **If the downgrade was unintentional** (e.g., a CI pipeline regressed the values file): restore the webhook via `helm upgrade lenny … --set features.<flag>=true` — chart render-time validation passes because the phase-stamp already records the flag as enabled, and the admission plane returns to the enforcing state. Verify recovery via `kubectl get validatingwebhookconfigurations -l app.kubernetes.io/name=lenny` and confirm the `AdmissionPlaneFeatureFlagDowngrade` alert clears within one evaluation cycle. (2) **If the downgrade is intentional and auditable**: commit an explicit acknowledgement via `helm upgrade lenny … --set features.<flag>=false --set acceptFeatureFlagDowngrade.<flag>=true`, which emits a `deployment.feature_flag_downgrade_acknowledged` audit event and rewrites the phase-stamp entry in place. (3) Do NOT hand-edit the `lenny-deployment-phase-stamp` ConfigMap — the chart is the sole writer; manual edits violate the append-only contract and will be reverted on the next upgrade. Cross-reference: [§17.2](#172-namespace-layout) "Feature-flag downgrade enforcement", [§16.5](16_observability.md#165-alerting-rules-and-slos) `AdmissionPlaneFeatureFlagDowngrade`, `docs/runbooks/admission-plane-feature-flag-downgrade.md` for the full step-by-step recovery procedure.

- **Gateway clock drift** (`docs/runbooks/gateway-clock-drift.md`)
  - *Trigger:* `GatewayClockDrift` — `abs(lenny_time_drift_seconds) > 0.5` (warning) or > 2.0 (critical); at > 5.0 the replica self-removes from Service endpoints.
  - *Diagnosis:* (1) Identify the affected replica from the alert labels: `service_instance_id`. (2) Check node NTP status: `kubectl debug node/<node-name> -it --image=busybox -- chronyc tracking` (or `timedatectl` on systemd nodes). (3) Inspect other replicas' drift — if only one is affected, it is a node-local issue; if cluster-wide, investigate the NTP source. (4) Check token rejection metrics: `lenny_oauth_token_rejected_total{reason=~"subject_token_expired|actor_token_expired"}` rising on the affected replica implies `exp` checks are firing on valid tokens.
  - *Remediation:* (1) Restart the NTP/chrony daemon on the affected node. (2) If persistent, cordon and reschedule the pod to a different node. (3) Do NOT override the `lenny_time_drift_seconds > 5.0` self-removal — it is the fail-closed escape valve that prevents an out-of-sync replica from issuing or validating tokens. Cross-reference: [§13.3](13_security-model.md#133-credential-flow) (Clock synchronization tolerance).

Each runbook references the relevant alerts defined in [Section 16.5](16_observability.md#165-alerting-rules-and-slos). Runbooks are version-controlled alongside the platform code in `docs/runbooks/`.

> **Note:** The Lenny documentation targets three operator skill tiers: (1) **Developer** — uses `make run` or docker-compose, no K8s knowledge needed. (2) **Platform operator** — deploys via Helm, manages pools and scaling, follows runbooks for common issues. (3) **Cluster admin** — configures RuntimeClasses, node pools, network policies, and handles node drain/checkpoint integration. The Helm chart and documentation are structured to serve all three tiers, with progressive complexity.

### 17.8 Capacity Planning and Defaults

This section consolidates per-tier capacity guidance and tunable operational defaults. Subsection 17.8.1 provides a quick-reference table of all key defaults; subsection 17.8.2 provides the capacity tier reference with per-tier sizing for gateway replicas, warm pool sizes, HPA thresholds, Postgres and Redis topology, etcd cluster configuration, and controller tuning parameters. All values are starting points — operators should adjust based on observed traffic patterns during the first week of operation (see 17.8.2 "First deployment sizing" for the recommended monitoring workflow).

### 17.8.1 Operational Defaults — Quick Reference

All tunable defaults collected in one place for operator convenience.

| Setting                           | Default                                                                  | Reference |
| --------------------------------- | ------------------------------------------------------------------------ | --------- |
| Artifact retention TTL            | 7 days                                                                   | [§12.5](12_storage-architecture.md#125-artifact-store)     |
| Checkpoint retention              | Latest 2 per session                                                     | [§12.5](12_storage-architecture.md#125-artifact-store)     |
| Periodic checkpoint interval      | 600 s (10 min)                                                           | [§4.4](04_system-components.md#44-event--checkpoint-store)      |
| GC cycle interval (`gc.cycleIntervalSeconds`, min 60)                    | 900 s (15 min)                                                           | [§12.5](12_storage-architecture.md#125-artifact-store)     |
| GC tombstone retention (`gc.tombstoneRetentionSeconds`) | 86400 s (24 h)                                                           | [§12.5](12_storage-architecture.md#125-artifact-store)     |
| Max session age                   | 7200 s (2 h)                                                             | [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation)     |
| Max client idle time (`maxClientIdleSeconds`) | 900 s (idle suspension, or expiry when the session cannot be idle-suspended)                                                  | [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation)     |
| Max suspended session lifetime (`gateway.maxSuspendedSessionSeconds`) | 604800 s (7 d)                                   | [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation)     |
| Suspended backlog re-check interval (`gateway.suspendedBacklogRecheckSeconds`) | 300 s                                  | [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation)     |
| Max resume window                 | 900 s                                                                    | [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation)     |
| Rate limit fail-open window       | 60 s                                                                     | [§12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes)     |
| Quota sync interval               | 30 s (min 10 s)                                                          | [§11.2](11_policy-and-controls.md#112-budgets-and-quotas)     |
| Billing event retention           | 395 days / ~13 months (`billing.retentionDays`; floor: 2190 days for `hipaa`, 365 days for `soc2`/`fedramp`) | [§11.2.1](11_policy-and-controls.md#1121-billing-event-stream)   |
| Audit event retention             | 365 days (override via `audit.retentionPreset` or `audit.retentionDays`) | [§16.4](16_observability.md#164-logging)     |
| GDPR erasure receipt retention    | 2555 days / 7 years (`audit.gdprRetentionDays`; floor: 2190 days when `complianceProfile` is any regulated value: `soc2`, `fedramp`, `hipaa`) | [§12.8](12_storage-architecture.md#128-compliance-interfaces), [§16.4](16_observability.md#164-logging) |
| Session log retention             | 30 days                                                                  | [§16.4](16_observability.md#164-logging)     |
| Pod cert TTL                      | 4 h                                                                      | [§10.3](10_gateway-internals.md#103-mtls-pki)     |
| Audit sync write pool size        | 4 connections                                                            | [§12.3](12_storage-architecture.md#123-postgres-ha-requirements)     |
| Audit startup chain check entries | 1000                                                                     | [§12.3](12_storage-architecture.md#123-postgres-ha-requirements)     |
| Session inbox max size            | 500 messages                                                             | [§7.2](07_session-lifecycle.md#72-interactive-session-model)      |
| DLQ max size                      | 500 messages                                                             | [§7.2](07_session-lifecycle.md#72-interactive-session-model)      |
| Checkpoint barrier ack timeout    | 90 s (min floor enforced by CRD validation, [§10.1](10_gateway-internals.md#101-horizontal-scaling))                       | [§10.1](10_gateway-internals.md#101-horizontal-scaling)     |
| Partial-checkpoint chunk size (`partialChunkSizeBytes`) | 16 MiB                                                        | [§10.1](10_gateway-internals.md#101-horizontal-scaling)     |
| Checkpoint capability TTL (`checkpointCapabilityTTLSeconds`) | 30 s | [§13.2](13_security-model.md#132-network-isolation) |
| Checkpoint grant window (`checkpointGrantWindow`) | 4 chunks | [§10.1](10_gateway-internals.md#101-horizontal-scaling) |
| Partial-recovery threshold fraction (`gateway.partialRecoveryThresholdFraction`) | 0.5 (a fraction in `[0.0, 1.0]`; resume consumes a partial manifest only when `workspace_bytes_uploaded >= baseline_full_checkpoint_bytes * partialRecoveryThresholdFraction`; denominator is frozen on the manifest row at intent-row INSERT time — see iter3 CPS-003 / iter4 CPS-009) | [§10.1](10_gateway-internals.md#101-horizontal-scaling)     |
| Coordinator hold timeout          | 120 s                                                                    | [§10.1](10_gateway-internals.md#101-horizontal-scaling)     |
| Dual-store unavailability max     | 60 s                                                                     | [§10.1](10_gateway-internals.md#101-horizontal-scaling)     |
| Effective degraded window (dual-store outage) | `max(dualStoreUnavailableMaxSeconds, coordinatorHoldTimeoutSeconds)` = 120 s | [§10.1](10_gateway-internals.md#101-horizontal-scaling)     |
| Max tree recovery                 | 600 s (sized for ≤4-level trees; deep trees need increase — see [§8.10](08_recursive-delegation.md#810-delegation-tree-recovery))   | [§8.10](08_recursive-delegation.md#810-delegation-tree-recovery)     |
| Max suspended pod hold            | 900 s (15 min); `min(deployment, tenant)` — most restrictive wins        | [§6.2](06_warm-pod-model.md#62-pod-state-machine), [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation) |
| Delegation budget key TTL         | 691200 s (8 d)                                                          | [§8.3](08_recursive-delegation.md#83-delegation-policy-and-lease), [§11.3](11_policy-and-controls.md#113-timeouts-and-cancellation) |
| Eval rate limit — per-session     | 100 submissions/min (`evalRateLimit.perSessionPerMinute`)                | [§10.7](10_gateway-internals.md#107-experiment-primitives)     |
| Eval rate limit — per-tenant      | 10,000 submissions/min (`evalRateLimit.perTenantPerMinute`)              | [§10.7](10_gateway-internals.md#107-experiment-primitives)     |
| Tracing context max size          | 4 KB serialized                                                          | [§8.3](08_recursive-delegation.md#83-delegation-policy-and-lease)      |
| Tracing context max key length    | 128 bytes                                                                | [§8.3](08_recursive-delegation.md#83-delegation-policy-and-lease)      |
| Tracing context max value length  | 256 bytes                                                                | [§8.3](08_recursive-delegation.md#83-delegation-policy-and-lease)      |
| Tracing context max entries       | 32                                                                       | [§8.3](08_recursive-delegation.md#83-delegation-policy-and-lease)      |
| Audit advisory-lock acquire timeout (`audit.lock.acquireTimeoutMs`) | 5000 ms — gateway aborts with `AUDIT_CONCURRENCY_TIMEOUT` rather than wait longer for `pg_advisory_xact_lock` under starvation | [§11.7](11_policy-and-controls.md#117-audit-logging) |
| Audit advisory-lock max retry attempts (`audit.lock.maxRetries`) | 3                                                                      | [§11.7](11_policy-and-controls.md#117-audit-logging) |
| Audit advisory-lock retry base backoff (`audit.lock.retryBaseMs`) | 20 ms (exponential doubling: 20, 40, 80) with ±20% jitter             | [§11.7](11_policy-and-controls.md#117-audit-logging) |
| OCSF translation retry interval (`audit.ocsf.retryInterval`) | 30 s                                                                   | [§11.7](11_policy-and-controls.md#117-audit-logging) |
| OCSF translation max attempts before dead-letter (`audit.ocsf.maxAttempts`) | 10                                                       | [§11.7](11_policy-and-controls.md#117-audit-logging) |
| OCSF translation backlog alert threshold (`audit.ocsf.alertThreshold`) | 10 pending rows sustained for 5 min (or any single `dead_lettered`) | [§16.5](16_observability.md#165-alerting-rules-and-slos) |
| `/v1/oauth/token` per-tenant global rate limit (`oauth.rateLimit.tenantPerSecond`) | 100 req/s (per-caller limits 10/s and 300/min enforced separately at the `caller_per_second` and `caller_per_minute` tiers) | [§13.3](13_security-model.md#133-credential-flow) |
| Token lineage depth cap (`auth.tokenLineageMaxDepth`) | 32 links; an exchange on `/v1/oauth/token` whose parent token is at the cap is refused with `invalid_grant` reason `lineage_depth_exceeded` | [§13.3](13_security-model.md#133-credential-flow) |
| Token revocation statement timeout (`auth.tokenRevocationTimeoutMs`) | 5000 ms; bounds the cascade of a recursive-revocation request, which answers `503 REVOCATION_TIMEOUT` when it reaches the timeout, and the token walk of a full revoke | [§13.3](13_security-model.md#133-credential-flow), [§11.4](11_policy-and-controls.md#114-user-invalidation) |
| Default lifetime of refreshable Lenny-issued JWTs (`auth.capabilityTokenTtlSeconds`) | 900 s (15 min) | [§10.2](10_gateway-internals.md#102-authentication) |
| Client claim of an identity-provider token (`auth.oidc.clientIdClaim`) | Unset; the rotation chain of an identity-provider token names its client by `azp`, then `client_id`, then `aud` | [§10.2](10_gateway-internals.md#102-authentication) |
| KMS asymmetric Sign quota (`kms.signQuotaPerSecond`) | No default; required when `kms.provider` is not `local` | [§17.8.2](#1782-capacity-tier-reference) |
| EventBus publish-drop alert threshold (`eventBus.dropAlertThreshold`) | 10 drops/min                                                          | [§12.6](12_storage-architecture.md#126-interface-design), [§16.5](16_observability.md#165-alerting-rules-and-slos) |
| EventBus retranscribe sweep interval (`eventBus.retryInterval`) | 60 s                                                                    | [§12.6](12_storage-architecture.md#126-interface-design)     |
| EventBus retranscribe max attempts before terminal failure (`eventBus.maxRetryAttempts`) | 20                                                  | [§12.6](12_storage-architecture.md#126-interface-design), [§16.5](16_observability.md#165-alerting-rules-and-slos) |
| T4 KMS continuous probe interval (`storage.t4KmsProbeInterval`; min floor 60 s enforced at Helm-validate) | 300 s (5 min) | [§12.5](12_storage-architecture.md#125-artifact-store), [§16.5](16_observability.md#165-alerting-rules-and-slos) |
| T4 KMS continuous probe rate limit (`storage.t4KmsProbeRateLimit`) | 10 probes/s | [§12.5](12_storage-architecture.md#125-artifact-store) |
| Runtime supervisor timing: ping interval (`controller.tuning.supervisePingInterval`), ping timeout (`controller.tuning.supervisePingTimeout`), supervisor wait timeout (`controller.tuning.superviseWaitTimeout`), and warm-up timeout (`controller.tuning.warmUpTimeout`) | The controller's default; the specification states no value | [§28.5.3](28_communication-channels.md#2853-intra-pod) `CH-SUPERVISE` **Timing.**, [§4.7.10](04_system-components.md#4710-deployment-model) **Runtime supervisor.** **Launch.** |

All values are overridable via Helm values or the corresponding CRD field. See each referenced section for detailed semantics. For per-tier recommended values, see [Section 17.8.2](#1782-capacity-tier-reference).

### 17.8.2 Capacity Tier Reference

This section provides per-tier sizing recommendations for all infrastructure components. These are starting points — production deployments should benchmark and adjust. See [Section 16.5](16_observability.md#165-alerting-rules-and-slos) for tier definitions.

**Gateway and API layer:**

| Parameter                                  | Tier 1                     | Tier 2                     | Tier 3                     |
| ------------------------------------------ | -------------------------- | -------------------------- | -------------------------- |
| Gateway replicas (min / max)               | 2 / 4                      | 3 / 10                     | 5 / 30                     |
| HPA target CPU utilization                 | 70%                        | 65%                        | 60%                        |
| HPA queue depth target (averageValue)      | 15                         | 10                         | 5                          |
| HPA scale-up stabilization window          | 0s                         | 0s                         | 0s                         |
| HPA scale-up max policy                    | 100% / 15s or 4 pods / 15s | 100% / 15s or 4 pods / 15s | 100% / 15s or 8 pods / 15s |
| HPA scale-down pods per period             | 1 / 60s                    | 1 / 60s                    | 1 / 60s                    |
| Stream Proxy maxConcurrent                 | 200                        | 2,000                      | 20,000                     |
| Upload Handler maxConcurrent               | 50                         | 500                        | 2,000                      |
| MCP Fabric maxConcurrent                   | 100                        | 1,000                      | 5,000                      |
| LLM Proxy maxConcurrent                    | 100                        | 1,000                      | 10,000                     |
| Gateway preStop drain timeout              | 60s                        | 60s                        | 120s                       |
| `terminationGracePeriodSeconds` (gateway pod) | 240s                    | 240s                       | 300s                       |
| Gateway scale-down time (max→min replicas) | ~2 min (4→2, 1 pod/60s)    | ~7 min (10→3, 1 pod/60s)   | ~25 min (30→5, PDB-bound at 1 pod / ~60–120s; see note below) |
| Minimum healthy gateway replicas (alert)   | 2                          | 3                          | 5                          |

> **Scale-down rate is PDB-bound, not HPA-policy-bound.** The flat `maxUnavailable: 1` PDB on the gateway Deployment ([§17.1](#171-kubernetes-resources)) applies to every voluntary disruption — including HPA-triggered evictions — and caps concurrent voluntary evictions at one across all tiers. The effective scale-down floor is therefore `1 / pod_termination_seconds`, where `pod_termination_seconds` is dominated by the preStop tiered checkpoint cap (up to 90s for 512 MB workspaces) plus connection drain (~30s), i.e., ~60–120s per pod. At Tier 3 this means draining 25 replicas (30 → 5) takes roughly `25 × 60s = 25 min` in the best case and `25 × 120s = 50 min` in the worst case — the 8.3 min figure that a raw `3 pods / 60s` HPA policy would imply is unreachable under the PDB ceiling. This is an intentional trade-off: availability (at most one replica draining at any moment, bounding the CheckpointBarrier fan-out to one replica's 400-pod quota — see [§17.1](#171-kubernetes-resources) and [§10.1](10_gateway-internals.md#101-horizontal-scaling) preStop stage 2) takes precedence over rapid scale-down. The HPA `scaleDown` policy is accordingly set to `1 pod / 60s` at every tier so Kubernetes does not repeatedly attempt evictions the PDB cannot satisfy (which would produce continuous 429 rejection log spam from the eviction API and unnecessary controller churn). Operators observe the PDB-bound scale-down floor via `lenny_pdb_blocked_evictions_total` ([§16.1](16_observability.md#161-metrics)) and the `PDBBlockedEvictions` alert ([§16.5](16_observability.md#165-alerting-rules-and-slos)); a sustained non-zero rate under normal scale-down is expected only when the HPA desired-replica target moves faster than the PDB floor permits and is itself a signal that either `minReplicas` is set too high or the scale-down trough is unusually deep.

> **Tier 3 node-drain expectations.** The same `maxUnavailable: 1` PDB also serializes evictions during `kubectl drain` of any node hosting more than one gateway pod. Because topology spread across zones is probabilistic, at Tier 3 (5–30 replicas) a worker node can realistically host 2–3 gateway pods. Worst-case single-node drain time is therefore:
>
> ```
> worst_case_single_node_drain_time = pods_on_node × terminationGracePeriodSeconds
> ```
>
> At Tier 3 (`terminationGracePeriodSeconds: 300`) this yields up to **10 minutes** for 2 co-located pods and **15 minutes** for 3. Operators running `kubectl drain` for cluster-autoscaler consolidation, spot-interruption rehearsals, or node-image patching MUST size `--timeout` (and any IaC wrapper's drain-timeout equivalent) to exceed this bound; a shorter timeout causes the tooling to fall back to force-delete, which bypasses the preStop checkpoint guarantees the PDB was introduced to preserve.
>
> To cap single-node drain time at one grace period (≤ 5 min at Tier 3) regardless of replica count, deployments SHOULD add a soft `podAntiAffinity` rule at Tier 3 with `topologyKey: kubernetes.io/hostname` so the scheduler prefers spreading gateway pods across distinct nodes. A required (`requiredDuringSchedulingIgnoredDuringExecution`) rule is acceptable when the cluster has at least `maxReplicas` schedulable nodes in the gateway's node pool; otherwise use `preferredDuringSchedulingIgnoredDuringExecution` to avoid blocking scale-up when a zone temporarily runs short of nodes. Tier 1/2 deployments MAY omit this rule: at 4 and 10 maximum replicas with multi-zone topology spread, worst-case co-location is low and the 240s grace period keeps single-node drain under 12 min even at 3 co-located pods. Operators observe drain serialization through `lenny_pdb_blocked_evictions_total` ([§16.1](16_observability.md#161-metrics)) — a sustained spike during a node drain indicates the PDB is serializing evictions on that node and drain time will follow the formula above.

> **Native translator footprint.** Translation runs inside the gateway binary ([§4.9](04_system-components.md#49-credential-leasing-service) Native translator) and is accounted for within the gateway pod's own CPU/memory envelope — no separate row applies. HPA targets (CPU and `request_queue_depth`) are evaluated at the pod level; if the translator adds measurable load, it surfaces in the gateway's existing pod-level metrics and HPA signals. Production deployments with proxy-mode pools SHOULD re-measure gateway pod capacity under their own workload because per-request translation cost varies with model/provider mix.

**`minReplicas` burst-absorption formula (SCL-036):**

The `minReplicas` value must be large enough that idle replicas can absorb the burst of session attempts that arrive during the HPA pipeline lag window before new replicas become available. The formula differs by scaling path:

```
minReplicas >= ceil(burst_arrival_rate * pipeline_lag_seconds / sessions_per_replica)
```

Where:
- `burst_arrival_rate` — peak session arrival rate (sessions/s) at the target tier
- `pipeline_lag_seconds` — worst-case HPA reaction lag (60s for Prometheus Adapter; 20s for KEDA with `pollingInterval: 10s`)
- `sessions_per_replica` — `gateway.maxSessionsPerReplica` (the per-replica session capacity ceiling)

**Path A — KEDA (mandatory for Tier 3, optional for Tier 1/2):**

With KEDA (`pollingInterval: 10s`), worst-case pipeline lag is ~20s:

```
minReplicas >= ceil(burst_arrival_rate * 20 / sessions_per_replica)
```

| Tier | burst_arrival_rate | pipeline_lag | sessions_per_replica | minReplicas (raw) | minReplicas (rounded up) |
| ---- | ------------------ | ------------ | -------------------- | ----------------- | ------------------------ |
| 1    | 5/s                | 20s          | 50                   | ceil(100/50) = 2  | **2**                    |
| 2    | 30/s               | 20s          | 200                  | ceil(600/200) = 3 | **3**                    |
| 3    | 200/s              | 20s          | 400                  | ceil(4000/400) = 10 | **10** → use 5 minimum; scale-up policy absorbs the remainder within one 15s period (100% + 8 pods) |

> **Tier 3 note (KEDA path):** At 200/s burst and 20s lag, 4,000 session attempts arrive before HPA reacts. With 5 `minReplicas` at 400 sessions/replica capacity, the pool can absorb up to 2,000 sessions before scale-up; the scale-up policy (100%/15s or 8 pods/15s) doubles replicas in the first 15s, covering the remaining 2,000 attempts. The table value of `5 / 30` for Tier 3 is therefore valid for the KEDA path when the aggressive scale-up policy ([§10.1](10_gateway-internals.md#101-horizontal-scaling)) is in place. To eliminate reliance on scale-up speed, set `minReplicas: 10`.

**Path B — Prometheus Adapter only (non-KEDA; supported for Tier 1/2; not recommended for Tier 3):**

With Prometheus Adapter, worst-case pipeline lag is ~60s:

```
minReplicas >= ceil(burst_arrival_rate * 60 / sessions_per_replica)
```

| Tier | burst_arrival_rate | pipeline_lag | sessions_per_replica | minReplicas (raw)    | minReplicas (recommended) |
| ---- | ------------------ | ------------ | -------------------- | -------------------- | ------------------------- |
| 1    | 5/s                | 60s          | 50                   | ceil(300/50) = 6     | **6**                     |
| 2    | 30/s               | 60s          | 200                  | ceil(1800/200) = 9   | **9**                     |
| 3    | 200/s              | 60s          | 400                  | ceil(12000/400) = 30 | **30** (equals maxReplicas — not viable; use KEDA) |

> **Tier 3 note (non-KEDA path):** At 200/s burst, the Prometheus Adapter path requires `minReplicas: 30`, which equals `maxReplicas` and provides no headroom for further scale-out. This is the reason KEDA is mandatory for Tier 3 ([§10.1](10_gateway-internals.md#101-horizontal-scaling)). Tier 1/2 deployers using the Prometheus Adapter path should use the values from the table above rather than the gateway table defaults (which are calibrated for the KEDA path); update the `autoscaling.minReplicas` Helm value accordingly.

**Warm pool sizing:**

| Parameter                                      | Tier 1 | Tier 2 | Tier 3 |
| ---------------------------------------------- | ------ | ------ | ------ |
| Expected claim rate                            | 0.5/s  | 5/s    | 30/s   |
| Raw demand estimate (no safety margin)         | 20     | 175    | 1,050  |
| Production `minWarm` (with tier safety factor) | 27     | 263    | 1,260  |
| Hot pools                                      | 1–2    | 3–5    | 5–10   |
| Pool safety factor (agent-type)                | 1.5    | 1.5    | 1.2    |
| Pool safety factor (mcp-type)                  | 2.0    | 2.0    | 1.5    |

> **Note -- raw vs. production `minWarm`:** The "Raw demand estimate" row uses `safety_factor = 1.0` (no safety margin) to expose the bare-floor demand number for capacity-planning intuition. These raw values have **zero headroom** above demand during controller failover — a single claim above the expected rate during the 35-second `failover + warmup` window (for pod-warm pools) exhausts the pool. **Production deployments MUST use the "Production `minWarm`" row**, which applies the per-tier agent-type `safety_factor` from the rows below: Tier 1 with 1.5 yields `ceil(0.5 * 1.5 * 35) = 27`; Tier 2 with 1.5 yields `ceil(5 * 1.5 * 35) = 263`; Tier 3 with 1.2 yields `ceil(30 * 1.2 * 35) = 1,260`. The `35` window is `failover_seconds + pod_warmup_seconds = 25 + 10` for a **pod-warm pool** (no SDK pre-initialization). SDK-warm pools have a larger `pod_warmup_seconds` (30–90s observed) and require a proportionally higher `minWarm` — see the "Formula" paragraph below for the SDK-warm rescaling. The `minWarm` value set via Helm (`poolScaling.minWarm`) or the admin API SHOULD be the production row unless an operator has a validated reason to run without the safety margin.

> **Normative `safety_factor` source of truth:** The per-tier `safety_factor` values in this table (Tier 1/2: 1.5 agent / 2.0 mcp; Tier 3: 1.2 agent / 1.5 mcp) are the **normative per-tier values**. [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration) line "`safety_factor` defaults to 1.5 for agent-type pools, 2.0 for mcp-type pools" documents the **Tier 1/2 defaults only**; Tier 3 deployments override those defaults to 1.2 / 1.5 respectively because per-pool demand is larger, allowing a thinner fractional buffer to achieve the same absolute headroom. The PoolScalingController SHOULD apply the Tier 3 override automatically when `capacityPlanning.tier: 3` is configured; otherwise operators must set `poolScaling.safetyFactor` explicitly.
>
> **Rationale and validation gate for the Tier 3 1.2 factor.** The 1.2 multiplier at Tier 3 assumes that in-window claim variance during the 35-second `failover + pod-warm warmup` gap is bounded by **≤ 20% above the 30 claims/second steady-state rate** (i.e., the P99 of arrival count over any 35s window does not exceed `1.2 × 30 × 35 = 1,260`). For SDK-warm pools the window is wider (`failover_seconds + pod_warmup_seconds` with `pod_warmup_seconds` ≥ 30s); the 20% bound and the 1,260 baseline apply to the pod-warm case only. This assumption is plausible only when (a) the gateway's queue-release behavior after failover recovery does not create a thundering herd (see [§4.6.1](04_system-components.md#461-warm-pool-controller-pod-lifecycle) "Fallback preconditions" and the Postgres-backed fallback claim path, which smooths post-failover claim arrival) and (b) observed `burst_p99_claims` for the pool remains at or below `0.2 × base_demand_p95` during a 60s rolling window. At 30 claims/s the *absolute* headroom of 210 pods (`1,260 − 1,050`) is larger than Tier 1's 7-pod absolute headroom despite the smaller fractional margin; this is the intended trade-off. **Operators must validate the assumption with the failover-warm-serve SLO below.** If the SLO is not met — or if `burst_p99_claims` exceeds the 20% bound — operators MUST raise `poolScaling.safetyFactor` universally (e.g., to 1.3 or 1.5) rather than making tier-specific or pool-specific overrides. The controller applies one `safety_factor` value per pool; there is no tier-dependent code path that computes it differently from the formula in [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration) — the per-tier table values are only defaults.
>
> **Failover-warm-serve SLO (validation gate for `safety_factor`).** Production deployments SHOULD measure `lenny_warmpool_failover_claims_served_fraction` = (claims served from warm pool during a `failover_seconds + pod_warmup_seconds` post-failover window) / (total claims arriving during that window) — `35s` for pod-warm pools with the 10s baseline; wider for SDK-warm pools per the configured `podWarmupSecondsBaseline`. The target is **≥ 0.99** (at most 1% of claims during a failover window fall through to cold-start). If this SLO is not met over a rolling 30-day window containing at least one observed failover event (or a chaos-drill synthetic failover, see [Section 17.7](#177-operational-runbooks)), the `safety_factor` is under-sized for the deployment's burst profile and MUST be increased. See [Section 16.5](16_observability.md#165-alerting-rules-and-slos) for the metric and burn-rate alert definition.

Formula: `minWarm >= claim_rate * safety_factor * (failover_seconds + pod_warmup_seconds) + burst_p99_claims * pod_warmup_seconds`. The `safety_factor` column in the table above (1.5 for Tier 1/2, 1.2 for Tier 3) scales the steady-state term to provide a buffer above the raw demand estimate (see [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration) for the full formula with `safety_factor`). The first term covers sustained demand during failover; the burst term (see [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration)) reserves headroom for demand spikes that outpace pool refill. **Use `failover_seconds = 25` (worst-case crash scenario: `leaseDuration + renewDeadline = 15s + 10s`).** The "Production `minWarm`" baselines in the table above assume **pod-warm pools** with `pod_warmup_seconds = 10` (container pull cached + runtime startup, no SDK pre-initialization), yielding a `25s failover + 10s warmup = 35s` window. For **SDK-warm pools** (`scalingPolicy.podWarmupSecondsBaseline` ≥ 30s), operators must substitute the observed `pod_warmup_seconds` in both terms — a 30s SDK init extends the window to 55s and raises the Tier 3 baseline from 1,260 to `ceil(30 × 1.2 × 55) = 1,980`, and the Tier 1/2 baselines proportionally. The burst term adds further headroom proportional to warmup latency and observed burst intensity. Note: clean shutdown (rolling update) reduces failover to near-zero via voluntary lease release, but sizing must cover the crash case.

**Delegation fan-out sizing (SCL-041).** When sessions use the `orchestrator` preset (`maxParallelChildren: 10`) or any high-fan-out delegation lease, delegation-driven pod demand adds to the baseline session-creation claim rate. The total warm pool demand is bounded by the tier's concurrent delegation fan-out limit ([Section 16.5](16_observability.md#165-alerting-rules-and-slos): 10 at Tier 1, 100 at Tier 2, 500 at Tier 3) — not by `sessions × maxParallelChildren`. At Tier 3 this limit is 500 concurrent child delegations, not 100,000 (10,000 sessions × 10 children), because the gateway enforces the system-wide concurrent delegation cap from the capacity tier table.

Formula for delegation-adjusted `minWarm`:

```
delegation_claim_rate = concurrent_delegations / avg_child_session_seconds
adjusted_claim_rate   = base_claim_rate + delegation_claim_rate
adjusted_burst_claims = burst_p99_claims + delegation_burst_claims
minWarm >= adjusted_claim_rate * safety_factor * (failover_seconds + pod_warmup_seconds) / mode_factor
            + adjusted_burst_claims * pod_warmup_seconds / burst_mode_factor
```

This formula assumes a one-session-per-pod pool (`maxConcurrentSessions: 1`, `recycle.enabled: false`) when `mode_factor = 1.0` and `burst_mode_factor = 1.0`. For delegation child pools that recycle pods (`recycle.enabled: true`) or serve concurrent sessions (`maxConcurrentSessions > 1`), apply the `mode_factor` and `burst_mode_factor` derivations from [Section 5.2](05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes). Omitting these divisors for a recycling pool with `recycle.maxSessionsPerPod: 50` would over-provision by up to 50x.

Where:
- `concurrent_delegations` — tier concurrent delegation fan-out limit (10 / 100 / 500 for Tier 1/2/3)
- `avg_child_session_seconds` — estimated average child session duration (default: 60s)
- `base_claim_rate` — session-creation claim rate from the warm pool sizing table above
- `delegation_burst_claims` — peak instantaneous delegation claims that outpace pool refill (use `concurrent_delegations × 0.1` as a conservative default; refine from observed `burst_p99_claims` once traffic data is available)

**Tier 3 worked example (orchestrator preset, one-session-per-pod pool with `mode_factor = 1.0`, default `safety_factor = 1.2`, pod-warm pool with `pod_warmup_seconds = 10`, `failover_seconds = 25`):**

```
delegation_claim_rate = 500 / 60 ≈ 8.3/s
adjusted_claim_rate   = 30 + 8.3 ≈ 38/s
adjusted_burst_claims = burst_p99_claims + (500 * 0.1) = burst_p99_claims + 50
minWarm >= ceil(38 * 1.2 * (25 + 10) + (burst_p99_claims + 50) * 10)
        = ceil(38 * 1.2 * 35 + (burst_p99_claims + 50) * 10)
        = ceil(1,596 + (burst_p99_claims + 50) * 10)
```
With `burst_p99_claims = 0` (first deployment, no historical data): `ceil(1,596 + 500) = 2,096`. With observed `burst_p99_claims = 10`: `ceil(1,596 + 600) = 2,196`. For SDK-warm pools with `pod_warmup_seconds = 30`, substitute 30 for 10 in both terms: `ceil(38 * 1.2 * 55 + (burst_p99_claims + 50) * 30)` yields 2,508 + 1,500 = 4,008 with no burst, 4,308 with observed `burst_p99_claims = 10`.

The production baseline of `minWarm: 1,260` (Tier 3 "Production `minWarm`" row in the table above) covers session-creation demand only and assumes a pod-warm pool (`pod_warmup_seconds = 10`). Deployments where a significant fraction of sessions use the `orchestrator` preset or other high-fan-out leases should increase `minWarm` using the formula above — roughly **2,100** pods for a pod-warm pool (with burst term, zero historical burst data), rising to approximately **4,000** for SDK-warm pools at the 30s `pod_warmup_seconds` baseline. If `orchestrator`-preset sessions are rare (< 10% of sessions), the production baseline of 1,260 remains adequate for pod-warm pools. Operators should monitor `lenny_warmpool_idle_pods` and `lenny_pod_claim_queue_wait_seconds` P99 during the first week (see first-week monitoring workflow below) to confirm whether delegation fan-out is material at their actual traffic mix.

> **Note:** Distributing warm pods across multiple hot pools reduces per-pool `minWarm` proportionally. At Tier 3 with 10 hot pools, pod-warm baseline (`pod_warmup_seconds = 10`), and zero historical burst data, the per-pool delegation-adjusted `minWarm` is approximately `ceil(2,096 / 10) = 210`, well within normal operating range. SDK-warm pools at the 30s warmup baseline require proportionally higher per-pool values (~400 with the same fan-out assumptions).

**ResourceQuota tier defaults (`lenny-agents` namespace):**

The ResourceQuota attached to each agent namespace ([Section 17.2](#172-namespace-layout)) MUST accommodate the sum of warm-pool and active-session pods the tier can produce, with headroom for delegation fan-out. The chart derives the defaults below from `.Values.capacityPlanning.tier`; operators overriding the tier MUST ensure the quota row they pin matches the tier's upper bound.

| Parameter                            | Tier 1      | Tier 2       | Tier 3        |
| ------------------------------------ | ----------- | ------------ | ------------- |
| `pods`                               | 200         | 2,500        | 15,000        |
| `requests.cpu`                       | `"400"`     | `"5000"`     | `"30000"`     |
| `requests.memory`                    | `"800Gi"`   | `"10Ti"`     | `"60Ti"`      |
| `requests.ephemeral-storage`         | `"2Ti"`     | `"25Ti"`     | `"150Ti"`     |

**Sizing formula.** For any tier `T`, the `pods` floor is:

```
pods_floor(T) = sum(pool.maxWarm for pool targeting namespace)
              + session_concurrency_limit(T) * 1.2
              + concurrent_delegation_fanout_cap(T)
```

At Tier 3 this evaluates to roughly `(≈2,100 delegation-adjusted warm pods for pod-warm pools, up to ≈4,000 for SDK-warm pools across all pools) + (10,000 active sessions × 1.2) + (500 concurrent delegation children) ≈ 14,600–16,500`; the published default of **15,000** is the chart's rounded starting point and assumes a mixed deployment with the Tier 3 `maxWarm` envelope sized for the delegation-adjusted demand. Deployments that run SDK-warm pools at the upper end of `pod_warmup_seconds` (60–90s) or configure larger aggregate pool envelopes MUST raise the quota via `.Values.agentNamespaces[].resourceQuota.pods`. `requests.cpu`, `requests.memory`, and `requests.ephemeral-storage` scale from the same pod headcount multiplied by the per-pod request envelope from [Section 17.8.1](#1781-operational-defaults--quick-reference); the defaults above assume 2 CPU / 4 GiB memory / 10 GiB ephemeral-storage per pod (mid-range agent sizing). Pools that configure a heavier per-pod request envelope (e.g., ML runtimes) MUST re-compute the aggregate quota from their actual request values rather than relying on the defaults.

**Post-hoc quota raises.** ResourceQuota changes in Kubernetes take effect at the next admission decision but do not evict existing pods ([kubernetes.io/docs/concepts/policy/resource-quotas/](https://kubernetes.io/docs/concepts/policy/resource-quotas/)). A mid-incident quota raise therefore unblocks the next pod creations without disturbing running sessions; operators can respond to a `PoolScaleoutBlockedByQuota` firing by raising the relevant `requests.*` or `pods` entry and allowing scale-up to resume.

**First deployment sizing.** The formulas in [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration) and above require historical traffic metrics (`base_demand_p95`, `burst_p99_claims`, `pod_warmup_seconds`) that are not available at initial deployment. The PoolScalingController **cannot auto-configure `minWarm` for a new pool** because it has no demand signal — the initial value must always be set manually via the admin API or Helm values.

For first deployments, use the per-tier `minWarm` values in the table above as conservative starting points. These values assume: (a) `failover_seconds` of 25s (worst-case crash scenario), (b) `pod_warmup_seconds` of 10s — the **pod-warm baseline** (container pull cached + runtime startup, no SDK pre-initialization; see the terminology note in [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration) on the `pod_startup_seconds` shorthand), (c) the formula `claim_rate * (failover_seconds + pod_warmup_seconds)` as the primary term, and (d) a single hot pool per runtime. If your deployment has multiple hot pools, divide the per-tier `minWarm` across pools proportionally to expected traffic share. If pod warmup in your environment is significantly longer (e.g., large container images, slow registry, SDK-warm pools), increase `minWarm` proportionally. **SDK-warm pools:** For pools that pre-initialize the SDK (`scalingPolicy.podWarmupSecondsBaseline` typically 30–90s), `pod_warmup_seconds` far exceeds the 10s pod-warm baseline. Operators must substitute the observed SDK-warm pod creation-to-ready time for `pod_warmup_seconds` in both the base-demand term (`failover_seconds + pod_warmup_seconds`) and the burst term (`burst_p99_claims * pod_warmup_seconds`) of the full formula in [Section 4.6.2](04_system-components.md#462-poolscalingcontroller-pool-configuration) rather than relying on the baseline table values.

**Cold-start bootstrap procedure.** A new pool enters **bootstrap mode** automatically when it has fewer than 48 hours of traffic data and no operator-specified convergence confirmation. The full procedure is:

1. **Set the bootstrap `minWarm` override.** Immediately after pool creation (via admin API `PUT /v1/admin/pools/{name}` or the `bootstrap.pools[].minWarm` Helm value), set `minWarm` to the per-tier conservative starting value from the table above. This is a **static override** — the PoolScalingController will not compute a formula-driven target while bootstrap mode is active. The override is stored as `spec.bootstrapMinWarm` on the `PodSet` CRD and takes precedence over the formula output.

2. **Bootstrap mode indicator.** While `spec.bootstrapMinWarm` is set and fewer than 48 hours of `base_demand_p95` data have been accumulated, the PoolScalingController sets `status.scalingMode: bootstrap` on the `PodSet` CRD and emits the `lenny_pool_bootstrap_mode` gauge (value `1`, labeled by pool name). The `PoolBootstrapMode` alert ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)) fires immediately when any pool enters bootstrap mode, giving operators visibility that the pool is operating on a static override rather than formula-driven scaling.

3. **Operator-facing override API.** The admin API provides explicit control:
   - `PUT /v1/admin/pools/{name}` with body `{"bootstrapMinWarm": N}` — sets or updates the bootstrap override.
   - `DELETE /v1/admin/pools/{name}/bootstrap-override` — removes the bootstrap override and allows the controller to switch to formula-driven scaling immediately, regardless of the 48-hour window. Use when early traffic data is sufficient to trust the formula.
   - `GET /v1/admin/pools/{name}` response includes a `bootstrapStatus` object: `{"active": true/false, "bootstrapMinWarm": N, "hoursOfData": H, "estimatedConvergenceAt": "<timestamp>"}`.

4. **Convergence criteria.** The PoolScalingController automatically exits bootstrap mode and switches to formula-driven scaling when **all** of the following are true:
   - At least 48 hours of traffic data have been accumulated for the pool (`base_demand_p95` and `burst_p99_claims` are populated with a non-zero P95 window).
   - The controller's formula-computed `target_minWarm` has been stable (variance < 20% across consecutive reconciliation cycles over a 1-hour rolling window) for at least 2 hours.
   - No `WarmPoolLow` alert has fired in the last 6 hours.
   - The formula-computed target does not exceed 3× the bootstrap `minWarm` value (a large multiplier indicates the static override is significantly undersized — the controller emits a `PoolBootstrapUnderprovisioned` warning rather than silently switching to a much larger formula value).
   When all criteria are met, the controller clears `spec.bootstrapMinWarm`, sets `status.scalingMode: formula`, and emits `lenny_pool_bootstrap_mode` gauge `0`.

5. **Bootstrap-mode metric/alert.** `lenny_pool_bootstrap_mode` (gauge, per pool, `1` = active, `0` = converged) enables dashboards to display which pools are still under manual control. The `PoolBootstrapMode` alert ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)) fires as a Warning when any pool has been in bootstrap mode for more than 72 hours — this indicates the operator has not reviewed the initial sizing and the pool has not received enough traffic for convergence.

**First-week monitoring workflow.** During the first week of operation, monitor the following metrics to determine whether the initial `minWarm` is appropriate:

- **`lenny_warmpool_idle_pods`** — if consistently near zero, `minWarm` is too low; increase by 50%.
- **`WarmPoolLow` alert** — if this fires repeatedly (more than twice per hour), `minWarm` is undersized for current demand.
- **`lenny_warmpool_idle_pod_minutes`** — if idle pod-minutes per hour exceeds `minWarm × 30` (i.e., most pods sit idle for half the hour), `minWarm` is oversized; reduce by 25%. On a recycling pool whose `maxWarm` exceeds `minWarm`, the counter also accrues idle pods pinned to a tenant ([Section 5.2](05_runtime-registry-and-pool-model.md#52-pool-configuration-and-execution-modes), tenant pinning), so compare against `maxWarm × 30` there.
- **`lenny_pod_claim_queue_wait_seconds`** (P99 derived from histogram — canonical name per [§16.1](16_observability.md#161-metrics)) — if P99 claim latency exceeds 2s, the pool is not keeping up with demand; increase `minWarm` or investigate pod startup times.

After 48–72 hours of production traffic, the PoolScalingController will have sufficient `base_demand_p95` and `burst_p99_claims` data to auto-scale. At that point, switch from the manual `minWarm` override to controller-managed scaling by removing the `minWarm` override from Helm values (or calling `DELETE /v1/admin/pools/{name}/bootstrap-override`) and confirming the controller's computed target is reasonable. Re-evaluate weekly for the first month.

**Controller tuning:**

| Parameter                                                 | Tier 1         | Tier 2                                  | Tier 3                                   |
| --------------------------------------------------------- | -------------- | --------------------------------------- | ---------------------------------------- |
| Pod creation rate limiter (QPS / burst)                   | 20 / 50        | 40 / 100                                | 80 / 200                                 |
| Status update rate limiter (QPS / burst)                  | 30 / 100       | 60 / 200                                | 120 / 400                                |
| Max concurrent reconciles (`--max-concurrent-reconciles`) | 1              | 5                                       | 15                                       |
| Work queue max depth                                      | 500            | 2,000                                   | 10,000                                   |
| Initial fill grace period                                 | 60s            | 90s                                     | 120s                                     |
| Controller replicas                                       | 2              | 2                                       | 3                                        |
| Controller pod anti-affinity (`--controller-anti-affinity`) | `preferred` (advisory) | `required` — WPC and PSC leaders must not share a node | `required` — WPC and PSC leaders must not share a node |
| `statusUpdateDeduplicationWindow` (`--status-update-dedup-window`, type: duration) | 500ms | 500ms | 250ms |
| etcd compaction mode / retention                          | periodic / 5m  | periodic / 5m                           | periodic / 2m                            |
| etcd defrag schedule                                      | Daily off-peak | Daily off-peak                          | Every 12h off-peak                       |
| etcd quota-backend-bytes                                  | 4 GB           | 8 GB                                    | 8 GB (dedicated cluster recommended)     |
| etcd monitoring                                           | Standard       | Enhanced (write latency + quota alerts) | Dedicated etcd cluster with full metrics |

The runtime supervisor timing settings in [Section 17.8.1](#1781-operational-defaults--quick-reference) are controller settings with no per-tier value. The WarmPoolController renders each, as an adapter flag, on every pod it creates that runs the runtime supervisor.

**Postgres and connection pooling** (self-managed profile — for cloud-managed equivalents see [Section 17.9](#179-deployment-answer-files)):

| Parameter                              | Tier 1        | Tier 2         | Tier 3                                            |
| -------------------------------------- | ------------- | -------------- | ------------------------------------------------- |
| Postgres instance class                | 2 vCPU / 4 GB | 4 vCPU / 16 GB | 8+ vCPU / 32+ GB                                  |
| Postgres max_connections               | 100           | 200            | 500                                               |
| PgBouncer replicas                     | 2             | 2              | 4                                                 |
| PgBouncer default_pool_size            | 25            | 50             | 110 ³                                             |
| PgBouncer reserve_pool_size            | 5             | 10             | 15                                                |
| Read replicas                          | 0             | 0–1            | 1–2                                               |
| Estimated sustained write IOPS         | ~22/s         | ~220/s         | ~1,300/s                                          |
| Estimated burst write IOPS (3×)        | ~66/s         | ~660/s         | ~3,900/s                                          |
| Billing batch flush interval           | 500ms         | 500ms          | 250ms                                             |
| Audit flush mode (T3/T4 events)        | synchronous (unconditional, no buffer) | synchronous (unconditional, no buffer) | synchronous (unconditional, no buffer) |
| Audit flush mode (T2 events, default)  | synchronous   | synchronous    | synchronous                                       |
| Audit batching for T2 (`audit.batchingEnabled: true`, opt-in) | 250ms / 100 entries | 250ms / 100 entries | 250ms / 100 entries |
| Separate billing/audit Postgres        | No            | No             | Optional (recommended if replication lag > 100ms) |

> ³ **Tier 3 `default_pool_size` derivation:** Per the sizing formula in [Section 12.3](12_storage-architecture.md#123-postgres-ha-requirements), `default_pool_size ≈ (max_connections − superuser_and_replication_headroom) / pgbouncer_replicas`. At Tier 3: `(500 − 20) / 4 = 120`. The value is reduced to 110 to reserve backend connection budget for the audit sync write pool (`audit.syncWritePoolSize`, default: 4 connections per gateway replica; 30 replicas × 4 = 120 total audit connections distributed across 4 PgBouncer replicas, consuming ~30 backend connections per PgBouncer replica). Operators should verify that `(default_pool_size + reserve_pool_size) × pgbouncer_replicas + audit_sync_pool_total ≤ max_connections`.

**Redis** (self-managed profile — for cloud-managed equivalents see [Section 17.9](#179-deployment-answer-files)):

| Parameter                   | Tier 1                                                  | Tier 2                                                           | Tier 3                                                                                            |
| --------------------------- | ------------------------------------------------------- | ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| Topology                    | Sentinel (3 sentinels, 1+1)                             | Sentinel (3 sentinels, 1+1)                                      | Redis Cluster (6+ nodes)                                                                          |
| Memory per node             | 1 GB                                                    | 4 GB                                                             | 8 GB                                                                                              |
| Budget operations estimate  | ~1,000 ops/s                                            | ~10,000 ops/s                                                    | ~100,000 ops/s                                                                                    |
| Concern separation          | Single instance (all concerns)                          | Single instance; split if ceiling signals trigger ([Section 12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes)) | One Redis Cluster for every concern under [§12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes) **Shared Redis topology**. Split a concern onto its own instance through its per-store-role connection string if its ceiling signals trigger. |
| Capacity ceiling monitoring | Basic (`redis_memory_used`, `redis_commands_processed`) | Enhanced (add P99 latency per store role, pub/sub channel count) | Per-instance dashboards with alerting on all ceiling signals ([Section 12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes))                       |

**Single-tenant Redis topology note.** The Tier 3 Redis Cluster recommendation in the table above assumes multiple tenants whose keys distribute across hash slots via the `t:{tenant_id}:` prefix. When a Tier 3 deployment has only a **single tenant**, all tenant-prefixed keys share the same `{tenant_id}` hash tag and land on the same Redis Cluster shard — defeating horizontal sharding for those keys. (Delegation budget keys are the exception: they use `{root_session_id}` as the hash tag per R-04 and do distribute across slots even in single-tenant deployments. However, delegation budget ops/s is negligible (~400 ops/s single-tenant; see [§16.5](16_observability.md#165-alerting-rules-and-slos) reconciliation for derivation) and does not justify Cluster on its own.) A single-tenant Tier 3 deployment runs either one Redis Cluster for every concern, with its tenant-prefixed keys on one shard, or one Sentinel instance per concern through the per-store-role connection strings, sized as follows:

| Concern | Topology | Estimated ops/s (Tier 3 single-tenant) |
| --- | --- | --- |
| Coordination (session leases) | Sentinel (3 sentinels, 1+1) | ~10K |
| Quota / rate-limiting | Sentinel (3 sentinels, 1+1) | ~20K |
| Delegation budget | Sentinel (3 sentinels, 1+1) | ~400 |
| Cache / hot routing / pub-sub | Sentinel (3 sentinels, 1+1) | ~50K |

The multi-tenant Redis Cluster guidance in the table above applies unchanged once there is more than one tenant, because per-tenant key distribution resumes across hash slots. Operators should evaluate their tenant count when selecting topology; the `capacityPlanning.singleTenantRedisTopology: sentinel` Helm value documents the operator's intent and suppresses the `[WARN] RedisClusterRecommended` gateway startup log that fires at Tier 3 startup when the topology appears to be single-tenant Sentinel (this is a gateway startup log message, not a Prometheus alert — consistent with the `[WARN] capacityPlanning` startup log pattern in [§16.5](16_observability.md#165-alerting-rules-and-slos)).

**Object storage** (self-managed profile — for cloud-managed equivalents see [Section 17.9](#179-deployment-answer-files)):

| Parameter                         | Tier 1                            | Tier 2                      | Tier 3                       |
| --------------------------------- | --------------------------------- | --------------------------- | ---------------------------- |
| Topology                          | Single-node (dev) or 4-node MinIO | 4-node MinIO erasure coding | 8+ node MinIO erasure coding |
| GC cycle interval (`gc.cycleIntervalSeconds`, Helm value, default 900, min 60) | 15 min | 15 min | 5 min |
| ArtifactGCBacklog alert threshold | 100                               | 1,000                       | 10,000                       |
| Estimated checkpoint write rate   | ~0.2/s                            | ~1.7/s                      | ~17/s                        |
| Estimated checkpoint upload bandwidth (avg 100 MB workspace) | ~20 MB/s | ~170 MB/s | ~1.7 GB/s |
| Estimated checkpoint upload bandwidth (max 512 MB workspace) | ~100 MB/s | ~850 MB/s | ~8.5 GB/s |
| Minimum MinIO aggregate throughput (sustained, avg workspace) | 50 MB/s | 500 MB/s | 5 GB/s |
| Minimum MinIO aggregate throughput (burst, max workspace) ⁴   | ~140 MB/s | ~1.2 GB/s | ~12 GB/s |

> ⁴ **Burst-throughput derivation.** The "burst, max workspace" row is the aggregate write throughput MinIO must sustain when every active session checkpoints a 512 MB workspace at the steady-state checkpoint rate — i.e., `max_workspace_upload_bandwidth × 1.4` (applying the 40% headroom factor defended in the Tier 3 budget narrative below). Derivations: Tier 1 (~100 MB/s × 1.4 ≈ 140 MB/s), Tier 2 (~850 MB/s × 1.4 ≈ 1.2 GB/s), Tier 3 (~8.5 GB/s × 1.4 ≈ 12 GB/s). These minimums align with the topology columns: a 4-node MinIO erasure-coded cluster clears 1.2 GB/s on commodity NVMe, and the 8-node Tier 3 topology delivers ~10–12 GB/s (per the narrative below).

> **Tier 3 MinIO throughput budget:** At 10,000 concurrent sessions with a 600s periodic checkpoint interval, the expected steady-state checkpoint rate is ~17/s (`10,000 / 600`). With the recommended average workspace size of ~100 MB, sustained upload bandwidth is ~1.7 GB/s; with the hard workspace limit of 512 MB ([§4.4](04_system-components.md#44-event--checkpoint-store)), worst-case burst bandwidth reaches ~8.5 GB/s. An 8-node MinIO erasure-coded cluster with NVMe-backed nodes (each delivering ~2 GB/s sequential write) provides ~10–12 GB/s aggregate write throughput, giving ~40% headroom above the 8.5 GB/s burst ceiling. Operators should monitor `lenny_checkpoint_duration_seconds` P95 ([§4.4](04_system-components.md#44-event--checkpoint-store) SLO: < 2s for ≤100 MB workspaces) and MinIO's `s3_requests_errors_total` and per-drive throughput metrics. If P95 checkpoint duration exceeds 2.5s (`CheckpointDurationHigh` alert, [§16.5](16_observability.md#165-alerting-rules-and-slos)), investigate MinIO write saturation first — add nodes or upgrade drives before increasing `periodicCheckpointIntervalSeconds`. For cloud-managed object storage (S3, GCS, Azure Blob) the bandwidth budget is the same; providers scale throughput automatically but operators should verify per-bucket throughput quotas (e.g., S3 prefix-level request rate limits) are not the bottleneck.
>
> **Topology-vs-capacity invariant.** Any MinIO topology selection must satisfy:
>
> ```
> replicas × maxSessionsPerReplica × avg_workspace_bytes / periodicCheckpointIntervalSeconds
>     ≤ minio_aggregate_write_throughput × 0.7
> ```
>
> At Tier 3 this evaluates to `30 × 400 × 100 MB / 600s = 2.0 GB/s ≤ 12 GB/s × 0.7 ≈ 8.4 GB/s` (safe for steady-state); the 8.5 GB/s burst ceiling above captures the max-workspace variant of the same formula with `avg_workspace_bytes = 512 MB`. Operators who increase `maxSessionsPerReplica`, raise `autoscaling.maxReplicas`, or relax the 512 MB workspace cap MUST re-verify the invariant against their MinIO delivered throughput and, if necessary, either expand the MinIO cluster (e.g., 16-node NVMe @ ~22 GB/s for 2× headroom over 8.5 GB/s) or lower the offending factor. **When the invariant is violated:** checkpoint writes back-pressure at the S3 client, `lenny_checkpoint_duration_seconds` P95 rises above 2.5s and the `CheckpointDurationHigh` alert fires; during voluntary disruption the gateway preStop drain ([§10.1](10_gateway-internals.md#101-horizontal-scaling)) will exceed its tier-specific drain timeout (Tier 3: 120s) and the kubelet will SIGKILL pods mid-checkpoint, which the controller recovers via the last durable checkpoint per [§4.4](04_system-components.md#44-event--checkpoint-store) — at the cost of replayed in-flight state for any session whose checkpoint was still uploading. Operators who expect sustained operation near the invariant should pre-empt this failure mode by expanding MinIO rather than relying on recovery.

**Operational defaults by tier:**

| Parameter                      | Tier 1   | Tier 2     | Tier 3      |
| ------------------------------ | -------- | ---------- | ----------- |
| Token Service replicas         | 2        | 2          | 4           |
| Rate limit fail-open window    | 60s      | 60s        | 30s         |
| Quota sync interval            | 30s      | 30s        | 10s         |
| Quota drift — normal operation (Postgres sync window) ¹ | ~600 req | ~6,000 req | ~30,000 req |
| Quota drift — Redis fail-open, effective after caps ² | ≤ tenant\_limit / 2 per replica | ≤ tenant\_limit / 2 per replica | ≤ tenant\_limit / 2 per replica |
| Log volume estimate (per day)  | ~30 MB   | ~300 MB    | ~3 GB       |
| Billing event storage (13 mo)  | ~1M rows | ~10M rows  | ~100M rows  |
| Billing Redis stream MAXLEN (`billingRedisStreamMaxLen`) | 50,000 | 50,000 | 72,000 ⁵ |

> ⁵ **Tier 3 `billingRedisStreamMaxLen` derivation:** At Tier 3 the aggregate billing event rate is ~600/s. The MAXLEN must absorb events across the full outage-plus-recovery envelope, not just the raw Postgres failover RTO. The envelope combines: (a) the Postgres failover RTO of < 30s ([§12.3](12_storage-architecture.md#123-postgres-ha-requirements)); (b) the `XAUTOCLAIM` pending-entry reclaim worst case of `billingReclaimMinIdleSeconds + billingReclaimIntervalSeconds` (default: 45s) after a replica crash ([§11.2.1](11_policy-and-controls.md#1121-billing-event-stream)); and (c) flush-catch-up time once Postgres returns, during which new events continue to be published to the stream at ~600/s while the consumer group drains the backlog. The combined envelope is budgeted at 60s (Postgres RTO + a slice of reclaim/catch-up overlap that runs concurrently rather than serially with the RTO). Applied with a 2× safety factor: `600 events/s × 60s × 2 = 72,000`. For comparison, the Tier 1/2 default of 50,000 would fill in ~83 seconds at the Tier 3 rate — below the combined envelope and therefore unsafe at Tier 3. Tier 1/2 billing rates (~6/s and ~60/s respectively) are comfortably within the 50,000 default (fill time: ~2.3 hours and ~14 minutes). Operators who measure a shorter combined envelope in their environment may tune `billingRedisStreamMaxLen` downward; the floor is `peak_billing_events_per_second × postgres_failover_rto_seconds × 2` with the raw 30s RTO (i.e., 36,000 at Tier 3), which provides headroom for the raw failover only and leaves no budget for reclaim or catch-up.

> ¹ **Normal-operation drift** is the overshoot that can accumulate between Postgres checkpoints during a gateway crash: `quotaSyncIntervalSeconds × peak_request_rate_per_tenant`. At Tier 3 the 10s sync interval and a ~3,000 req/s peak rate (across all active tenants) yields ~30,000 requests total. This exposure is bounded by the Postgres MAX-rule recovery ([Section 11.2](11_policy-and-controls.md#112-budgets-and-quotas), 12.4) and is limited to the window between the last checkpoint and the crash — it does not compound across restarts.
>
> ² **Redis fail-open drift** is bounded by two independent controls ([Section 12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes)):
> - **Per-replica hard cap:** Each gateway replica enforces `effective_ceiling = min(tenant_limit / max(cached_replica_count, 1), per_replica_hard_cap)` where `per_replica_hard_cap` defaults to `tenant_limit / 2`. Even in a dual-outage (Redis + Endpoints simultaneously down), the cluster-wide overshoot cannot exceed `N × per_replica_hard_cap` — in all tiers this is strictly less than `N × tenant_limit`.
> - **Cumulative fail-open timer:** `quotaFailOpenCumulativeMaxSeconds` (default: 300s) limits total time spent in fail-open mode within any rolling 1-hour window. After 300s of cumulative fail-open exposure, the replica transitions to fail-closed for all quota-consuming operations, regardless of whether Redis has recovered. At a 100 req/min tenant limit with `per_replica_hard_cap = tenant_limit / 2`, the maximum per-replica overshoot within the 300s cumulative window is `50 req/min × 5 min = 250 requests` — roughly 2.5× the per-minute limit, not 300×. The 300× figure cited as a concern (30,000 req ÷ 100 req/min) applies only to the normal-operation Postgres-sync drift (row ¹) and conflates two distinct failure scenarios. Deployers with tight financial exposure should reduce `quotaFailOpenCumulativeMaxSeconds` (minimum: match the Postgres sync interval) and/or lower `per_replica_hard_cap` to a fraction of the tenant limit appropriate for their risk tolerance.

**Credential pool sizing:**

The number of credentials needed in each `CredentialPool` is driven by the pool's `maxConcurrentSessions` per-credential setting and the number of concurrent sessions that will use that provider at the target tier.

Formula:

```
min_credentials >= ceil(peak_concurrent_sessions_for_provider / maxConcurrentSessions_per_credential)
```

Where:
- `peak_concurrent_sessions_for_provider` — the number of concurrently active sessions that will hold a credential lease from this pool at peak load. For a pool that serves all sessions at a given tier, use the tier's concurrent session ceiling ([Section 16.5](16_observability.md#165-alerting-rules-and-slos)).
- `maxConcurrentSessions_per_credential` — the per-credential concurrency limit set on the pool (default: 10 for `anthropic_direct`; higher for cloud-provider credentials that are not rate-limited per key).

**Add a safety margin** of 20–30% above the formula minimum to absorb burst demand and allow zero-downtime credential rotation (rotation removes one credential from the pool temporarily, reducing available capacity by `1 / total_credentials`):

```
recommended_credentials = ceil(min_credentials * safety_factor)
```

Where `safety_factor` is 1.3 at Tier 1 (rotation impact is high relative to small pool size), 1.2 at Tier 2, and 1.2 at Tier 3.

**Per-tier starting values** (assuming `maxConcurrentSessions: 10` per credential and all sessions use one provider):

| Parameter                             | Tier 1 | Tier 2    | Tier 3       |
| ------------------------------------- | ------ | --------- | ------------ |
| Peak concurrent sessions              | ~100   | ~1,000    | ~10,000      |
| min\_credentials (formula)            | 10     | 100       | 1,000        |
| Recommended credentials (with margin) | **13** | **120**   | **1,200**    |
| `maxConcurrentSessions` per credential | 10    | 10        | 10           |
| Rotation impact per credential removed | 7.7%  | 0.8%      | 0.08%        |

> **Tier 1 note:** With only 13 credentials, removing one during rotation reduces pool capacity by ~7.7%, temporarily limiting concurrency to ~117 sessions instead of 130. For Tier 1 deployments where peak load approaches the ceiling, either increase `maxConcurrentSessions` per credential (if the provider supports it) or hold a standby credential that is only activated during rotation windows.

> **Cloud provider credentials (Bedrock, Vertex AI, Azure):** Cloud IAM roles and service accounts typically support much higher per-credential concurrency (50–500 depending on API quota limits). For these providers, adjust `maxConcurrentSessions` upward and recalculate — fewer credentials are needed. For example, a Bedrock role with `maxConcurrentSessions: 100` at Tier 3 requires only `ceil(10,000 / 100) * 1.2 = 120` credentials rather than 1,200.

> **Multi-provider deployments:** Each provider's pool is sized independently using the formula above, using the fraction of sessions that will use that provider as `peak_concurrent_sessions_for_provider`. The total credential count across all pools scales with the tier, but individual pools can be smaller if sessions are distributed across providers.

**KMS Sign rate.** Every Lenny-issued JWT costs one KMS `Sign` call ([§10.2](10_gateway-internals.md#102-authentication) "Signing topology"). A credential-lease token is an opaque handle ([§13.3](13_security-model.md#133-credential-flow) "RFC 8693 parameter mapping to Lenny claims", `requested_token_type`) and costs none. The sustained fleet sign rate is approximately `Σ 1 ÷ (token_lifetime − refresh_lead) + operator_mints`, where:
- `Σ 1 ÷ (token_lifetime − refresh_lead)` is summed over every concurrent holder that obtains a new token before `exp` ([§10.2](10_gateway-internals.md#102-authentication) "JWT claims", `expiry`). `token_lifetime` is the lifetime of the holder's token, which is `auth.capabilityTokenTtlSeconds` when the token takes the default. `refresh_lead` is how long before `exp` the holder obtains its next token, which is 60 seconds for a playground bearer ([§27.3.1](27_web-playground.md#2731-oidc-cookie-to-mcp-bearer-exchange) "Caching"). No tier parameter fixes the holder count or an API client's lead, so the operator supplies the holder count from the deployment's playground and API-client population, and the lead for each API client.
- `operator_mints` counts bootstrap admin-credential rotations and platform-admin impersonation bearers, which are infrequent.

The peak sign rate is the same sum evaluated at the deployment's peak count of concurrent holders. Set `kms.signQuotaPerSecond` to the provider's documented asymmetric `Sign` quota for the account and region, and raise the provider quota to at least the peak sign rate. A deployment whose quota is below the peak sign rate returns retryable `503 KMS_SIGNING_UNAVAILABLE` responses during the peak ([§10.2](10_gateway-internals.md#102-authentication) "KMS signing failure mode"). ES256 verification adds tens of microseconds of gateway CPU per authenticated request.

### 17.8.3 Tier Promotion Guide

This subsection provides a structured operator checklist for promoting a deployment from Tier 2 (Growth) to Tier 3 (Scale). The prerequisites are defined in [§4.1](04_system-components.md#41-edge-gateway-replicas); this guide assembles them into an ordered, go/no-go decision workflow.

**When to use this guide:** When sustained active sessions are consistently approaching the Tier 2 ceiling (~800–900 of the 1,000-session target) and the Phase 13.5 load tests are being planned or have completed.

#### Step 1 — Run Phase 13.5 Load Tests

The Phase 13.5 benchmark harness must be executed before any Tier 3 promotion decision is made. The harness validates both gateway capacity and extraction readiness at Tier 2 peak load.

| Test | Pass Criterion | Fail Action |
| ---- | -------------- | ----------- |
| LLM Proxy extraction check | `lenny_gateway_llm_proxy_active_connections / lenny_gateway_active_sessions` sustained below **0.3:1** at Tier 2 peak for ≥15 min | Extract LLM Proxy to dedicated service before proceeding (see [§4.1](04_system-components.md#41-edge-gateway-replicas) extraction triggers) |
| Gateway GC pressure | `lenny_gateway_gc_pause_p99_ms` remains below **50 ms** at Tier 2 peak load | Investigate heap allocation and GC tuning; consider LLM Proxy extraction if not yet done |
| `maxSessionsPerReplica` validation | Phase 2 calibration values are in place (provisionals replaced with benchmark-verified values) | Re-run capacity budget calibration methodology ([§4.1](04_system-components.md#41-edge-gateway-replicas)) |
| KEDA deployment | KEDA is deployed and ScaledObjects are configured | KEDA is mandatory for Tier 3 ([§10.1](10_gateway-internals.md#101-horizontal-scaling)); deploy before proceeding |

#### Step 2 — Go/No-Go Decision

**GO — all of the following must be true:**

1. Phase 13.5 load tests passed all four checks in Step 1.
2. LLM Proxy subsystem has been extracted **or** the proxy-to-session ratio is sustainably below 0.3:1 at Tier 2 peak ([§4.1](04_system-components.md#41-edge-gateway-replicas)).
3. `lenny_gateway_gc_pause_p99_ms` remains below 50 ms at Tier 2 peak load ([§4.1](04_system-components.md#41-edge-gateway-replicas)).
4. `maxSessionsPerReplica` has been empirically calibrated (provisional values replaced); Tier 3 provisional value of 400 is in use only if condition 2 is satisfied, otherwise revert to 200 ([§4.1](04_system-components.md#41-edge-gateway-replicas)).
5. KEDA is deployed and validated ([§10.1](10_gateway-internals.md#101-horizontal-scaling), [§17.8.2](#1782-capacity-tier-reference) Path A).
6. etcd is provisioned as a dedicated cluster or confirmed sufficient for ~800 CRD status writes/s ([§4.6.1](04_system-components.md#461-warm-pool-controller-pod-lifecycle), [§17.8.2](#1782-capacity-tier-reference) controller tuning).

**NO-GO — any of the following blocks promotion:**

- Phase 13.5 tests have not been run or have outstanding failures.
- LLM Proxy ratio exceeds 0.3:1 at Tier 2 peak and extraction is not yet complete.
- `lenny_gateway_gc_pause_p99_ms` exceeds 50 ms under sustained Tier 2 load.
- Provisional `maxSessionsPerReplica` values remain in place without benchmark validation.
- KEDA is not deployed.
- etcd write latency (`etcd_disk_wal_fsync_duration_seconds` p99) consistently exceeds 25 ms under current load ([§16.5](16_observability.md#165-alerting-rules-and-slos) `EtcdWriteLatencyHigh` alert firing).

#### Step 3 — Apply Tier 3 Helm Values

Once all go criteria are satisfied, update the Helm values to the Tier 3 column from [§17.8.2](#1782-capacity-tier-reference):

1. **Gateway:** Set `autoscaling.minReplicas: 5`, `autoscaling.maxReplicas: 30`, KEDA ScaledObject queue-depth target `averageValue: 5`.
2. **`maxSessionsPerReplica`:** Use the benchmark-validated value (default Tier 3 provisional: 400, or 200 if LLM Proxy extraction is incomplete).
3. **Warm pools:** Update `minWarm` to Tier 3 production baseline (1,260 per hot pool, per the "Production `minWarm`" row in [§17.8.2](#1782-capacity-tier-reference)) or delegation-adjusted value from [§17.8.2](#1782-capacity-tier-reference).
4. **Controller tuning:** Apply Tier 3 controller parameters (rate limiters, `--max-concurrent-reconciles: 15`, `statusUpdateDeduplicationWindow: 250ms`).
5. **etcd:** Switch to dedicated etcd cluster or confirm `EtcdWriteLatencyHigh` alert is not firing.
6. **Redis:** Migrate to Redis Cluster topology (6+ nodes) per [§17.8.2](#1782-capacity-tier-reference).

#### Step 4 — Post-Promotion Validation

After applying Tier 3 values, monitor the following for at least 24 hours before declaring the promotion complete:

- `lenny_gateway_gc_pause_p99_ms` — must remain below 50 ms under Tier 3 load.
- `EtcdWriteLatencyHigh` alert — must not fire.
- `WarmPoolLow` alert — must not fire repeatedly (indicates `minWarm` is undersized at the new scale).
- `lenny_pod_claim_queue_wait_seconds` P99 — must remain below 2s.
- `GatewaySessionBudgetNearExhaustion` alert — must not fire more than transiently during initial load ramp.

If any post-promotion check fails, revert the Helm values to the Tier 2 column and re-evaluate the no-go condition that was triggered.

### 17.8.4 Tier Preset Files

Each supported capacity tier ships with a Helm value preset that overrides a defined subset of the base chart values:

- `deploy/helm/lenny/values-tier1.yaml`
- `deploy/helm/lenny/values-tier2.yaml`
- `deploy/helm/lenny/values-tier3.yaml`

The preset for a given tier overrides the Section-25-dependent fields enumerated in [§25.4](25_agent-operability.md#254-the-lenny-ops-service) "lenny-ops Helm Values" — specifically `monitoring.alertThresholds.*` (tighter thresholds at higher tiers), `backups.retention.*` (longer retention at higher tiers), `ops.events.streamMaxLen` (larger buffer at higher tiers), `ops.selfHealth.checkIntervalSeconds` (10 s at Tier 2/3, 30 s acceptable at Tier 1), and `monitoring.acknowledgeNoPrometheus` (defaults `false` at Tier 2/3 so that missing Prometheus is a blocking configuration error). The comment header of each preset file lists the base values it overrides; deployers layer the preset on top of the base `values.yaml` with `helm upgrade --values values.yaml --values values-tierN.yaml`.

### 17.8.5 Mandatory `lenny-ops` Deployment

`lenny-ops` ([§25.4](25_agent-operability.md#254-the-lenny-ops-service)) is **mandatory in every Lenny installation**, regardless of tier. There is no supported topology without it. The canonical component layout — including the headless `lenny-gateway-pods` service, the `lenny-ops-leader` Lease, the `lenny-backup-sa` ServiceAccount, the NetworkPolicies, and the PodDisruptionBudget `lenny-ops` — is summarized in [§25.16](25_agent-operability.md#2516-deployment-topology-summary) and rendered by the chart described in §17.1. Attempts to disable `lenny-ops` via Helm values are rejected at chart validation: the platform depends on `lenny-ops` for backup orchestration, platform-upgrade choreography, drift detection, and the agent operability surface that `lenny-ctl` and autonomous agents consume.

### 17.8.6 Image Registry and Air-Gap

The Helm chart's `platform.registry.*` values are the single source for all Lenny component image references (gateway, `lenny-ops`, controllers, `lenny-backup`). The canonical value block is documented in [§25.4](25_agent-operability.md#254-the-lenny-ops-service) "lenny-ops Helm Values"; in summary:

- `platform.registry.url` — the registry host and root path to use for all Lenny images. Empty means "use the Lenny-published registry".
- `platform.registry.pullSecretName` — Kubernetes `ImagePullSecret` for private registries.
- `platform.registry.requireDigest` — when `true`, all image references MUST be digest-pinned (no tag-only references). Required for supply-chain-strict deployments.
- `platform.registry.overrides` — per-component registry overrides (e.g., point only `lenny-ops` at a mirrored path).

**Air-gapped deployments** ([§25.8](25_agent-operability.md#258-platform-lifecycle-management) Air-Gapped Support) mirror all Lenny-published images into a private registry, set `platform.registry.url` to that registry, and rely on `--skip-preflight` for environments where the preflight Job cannot reach the mirrored registry before it is populated. The procedure is documented in `docs/deployment/air-gap.md`. The chart's `ImageResolver` shared package (`pkg/common/registry/resolver.go`) composes every image reference from `platform.registry.*`, ensuring the gateway, `lenny-ops`, controllers, `lenny-backup`, and the warm-pool controller all honor the same registry configuration.

### 17.9 Deployment Answer Files

> **Note:** Prior to this section, Sections 17.8.1 (Operational Defaults), 17.8.2 (Capacity Tier Reference), and 17.8.4 (Tier Preset Files) provide per-tier sizing and tunable defaults.

Lenny's data store layer (Postgres, Redis, object storage) is accessed exclusively through pluggable interfaces ([Section 12.6](12_storage-architecture.md#126-interface-design)). The implementation behind each interface varies by deployment environment. Rather than collapsing that variability onto a single "profile" axis, Lenny ships a catalog of **answer files** composed along several orthogonal dimensions. Each answer file is a normal Helm values fragment; operators layer them with `helm install -f base.yaml -f answer-file.yaml -f values-tierN.yaml -f overrides.yaml`.

**Design principle.** Lenny must not depend on any single cloud provider. Cloud-managed backends use provider-native services for operational simplicity; self-managed backends are always a fully supported first-class path. Helm values select the active backends; the gateway and controllers are unaware of which backend is active.

#### 17.9.1 Composition Dimensions

Every Lenny installation is described by a tuple of orthogonal choices. The catalog is organized so that each dimension maps to a separate answer-file stanza; files can be mixed and matched.

| Dimension | Values | Drives |
|---|---|---|
| **Environment** | `local` \| `dev` \| `staging` \| `prod` | Production mode (see **Production mode.** below), alert thresholds, log verbosity, `LENNY_DEV_MODE`, TLS strictness, `acknowledgeNoPrometheus` default |
| **Cluster type** | `laptop` (k3s/kind) \| `eks` \| `gke` \| `aks` \| `openshift` \| `vanilla` (generic k8s) | CNI assumptions, StorageClass defaults, cloud-provider IAM integration, LoadBalancer behavior |
| **Backends** | `cloud-managed` \| `self-managed` \| `embedded` | Postgres (RDS/CloudSQL/Azure DB vs CloudNativePG/Patroni vs in-process in-memory store), Redis (ElastiCache/Memorystore/Azure Cache vs Sentinel/Cluster vs in-process in-memory store), object storage (S3/GCS/ABS vs MinIO vs in-process in-memory store) |
| **Capacity tier** | `tier1` \| `tier2` \| `tier3` | Gateway replica counts, warm-pool baselines, controller rate limiters, Redis topology — see [§17.8.2](#1782-capacity-tier-reference) |
| **Isolation profile** | `baseline` \| `sandboxed` (gVisor) \| `hypervisor` (Kata) | Default RuntimeClass for seeded runtimes, T4 webhook requirements |

**Production mode.** A deployment runs in production mode when its Environment is `prod`. The Environment is carried by the `--environment` flag. The chart renders that flag from its single `environment` value on the gateway, the Token Service, lenny-ops, and the preflight Job. The gateway, the Token Service, and lenny-ops read the `LENNY_ENV` environment variable when started without the flag, and the flag takes precedence when both are set. The value is compared exactly, with no case folding and no whitespace trimming. The gateway, the Token Service, and lenny-ops refuse to start when the value is non-empty and is not one of `local`, `dev`, `staging`, or `prod`. An unset value means the deployment is not in production mode. `staging` is not production mode. Wherever this specification makes the behavior of a Lenny component depend on production mode, on running in production, or on a production deployment, that behavior applies when the Environment is `prod`. No other flag, environment variable, or chart value turns production mode on or off. Operator guidance addressed to production deployments in general does not depend on this definition.

Each dimension has an independent default so that operators only need to override the axes that differ from the chart base. An `eks-small-team.yaml` answer file, for example, declares cluster type = `eks` and backends = `cloud-managed` but leaves environment and capacity tier to be specified separately.

#### 17.9.2 Answer File Catalog

The chart ships with the following curated answer files under `deploy/helm/lenny/answers/`. Each is documented with a comment header that lists the dimensions it sets and the dimensions it leaves open:

| Answer file | Dimensions fixed | Typical layering |
|---|---|---|
| `answers/laptop.yaml` | cluster=`laptop`, backends=`embedded`, environment=`local`, tier=`tier1` | Used as-is; equivalent to `lenny up` ([§17.4](#174-local-development-mode-lenny-dev)) |
| `answers/docker-compose.yaml` | cluster=n/a, backends=`self-managed` (containerized), environment=`dev` | Layered with `values-tier1.yaml` (capacity) for Compose-Mode dev installs ([§17.4](#174-local-development-mode-lenny-dev)) |
| `answers/eks-small-team.yaml` | cluster=`eks`, backends=`cloud-managed` (RDS + ElastiCache + S3), environment=`prod`, tier=`tier1` | Layered with `values-tier1.yaml` or `values-tier2.yaml` depending on load |
| `answers/eks-production.yaml` | cluster=`eks`, backends=`cloud-managed`, environment=`prod`, tier=`tier2` (Tier 3 capable) | Layered with `values-tier2.yaml` or `values-tier3.yaml` |
| `answers/gke-production.yaml` | cluster=`gke`, backends=`cloud-managed` (CloudSQL + Memorystore + GCS), environment=`prod` | Layered with `values-tierN.yaml` |
| `answers/aks-production.yaml` | cluster=`aks`, backends=`cloud-managed` (Azure DB + Azure Cache + ABS), environment=`prod` | Layered with `values-tierN.yaml` |
| `answers/openshift-self-managed.yaml` | cluster=`openshift`, backends=`self-managed` (CloudNativePG + Redis Sentinel + MinIO), environment=`prod` | Layered with `values-tierN.yaml` |
| `answers/bare-metal-self-managed.yaml` | cluster=`vanilla`, backends=`self-managed`, environment=`prod` | Layered with `values-tierN.yaml` |
| `answers/airgap-self-managed.yaml` | cluster=`vanilla`, backends=`self-managed`, `platform.registry.*` set to a private mirror, `preflight.skipNetworkProbes: true` | Layered with `values-tierN.yaml`; requires operator to set mirror details |

**Adding new answer files.** Operators may publish their own answer files in their own repos (e.g., `answers/acme-eks.yaml`). Files are just values fragments; no plugin registration is required. The chart CI lints every shipped answer file against `values.schema.json` ([§17.6](#176-packaging-and-installation)) so that committed files cannot drift out of sync with the schema.

**Wizard integration.** The `lenny-ctl install` wizard ([§17.6](#176-packaging-and-installation)) auto-suggests an answer-file base from the detection phase (e.g., `eks-small-team.yaml` when AWS EKS is detected). Operators who prefer hand-written values can skip the wizard entirely and run `helm install -f <answer-file>.yaml -f values-tierN.yaml -f overrides.yaml` directly — both paths are first-class.

**Tier layering.** The capacity tier is intentionally a separate file (`values-tier1.yaml`, `values-tier2.yaml`, `values-tier3.yaml`, see [§17.8.4](#1784-tier-preset-files)) rather than baked into every answer file. Operators promote between tiers by swapping the tier file without rewriting the base answer file.

#### 17.9.3 Cloud-Managed Backends

Answer files whose **backends** dimension is `cloud-managed` omit PgBouncer, Redis Sentinel, and MinIO resources and reference provider-native endpoints instead. Provider-native services handle HA, replication, scaling, patching, and backups.

| Component                         | Cloud-Managed Equivalent                     | Provider Examples                                                           | Notes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| --------------------------------- | -------------------------------------------- | --------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Postgres**                      | Managed relational database with multi-AZ HA | AWS RDS for PostgreSQL, GCP Cloud SQL, Azure Database for PostgreSQL        | Same schema, same RLS enforcement. Managed service handles failover, backups, encryption at rest.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| **Connection pooler** (PgBouncer) | Provider connection proxy                    | AWS RDS Proxy, GCP Cloud SQL Auth Proxy, Azure PgBouncer (built-in)         | Must support transaction-mode pooling for RLS compatibility ([Section 12.3](12_storage-architecture.md#123-postgres-ha-requirements)). RDS Proxy supports `SET LOCAL` in transaction mode. Cloud SQL Auth Proxy terminates IAM auth but does not pool — if using Cloud SQL, deploy PgBouncer or pgcat alongside it, or use AlloyDB with built-in pooling. **`connect_query` limitation:** Most cloud-managed proxies do **not** support `connect_query` or an equivalent initialization hook, so the `__unset__` sentinel cannot be set on connection checkout. Deployments using such proxies **must** rely on the per-transaction tenant validation trigger (`lenny_tenant_guard`) as the sole programmatic defense against stale `app.current_tenant` values from prior connections — see [Section 12.3](12_storage-architecture.md#123-postgres-ha-requirements) for details. The preflight Job verifies this trigger exists when `connectionPooler = external`. |
| **Redis**                         | Managed cache/data store with HA             | AWS ElastiCache for Redis, GCP Memorystore for Redis, Azure Cache for Redis | Same AUTH + TLS requirements. ElastiCache Cluster Mode and Memorystore provide the horizontal sharding that self-managed Redis Cluster provides at Tier 3. Logical concern separation ([Section 12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes)) maps to separate ElastiCache replication groups or Memorystore instances.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| **Object storage** (MinIO)        | Provider-native object storage               | AWS S3, GCP Cloud Storage, Azure Blob Storage                               | `ArtifactStore` interface uses S3-compatible API; S3 and GCS are natively compatible. Azure Blob requires the S3-compatible gateway or a thin `ArtifactStore` implementation using Azure SDK. Encryption at rest is provider-managed (enabled by default on all three providers). **Versioning and lifecycle rules must be configured by the deployer** — see [Cloud Object Storage Lifecycle Requirements](#1794-cloud-object-storage-lifecycle-requirements) below.                                                                                                                                                                                                                    |

**Helm configuration (cloud-managed):**

```yaml
backends: cloud-managed  # selected by the answer file; see §17.9.2

postgres:
  # No PgBouncer Deployment created; gateway connects through provider proxy
  connectionPooler: external # "external" = provider-managed, "pgbouncer" = self-managed
  dsn: "postgres://..." # Provider-issued endpoint (e.g., RDS Proxy endpoint)
  readDsn: "postgres://..." # Read replica endpoint (provider reader endpoint)

redis:
  provider: external # "external" = provider-managed, "sentinel" / "cluster" = self-managed
  endpoints:
    - "rediss://elasticache-primary.example.com:6379"
  # For Tier 3 concern separation, configure per-role endpoints:
  # coordinationEndpoints: [...]
  # quotaEndpoints: [...]
  # cacheEndpoints: [...]

objectStorage:
  provider: s3 # "s3" | "gcs" | "azure" | "minio"
  bucket: "lenny-artifacts"
  region: "us-east-1"
  # Encryption, versioning, lifecycle managed by provider
```

#### 17.9.4 Cloud Object Storage Lifecycle Requirements

Cloud-managed object storage buckets must be configured with the same lifecycle rules that [Section 12.5](12_storage-architecture.md#125-artifact-store) mandates for MinIO — bucket versioning (to prevent accidental overwrites during checkpoint upload) and delete-marker / noncurrent-version expiration (to prevent `ListObjects` performance degradation at scale). The Helm chart post-install Job configures these rules for MinIO via `mc ilm add`. For cloud providers, the deployer must apply equivalent rules before installation; the preflight Job validates them (see [Checks performed](#checks-performed) in [Section 17.6](#176-packaging-and-installation)).

**Required rules (all providers, bucket-wide — no prefix filter):**

| Rule | Setting | Rationale |
|---|---|---|
| Bucket versioning | Enabled | Prevents accidental overwrites of checkpoint objects |
| Delete-marker expiration | 1 day | Prevents delete-marker accumulation from degrading `ListObjects` |
| Noncurrent-version expiration | 1 day | Removes superseded object versions after GC deletion |

**Per-provider configuration:**

**AWS S3:**
```json
{
  "Rules": [
    {
      "ID": "lenny-delete-marker-expiry",
      "Status": "Enabled",
      "Filter": {},
      "Expiration": { "ExpiredObjectDeleteMarker": true }
    },
    {
      "ID": "lenny-noncurrent-version-expiry",
      "Status": "Enabled",
      "Filter": {},
      "NoncurrentVersionExpiration": { "NoncurrentDays": 1 }
    }
  ]
}
```
Apply with: `aws s3api put-bucket-versioning --bucket <bucket> --versioning-configuration Status=Enabled` then `aws s3api put-bucket-lifecycle-configuration --bucket <bucket> --lifecycle-configuration file://lenny-lifecycle.json`

**GCP Cloud Storage:**
```json
{
  "lifecycle": {
    "rule": [
      {
        "action": { "type": "Delete" },
        "condition": { "isLive": false, "daysSinceNoncurrentTime": 1 }
      },
      {
        "action": { "type": "Delete" },
        "condition": { "isLive": true, "daysSinceCustomTime": 1, "matchesPrefix": [], "numNewerVersions": 1 }
      }
    ]
  }
}
```
Apply with: `gcloud storage buckets update gs://<bucket> --versioning` then `gcloud storage buckets update gs://<bucket> --lifecycle-file=lenny-lifecycle.json`

**Azure Blob Storage:**
Azure Blob versioning and lifecycle management are configured via Storage Account policies:
```json
{
  "rules": [
    {
      "name": "lenny-version-expiry",
      "enabled": true,
      "type": "Lifecycle",
      "definition": {
        "actions": {
          "version": { "delete": { "daysAfterCreationGreaterThan": 1 } }
        },
        "filters": { "blobTypes": ["blockBlob"] }
      }
    }
  ]
}
```
Apply with: `az storage account blob-service-properties update --account-name <account> --enable-versioning true` then `az storage account management-policy create --account-name <account> --policy @lenny-lifecycle.json`

> **Note:** Azure Blob does not natively emit S3-style delete markers. When using the Azure Blob S3-compatible gateway, delete markers are emulated; noncurrent-version expiration is sufficient to bound storage growth.

#### 17.9.5 Self-Managed Backends

Answer files whose **backends** dimension is `self-managed` deploy PgBouncer, Redis Sentinel (or Cluster), and MinIO as Kubernetes workloads alongside Lenny's own components. Use this when deploying on bare-metal, on-premises Kubernetes, or any environment without managed database/cache services.

| Component             | Self-Managed Implementation                          | Notes                                                                                        |
| --------------------- | ---------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| **Postgres**          | CloudNativePG operator or Patroni on Kubernetes      | See [Section 12.3](12_storage-architecture.md#123-postgres-ha-requirements) for HA, encryption, backup requirements.                                    |
| **Connection pooler** | PgBouncer Deployment (2+ replicas) with PDB          | See [Section 12.3](12_storage-architecture.md#123-postgres-ha-requirements) for sizing, pool mode, readiness probe, and monitoring.                     |
| **Redis**             | Redis Sentinel (Tiers 1–2) or Redis Cluster (Tier 3) | See [Section 12.4](12_storage-architecture.md#124-redis-ha-and-failure-modes) for topology, TLS, AUTH, failure behavior, and concern separation triggers. |
| **Object storage**    | MinIO with erasure coding                            | See [Section 12.5](12_storage-architecture.md#125-artifact-store) for HA topology, encryption, tenant isolation, and GC.                      |

**Helm configuration (self-managed):**

```yaml
backends: self-managed  # selected by the answer file; see §17.9.2

postgres:
  connectionPooler: pgbouncer
  pgbouncer:
    replicas: 2
    poolMode: transaction
    defaultPoolSize: 25
    # See Section 17.8 for per-tier sizing

redis:
  provider: sentinel # "sentinel" | "cluster"
  sentinels:
    - "redis-sentinel-0.redis:26379"
    - "redis-sentinel-1.redis:26379"
    - "redis-sentinel-2.redis:26379"

objectStorage:
  provider: minio
  endpoint: "http://minio.lenny-system:9000"
  bucket: "lenny-artifacts"
```

#### 17.9.6 Embedded Backends (Embedded Mode)

Answer file `answers/laptop.yaml` selects backends=`embedded`, the mode used by `lenny up` ([§17.4](#174-local-development-mode-lenny-dev) Embedded Mode): in-process in-memory stores inside the gateway pod (an in-memory Postgres-compatible store, an in-memory Redis, and an in-memory blob store) plus embedded k3s. This state is ephemeral and lost on `lenny down`. On Linux this mode requires zero external cloud or cluster dependencies; on macOS and Windows it requires Docker Desktop, which supplies the Linux VM the embedded k3s runs in (see [§17.4](#174-local-development-mode-lenny-dev) Embedded Mode). This mode is the primary path for laptop-scale evaluation of Lenny. Source Mode (`make run`) and Compose Mode (`docker compose up`) are developer-oriented paths for contributors, documented in [§17.4](#174-local-development-mode-lenny-dev).

#### 17.9.7 Backend-Invariant Requirements

Regardless of backend selection (`cloud-managed`, `self-managed`, or `embedded`), the following requirements apply uniformly:

- **Transaction-mode pooling** for Postgres connections (RLS compatibility)
- **RLS checkout defense:** Either `connect_query` sentinel (self-managed PgBouncer) **or** per-transaction tenant validation trigger (cloud-managed poolers without `connect_query` support) — exactly one must be active per deployment; see [Section 12.3](12_storage-architecture.md#123-postgres-ha-requirements). Embedded Mode runs the in-memory Postgres-compatible store, which carries no RLS trigger.
- **Redis AUTH + TLS** (no plaintext connections, no unauthenticated access): Redis is deployed with `tls-auth-clients yes` and plaintext port disabled (`port 0`); PgBouncer is deployed with `client_tls_sslmode = require`. See [Section 10.3](10_gateway-internals.md#103-mtls-pki) for the full server-side enforcement requirements, startup TLS probe, and integration test requirements (NET-004). Embedded Mode runs an in-process in-memory Redis inside the gateway pod and is exempt from AUTH/TLS.
- **Tenant key prefix** (`t:{tenant_id}:`) enforced at the Redis wrapper layer
- **S3-compatible API and presigned `PUT` capability minting** for object storage. The §10.1 checkpoint upload path grants the agent pod a signed, single-key URL, so a backend that cannot sign cannot serve pod-based checkpointing. Every cloud and self-managed provider above can mint a single-key presigned `PUT`, but the T4 per-tenant-encryption binding differs by backend and is not a uniform signed-header property:

  | Provider | Presign primitive | T4 per-tenant key binding |
  |:--|:--|:--|
  | MinIO | `PresignHeader` | SSE-KMS headers folded into the SigV4 signature |
  | AWS S3 | `PresignClient.PresignPutObject` | SSE-KMS fields on the signed `PutObjectInput` |
  | GCS | V4 signed URL | per-tenant bucket with a bucket-default CMEK (no per-request CMEK on the signed XML path) |
  | Azure Blob | account-key SAS | container-level default encryption scope with override prevention (SAS carries no encryption scope, CPK, or Content-Length) |

  For GCS and Azure a T4-capable deployment MUST be configured with the required bucket CMEK or container default encryption scope; the gateway asserts this at startup and the §17.6 preflight check enforces it, and a deployment that is not so configured fails closed before serving a T4 tenant. The Embedded Mode blob store implements the same `ArtifactStore` interface and selects a signing backend (an embedded MinIO, or a `Presigner` over the in-process store) so it too mints a single-key presigned `PUT`; Embedded Mode is not checkpoint-free (see [§17.9.6](#1796-embedded-backends-embedded-mode)).
- **Encryption at rest** for all persistent stores (exempt in Embedded Mode, which prints the non-suppressible production-warning banner documented in [§17.4](#174-local-development-mode-lenny-dev))
- **Interface contracts** ([Section 12.6](12_storage-architecture.md#126-interface-design)) are identical across backends — the gateway does not branch on backend selection

