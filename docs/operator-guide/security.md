---
layout: default
title: Security
parent: "Operator Guide"
nav_order: 5
---

# Security

{: .note }
> **Reviewing Lenny for security or compliance? Start at [Security Principles](security-principles).** That page describes the design posture and the mapping from Lenny primitives to SOC 2, ISO 27001, HIPAA, FedRAMP, PCI DSS, and GDPR clauses. This page is the **configuration reference** operators use to turn those controls on.

> **Reviewer shortcuts by framework.** If you're evidencing a specific framework, these sections are usually where the material lives:
>
> - **SOC 2 (CC6/CC7):** [RBAC](#rbac-model) · [Audit Logging](#audit-logging) · [Credential Leasing](#credential-leasing) · [Network Policies](#network-policies)
> - **HIPAA (§164.312):** [KMS Integration](#kms-integration) · [mTLS](#mtls-gateway-to-pod) · [Audit Logging](#audit-logging) · [GDPR Erasure](#gdpr-erasure) (tier deadlines)
> - **FedRAMP / NIST 800-53:** [Data Classification](#data-classification) · [Network Policies](#network-policies) (IMDS blocking) · [Cosign Image Verification](#cosign-image-verification) · [Audit Logging](#audit-logging)
> - **PCI DSS v4.0:** [Credential Leasing](#credential-leasing) · [RBAC](#rbac-model) · [Network Policies](#network-policies) · [mTLS](#mtls-gateway-to-pod)
> - **GDPR:** [GDPR Erasure](#gdpr-erasure) · [Data Classification](#data-classification) · [Audit Logging](#audit-logging)

This page is the configuration reference for every security-related control in Lenny: mTLS, OIDC/OAuth 2.1, the Token Service, KMS integration, credential leasing, the LLM Proxy, pod security controls, network policies, RBAC, and audit logging.

For the *why* — the design principles behind these controls and how they map to common compliance frameworks — read [Security Principles](security-principles) first. Lenny does not claim any certification; the principles page describes the control primitives Lenny provides and the framework clauses those primitives are designed to support in your deployment.

---

## mTLS (Gateway-to-Pod)

All communication between gateway replicas and agent pods uses mutual TLS (mTLS) provisioned by cert-manager.

### Certificate Lifecycle

- **Issuer:** cert-manager `ClusterIssuer` creates per-pod certificates
- **Certificate TTL (per component):**
  - Gateway replicas: 24h
  - Agent pods: 4h
  - Controller: 24h
  - Token Service: 24h
- **Renewal:** cert-manager auto-renews certificates at 2/3 lifetime
- **Idle pod replacement:** The WarmPoolController proactively replaces any idle pod whose certificate will expire within 30 minutes

### Gateway mTLS Identity

Each gateway replica has a **distinct mTLS identity**:
- Compromise of one replica is attributable and revocable independently
- Certificates are scoped to the replica's ServiceAccount
- The Token Service validates per-replica identity on every credential request
- Replicas forward session requests to each other over mutual TLS on port 50054 (`gateway.holderForwardPort`). Each replica presents its gateway certificate and accepts only a peer that presents the gateway certificate. The receiving replica re-checks the client's credential on the forwarded request. A forwarded platform tool call from an agent carries no client credential, so the receiving replica runs it as the calling session that the forwarding replica names. In the `lenny-system` namespace, the `allow-gateway-ingress` and `allow-gateway-egress` policies admit only gateway pods on port 50054.

### SPIFFE Trust Domain

SPIFFE (Secure Production Identity Framework for Everyone) is the identity framework Lenny uses to give each pod a verifiable cryptographic identity. Deployers **MUST** override `global.spiffeTrustDomain` (default: `lenny`) for shared-cluster deployments to prevent cross-deployment pod impersonation. Each Lenny deployment sharing a cluster must use a unique trust domain. Additionally, set `global.saTokenAudience` to a deployment-specific value (default: `lenny-gateway-default`).

```yaml
global:
  spiffeTrustDomain: "prod.lenny.example.com"
  saTokenAudience: "lenny-prod"
```

Failure to override these values in a shared cluster allows pods from one Lenny deployment to present valid pod identities belonging to another deployment's trust domain, enabling credential lease theft.

### Alert

The `CertExpiryImminent` warning alert fires when any mTLS cert expiry is less than 1 hour away, indicating a cert-manager failure.

---

## OIDC / OAuth 2.1 Authentication

### Client Authentication

The gateway authenticates all client requests via OIDC (OpenID Connect, the identity-provider layer on top of OAuth 2.0) and OAuth 2.1:

```yaml
auth:
  oidc:
    issuerUrl: "https://auth.example.com"
    clientId: "lenny-api"              # the audience every identity-provider token must carry
  tenantIdClaim: "tenant_id"           # OIDC claim for tenant extraction
```

### Tenant ID Extraction

| Configuration | Behavior |
|---|---|
| Single-tenant mode (`auth.multiTenant: false`, the default) | `tenantIdClaim` is ignored; all requests use the `default` tenant |
| Multi-tenant mode (`auth.multiTenant: true` with `tenancy.mode: multi`) | Gateway reads `tenantIdClaim` from a validated OIDC ID token and `tenant_id` from a gateway-issued token |

**Rejection conditions:**

| Condition | Response |
|---|---|
| Claim absent or empty string | `401 Unauthorized` with error code `TENANT_CLAIM_MISSING` |
| Claim value names no registered tenant, or names a tenant in the `deleting` or `deleted` state | `403 Forbidden` with error code `TENANT_NOT_FOUND` |

Both rejection reasons are logged (INFO level, with `user_id` and `jti`) and emitted as `auth_failure` audit events.

---

## Token Service

### Architecture

The Token Service runs as a **separate process** with its own ServiceAccount and KMS access:

- Only component with KMS decrypt permissions for downstream OAuth tokens
- Gateway replicas call the Token Service over mTLS
- Gateway replicas receive short-lived access tokens, never refresh tokens or KMS keys
- 2+ replicas with `PodDisruptionBudget` (`minAvailable: 1`)
- Serves the canonical `POST /v1/oauth/token` endpoint (RFC 6749 + RFC 8693 token exchange) for bearer-token minting. The gateway mints a fixed set of tokens in process instead (see below), and both components sign with the same ES256 key

### What It Manages

1. **Connector credentials** -- OAuth tokens for external tools and agents (GitHub, Jira, etc.) accessed via registered connectors
2. **LLM provider credentials** -- API keys, cloud IAM roles for backing LLMs
3. **Bearer tokens** -- admin tokens, `a2a_delegation` child tokens, credential-lease tokens, agent-operability scoped tokens. Most tokens minted by Lenny flow through the RFC 8693 token-exchange path, either by direct caller request (self and service-principal rotation) or by internal Token Service calls (credential leasing). RFC 8693 semantic preservation is enforced: scope may only narrow, `delegation_depth` may only increase, audience may not broaden, and `caller_type` may not elevate. A caller that exchanges another user's token, including as the subject of an `a2a_delegation` child mint, must narrow its scope strictly, the `actor_token` of a child mint must belong to the caller, and a web playground bearer cannot be the subject or actor of an exchange that mints a token. Revoking a token through the Token Service also revokes every token derived from it, including a token rotated from it, so a holder who rotates a leaked token loses the rotated token when the leaked token is revoked. The same link lets a holder revoke the user's current token when the holder has a token the user has rotated away from and also a valid token of the user's, such as a second leaked token or a token the holder derived from the leaked token before the rotation. The holder presents the valid token as the caller and revokes the rotated-away token, and the revocation reaches the token the user rotated to and every token derived from it, including delegation children. The holder gains no access this way, and the user regains a valid token by signing in again. When more than one of a user's tokens may have leaked, or a leaked token may have been exchanged before the user rotated away from it, fully revoke the user with `POST /v1/admin/users/{userId}/invalidate` in `full_revoke` mode, which revokes every token issued to the user whatever it was derived from, every child token minted with any token of the user as its `actor_token`, including a token the platform has no record of, and every token derived from those tokens, including the tokens other users derived from them. A full revoke also cancels the user's sessions and keeps the user from starting sessions or reconnecting, and the admin API has no call that lifts it. After a hard disable or a full revoke, `/v1/oauth/token` refuses every token of the user as the caller, the subject, or the actor of an exchange, and as the caller of a revocation request, whether or not the token has an issued-token record, such as an identity provider ID token. The Token Service accepts a revocation request only from the token's own user or from a `tenant-admin` or `platform-admin` of the same tenant, and refuses one whose caller token is revoked. Every exchange that mints a token also refuses a revoked caller token. A child mint's scope must be granted by its `actor_token`'s scope as well as by its subject's, so a child is never broader than the token that delegates it. A revocation request can name a token the Token Service has no record of, which it then records as revoked, and a web playground bearer is recorded as derived from the token pasted into the playground, so revoking that token revokes the bearer. A platform-admin impersonation bearer carries the impersonating administrator's `scope` claim and expires no later than the administrator's own bearer. The gateway mints the following tokens in process, without going through `/v1/oauth/token`: the bootstrap admin credential (`lenny-ctl admin users rotate-token --user lenny-admin` calls the dedicated `POST /v1/admin/users/{user}/rotate-token` route, and the gateway mints the new admin token and patches the `lenny-admin-token` Secret), platform-admin impersonation bearers, and web playground bearers. A token that either component signs verifies on every gateway replica, every Token Service replica, and `lenny-ops`. The gateway records each platform-admin impersonation bearer in the issued-token index, so the bearer can be revoked like any other recorded token. The bearer is revoked when an administrator ends the impersonation session with `DELETE /v1/admin/impersonation/{id}`, when the target user is fully revoked, when the administrator's own bearer that started it, or a token that bearer was derived from, is revoked through the Token Service's revocation request, or when the bearer is revoked by its token id. The revocation request finds the impersonation sessions to end through a record the gateway writes in the administrator's own tenant when the session starts, so it reads and writes only the tenants that record names and writes no `cross_tenant_read` audit event. An impersonation bearer cannot create a session; the refusal is audited. Every gateway replica refuses a revoked bearer. A gateway replica learns of a revocation from an event on Redis and from a read of the revoked tokens in Postgres, which it repeats every 30 seconds and also runs each time Redis confirms its subscription, at startup and after each reconnect. Two reads that subscription confirmations start begin at least the reconnect spacing apart, which is 5 seconds by default, so a Redis connection that keeps dropping causes at most one such read per replica per spacing in addition to the reads every 30 seconds. A confirmation that comes sooner waits until the spacing has passed, and a value of zero starts every such read at once. The gateway flag `--revocation-reconnect-spacing` (environment variable `LENNY_REVOCATION_RECONNECT_SPACING`) sets the spacing, and an install from the Helm chart sets it with the value `auth.revocationReconnectSpacing`, a duration such as `5s`, which the chart renders into that flag. A replica that misses a revocation event therefore applies the revocation at its next successful read, which comes at most 30 seconds later while its reads succeed. When it missed the event because its subscription was down or not yet confirmed, the read on the next confirmation starts at most the reconnect spacing after the subscription is up, or when a read already running ends, and applies the revocation when it succeeds. A replica whose last successful read started more than 90 seconds ago refuses every bearer with `503 token_validation_unavailable` until a read succeeds, so a replica that cannot reach Postgres admits a bearer whose revocation event it missed for at most 90 seconds. `lenny-ops` refuses a revoked bearer after its next successful revocation-set read from Postgres, which it attempts every 30 seconds. Any gateway replica can list or end an impersonation session.

Two settings bound the work a revocation does. Each exchange that mints a token from another token is one link deeper in that token's lineage, and `/v1/oauth/token` refuses an exchange whose parent token is `auth.tokenLineageMaxDepth` links deep, 32 by default, with `invalid_grant` and the description `lineage_depth_exceeded`; a web playground bearer is exempt. A revocation request's walk of the derived tokens, and the token step of a full revoke, hold the tenant's audit lock while they run, so every token issuance and audit write of that tenant waits for them. Each runs under the statement timeout `auth.tokenRevocationTimeoutMs`, 5000 ms by default, and a walk that reaches it, or cannot take the lock within the audit lock's acquisition timeout, revokes nothing: the revocation request answers the retryable `503 REVOCATION_TIMEOUT`, and the full revoke reports the failure as partial-failure detail. Raise the timeout for a tenant whose users derive long or wide token trees, and keep it short enough that the issuances queued behind the lock do not time out themselves. Both values are Helm values that the chart passes to `lenny-token-service`, and `auth.tokenRevocationTimeoutMs` also to `lenny-gateway`.

### Token Storage

| Token Type | Storage | Encryption |
|---|---|---|
| Refresh tokens | Postgres | Envelope encryption via KMS |
| Access tokens (cache) | Redis | Encrypted, short-lived |
| Per-user OAuth tokens | Postgres (via Token Service) | KMS-encrypted at rest |

### Failure Handling

The gateway wraps Token Service calls in a circuit breaker:

| Condition | Impact |
|---|---|
| Token Service unavailable | Existing leases continue; new credential-requiring sessions fail (retryable) |
| Sessions without credentials | Unaffected |
| Cached leases | Continue until lease expiry (grace period) |

The `TokenServiceUnavailable` critical alert fires when the circuit breaker has been in open state for > 30 seconds.

---

## KMS Integration

### Envelope Encryption

Lenny uses envelope encryption for sensitive data:

1. A Data Encryption Key (DEK) encrypts the actual data
2. The DEK is encrypted (wrapped) by a Key Encryption Key (KEK) in KMS
3. Only the Token Service has KMS decrypt permissions

### Supported KMS Providers

| Backend | Purpose |
|---|---|
| AWS KMS | JWT signing, DEK wrapping, etcd Secret encryption (EKS) |
| GCP Cloud KMS | JWT signing, DEK wrapping, etcd Secret encryption (GKE) |
| Azure Key Vault | JWT signing, DEK wrapping, etcd Secret encryption (AKS) |

All three cloud providers sign Lenny-issued JWTs with ES256 (ECDSA over P-256 with SHA-256): AWS KMS with key spec `ECC_NIST_P256`, GCP Cloud KMS with algorithm `EC_SIGN_P256_SHA256`, and Azure Key Vault with algorithm `ES256`. The private signing key stays in the KMS; the gateway and the Token Service send the digest to the KMS `Sign` operation and receive the signature. The `kms.provider: local` setting derives the keys from a master key for development and is refused in a production deployment.

### What Gets Encrypted

| Data | Encryption Method |
|---|---|
| OAuth refresh tokens | Envelope encryption via KMS |
| LLM provider API keys | Kubernetes Secrets (etcd at-rest encryption) |
| Redis token cache | Application-level encryption |
| Credential lease tokens | Short-lived, signed JWTs |

### Upload Token

The upload token is the credential that authorizes a session's pre-start uploads and its `FinalizeWorkspace`. The client generates it for each session, 43 to 128 base64url characters drawn from at least 32 random bytes, and sends only its SHA-256 digest, in `uploadTokenDigest`, on the request that creates the session (`POST /v1/sessions`, `POST /v1/environments/{name}/sessions`, `POST /v1/sessions/{id}/derive`, or `POST /v1/sessions/{id}/replay`). No response carries the token, and the gateway never stores it. The session row records the digest, an expiry at the session's creation time plus `--max-created-state-timeout-seconds` (300 seconds by default), and, once a `FinalizeWorkspace` succeeds, the consumed mark. A stored idempotency record holds no upload token, because no response carries one.

On every upload and finalize request, after the route's ownership check, the gateway reads the session row and refuses the request with `401 UPLOAD_TOKEN_INVALID` when the row does not exist, when the session has no upload phase, when the `X-Lenny-Upload-Token` header is absent or is not 43 to 128 base64url characters, or when the header's SHA-256 differs from the recorded digest, compared in constant time. It refuses an unset or passed expiry with `401 UPLOAD_TOKEN_EXPIRED` and a consumed token with `410 UPLOAD_TOKEN_CONSUMED`. Every check reads the row, so every replica answers alike without a shared key. A session that `POST /v1/sessions/start` creates, and a child session that a delegation creates, has no upload phase, and the gateway refuses every token for it. Those routes, every other route, and every MCP tool refuse a request that carries `uploadTokenDigest` with `400 VALIDATION_ERROR`, so a parent runtime cannot set the digest of a child session.

The consumed mark refuses a token only on the session that consumed it, so single use holds per session. The gateway cannot check the entropy of a token from its digest. A weak or reused token exposes the pre-start window of that client's own session to a holder of another credential of the same user, the exposure any credential of the user already carries once the session runs. A token reused for a later session is accepted there once the earlier session has left `created` and `finalizing`. The gateway refuses a digest that another session of the same user records while that session is in `created` or `finalizing` with `400 VALIDATION_ERROR` and `details.reason` `digest_in_use`, which the partial unique index `idx_sessions_upload_token_digest_live` enforces under concurrent creates. The refusal names no session and concerns only the caller's own sessions. The client documentation states the generation rule.

The audit event `session.finalize_workspace` carries no material derived from the upload token. An analyst correlates it with the `session.upload` events of the same session through the session id.

#### Upgrading to client-chosen upload tokens

The release that introduces client-chosen upload tokens changes the session-creation contract, so upgrade the clients (the client SDKs, the `lenny` CLI, and any direct API client) together with the gateway: a create request without `uploadTokenDigest` is refused with `400 VALIDATION_ERROR`. Migration 0208 adds the column `sessions.upload_phase` (`secret` for a session whose creation recorded a digest, `none` otherwise, default `none`) and the partial unique index `idx_sessions_upload_token_digest_live` on `(tenant_id, user_id, upload_token_digest)` for sessions in `created` or `finalizing`. The migration marks every existing session `none`, and the gateway refuses the `.`-separated HMAC token that an earlier release returned, so an upload token issued before the upgrade stops working at once. A client recreates a session that was in `created` at the upgrade.

While replicas of the earlier release and of this release run side by side during a rolling upgrade, uploads and finalize fail for a session that the other version handles. A replica of the earlier release ignores `uploadTokenDigest`, records the digest of the HMAC token it mints, and records no upload phase marker, so a replica of this release refuses the session's uploads and finalize with `401 UPLOAD_TOKEN_INVALID`. A replica of the earlier release checks an HMAC token, so it refuses the client-chosen token of a session that a replica of this release created with `401 UPLOAD_TOKEN_INVALID`. Finish the gateway rollout before upgraded clients create sessions, and expect a client to recreate a session that failed during the rollout.

#### Removal of the upload-token signing keys

The release after client-chosen upload tokens removes the ring of upload-token signing keys, which signed no upload token after that change. Migration 0210 drops the table `platform_signing_keys` with its keys, and keeps `sessions.upload_token_consumed_at`. The gateway no longer reads the KMS alias `platform:upload-token-signing`, and the flags `--signing-key-refresh-interval`, `--signing-key-publish-lead`, and `--upload-token-key-rotation-interval`, the route `POST /v1/admin/upload-token-keys/rotate`, the `lenny-ops` tool `admin.rotate_upload_token_keys`, and the audit event `platform.upload_token_key_rotated` are removed. A replica of the earlier release that is still running when the migration applies can no longer reload or rotate its keys, which affects no upload token, and a replica of the earlier release that starts after the migration exits, because it cannot read the table. After the upgrade:

- Remove the `platform:upload-token-signing` entry from `kms.aliases`.
- When no other `kms.aliases` entry names the same KMS key, revoke the `Encrypt` and `Decrypt` grant of the `lenny-gateway` ServiceAccount on that key and schedule the key's deletion in the KMS. A key that another entry also names, such as `platform:credential-leases`, keeps its grant.
- Remove the three flags, and the environment variables `LENNY_SIGNING_KEY_REFRESH_INTERVAL`, `LENNY_SIGNING_KEY_PUBLISH_LEAD`, and `LENNY_UPLOAD_TOKEN_KEY_ROTATION_INTERVAL`, from any deployment that sets them. The gateway exits on an unknown flag.

---

## Credential Leasing

### Credential Pool Model

Credentials are organized into pools with health tracking and lease management:

```yaml
credentialPools:
  - name: anthropic-prod
    provider: anthropic_direct
    deliveryMode: proxy
    maxLeases: 50
    credentials:
      - id: key-1
        secretRef: anthropic-key-1
```

### Delivery Modes

**Proxy mode** (recommended):

1. Pod sends LLM requests to the gateway's LLM Proxy (port 8443)
2. Gateway validates the lease token
3. Gateway injects the real API key
4. Gateway forwards to the upstream LLM provider
5. **Key never enters the pod**

**Direct mode** (default for single-tenant; permitted in multi-tenant only with `sandboxed` or `microvm` isolation):

1. Gateway writes the API key to the session's credential file at `/run/lenny/slots/{sessionId}/credentials.json` on the pod
2. Pod contacts the LLM provider directly
3. Credential file is removed on session end, and re-leased per session on a recycling pod

The combination of `deliveryMode: direct` + `isolationProfile: standard` (runc) is **blocked by admission control** in multi-tenant mode — a container escape under runc would expose materialized credential material across tenants. Pool registration returns `DirectModeStandardIsolationMultiTenantRejected`.

### Credential Lifecycle

```
Available → Leased → (Active use) → Released → Available
                ↓
         Rate-limited → Cooldown → Available
                ↓
           Revoked → (requires re-enable)
```

### Emergency Credential Revocation

When a credential is compromised:

```bash
lenny-ctl admin credential-pools revoke-credential \
  --pool anthropic-prod \
  --credential key-1 \
  --reason "Key exposed in logs"
```

This immediately:
1. Terminates all active leases against the credential
2. Removes the credential from the assignable pool
3. Emits a `credential.revoked` billing event
4. Fires the `CredentialCompromised` alert if active leases persist > 30s

---

## LLM Proxy

### Architecture

The LLM Proxy is the gateway subsystem that talks to LLM providers on behalf of agent pods. It runs inside the gateway process (it's one of four internal subsystem boundaries), which means agent pods never hold real provider API keys — keys live only in the gateway's in-memory credential cache. On every request, the subsystem validates the pod's lease token, verifies the pod's cryptographic identity, runs the `PreLLMRequest` / `PostLLMResponse` interceptor chain, converts between the agent pod's dialect (OpenAI or Anthropic, per the pool's `proxyDialect`) and the upstream provider's wire format, injects the real upstream API key from the gateway's in-memory credential cache, forwards to the upstream provider, and extracts authoritative token usage from the response.

**See also:** [`external-llm-proxy.md`](external-llm-proxy.md) for deployers who want to route traffic through an external LLM gateway (LiteLLM, Portkey, cloud-managed) as the upstream.

### Security posture

- Real API keys live only in the gateway process's in-memory credential cache. They are never written to disk, never placed on tmpfs, and never entered into the agent pod's environment, memory, filesystem, or network path.
- Agent-pod wire format is provider-agnostic. Runtimes use standard OpenAI or Anthropic SDKs; the upstream provider can change without any runtime code change.
- The translator runs inside the gateway process. It has no separate pod identity; outbound provider connections use the gateway pod's network identity.
- Credential rotation does not interrupt traffic. The gateway's credential cache is refreshed atomically on lease rotation; the next outbound call reads the new key. No reload signal, no file replacement, no SIGHUP.
- Lease revocation is enforced before the translator runs. Expired or revoked leases are rejected by the subsystem's lease check before any upstream call is attempted.

### Network Isolation

Only pods in pools with `deliveryMode: proxy` can reach the Lenny proxy port (8443). The NetworkPolicy `allow-pod-egress-llm-proxy` is applied selectively using the `lenny.dev/delivery-mode: proxy` label. The gateway pod's own egress to upstream providers is governed by `allow-gateway-egress-llm-upstream` (see [§13.2](../../spec/13_security-model.md#132-network-isolation) NET-046).

### Token Counting

In proxy mode, the gateway's translator extracts `input_tokens` and `output_tokens` directly from the upstream LLM response metadata. These upstream-extracted counts are **authoritative** -- `ReportUsage` calls from pods are ignored, preventing malicious runtimes from underreporting.

---

## Pod Security Controls

### Security Context

Every agent pod runs with:

| Control | Value |
|---|---|
| User | Non-root (specific UID/GID) |
| Capabilities | All dropped |
| Root filesystem | Read-only |
| Writable paths | tmpfs (`/tmp`), workspace, sessions, artifacts |
| Credentials | No standing credentials; short-lived lease only. Object-store access is granted as a gateway-minted presigned capability (single key, single method, exact `Content-Length` on a `PUT`, short expiry), never as an object-store credential. |
| File delivery | Gateway-mediated for all session inputs and outputs. Checkpoint chunk objects are the one exception: the agent pod `PUT`s them to, and on resume and at a derived or replayed session's first bind `GET`s them from, object storage against gateway-minted presigned capabilities. The gateway remains the sole authority that resolves the key, validates the tenant prefix, and signs. No shared storage mounts. |

### Adapter-Agent Boundary

The adapter-agent connection within a pod is secured via:

- **Primary:** `SO_PEERCRED` UID check + manifest nonce
- **Fallback (gVisor):** Nonce + per-connection HMAC challenge-response

Nonce-only mode is an operator opt-in for a confirmed gVisor `SO_PEERCRED` divergence, rather than an automatic reaction. After confirming the divergence (the Phase 3.5 `SO_PEERCRED` integration tests), the operator sets `Runtime.spec.requireSoPeercred: false` on the affected runtime, and the pool that references it must carry `acknowledgeNonceOnlyAuth: true`. A pool referencing a nonce-only runtime without the acknowledgment is rejected by the gateway pool admission path. When an acknowledged pool renders nonce-only pods, the platform surfaces the state: the WarmPoolController sets `SOPeercredDisabled=True` on each `AgentPod` and `SecurityDegradedMode=True` on the `PodSet`, and the bundled `PoolSecurityDegraded` alert fires on the `lenny_pool_security_degraded` gauge. The setting returns to `requireSoPeercred: true` when the divergence is fixed, and is re-evaluated when the container runtime version changes. See [nonce-only-mode](../runbooks/nonce-only-mode.md).

### Runtime Supervisor

On every sidecar pod of a `type: agent` runtime, the first process of the runtime container is the runtime supervisor, a platform binary that launches and ends the runtime process at the adapter's request over the intra-pod `CH-SUPERVISE` socket ([Pod Lifecycle](../runtime-author-guide/lifecycle.md#runtime-supervisor)).

- **Trust basis.** The supervisor runs at the agent UID, on the untrusted side of the adapter-agent boundary. The adapter sends every request, the supervisor sends only its `ready` report, replies, and exit reports, and no byte a runtime writes crosses the socket. Each end checks the other's UID with `SO_PEERCRED`. The connection is made before any runtime code exists in the pod, because the supervisor is the runtime container's first process and launches nothing before the adapter asks it to; in nonce-only mode that ordering alone identifies both ends. The supervisor is a static binary with no program interpreter that loads no library, clears its environment first, opens only `/proc` and platform volumes without following symbolic links, and marks itself non-dumpable, so runtime code with every capability dropped cannot attach to it or read its memory. Work that reads runtime-controlled data, and every `cleanupCommands` command, runs in a forked worker that holds no connection to the adapter. The binary runs from a read-only mount that an init container fills from the supervisor's own digest-pinned image.
- **Signals.** A fault signal (SIGSEGV, SIGBUS, SIGFPE, or SIGILL) that a runtime sends the supervisor is blocked and has no effect, while a fault in the supervisor itself ends it. Every other catchable signal a runtime sends it is ignored. A runtime can kill or freeze its own pod's supervisor with SIGKILL or SIGSTOP where the container runtime does not make the init of a process namespace immune to them. The effect is confined to that pod: a killed or frozen supervisor ends the adapter's link to it, and the pod retires.
- **What rests on it.** A `restart` pod's decision to give a later session a newly launched runtime process rests on the supervisor's attested end and sweep. Tenant isolation does not rest on it, because the tenant pin applies on every pool.
- **Property self-test.** At startup the supervisor tests that its non-dumpable mark resists same-UID inspection, that its kill reaches a double-forked descendant, and whether it is immune as the namespace init to SIGKILL and SIGSTOP. The adapter logs each failed property. A failed non-dumpable mark or kill reach keeps a `restart` pod from becoming ready; no property gates a `keep` pod. Run the same self-test against a RuntimeClass with `lenny-ctl preflight supervisor --runtime-class <name> --config <values.yaml>`, and run it again when the container runtime version changes.
- **Image signing.** Set `controller.supervisorImage` to the supervisor image pinned by digest from the release registry. The cosign webhook verifies its signature as it verifies every other agent-pod image (see [Cosign Image Verification](#cosign-image-verification)), and the controller creates no pod for a sidecar `type: agent` pool while the value is empty.
- **Process limits.** On runc without user namespaces, a runtime that fork-bombs its container exhausts process IDs shared with the node. Set a pod PID limit (the kubelet's `podPidsLimit`) and a node-level process limit to bound it.

---

## Network Policies

### Default-Deny Foundation

Every agent namespace starts with a default-deny-all policy:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: default-deny-all
  namespace: lenny-agents
spec:
  podSelector: {}
  policyTypes: [Ingress, Egress]
```

### Allowed Communication Paths

| Policy | Direction | Source/Destination | Port |
|---|---|---|---|
| `allow-gateway-ingress` | Ingress | Gateway pods | 50051 (gRPC) |
| `allow-pod-egress-base` | Egress | Gateway pods, CoreDNS | 50051, 53 |
| `allow-pod-egress-llm-proxy` | Egress | Gateway pods (proxy-mode only) | 8443 |
| `allow-pod-egress-otlp` | Egress | OTLP collector (when configured) | 4317 |
| `allow-pod-egress-internet` | Egress | External (internet-egress pools) | Configurable |

### Provider-Direct Egress Profile

Pools with `egressProfile: provider-direct` receive a supplemental policy that allows outbound traffic to LLM provider endpoints only (Anthropic, OpenAI, AWS Bedrock, GCP Vertex). CIDR ranges are maintained in the Helm values (`egressCIDRs.providers`) and must be updated by deployers when provider endpoints change.

**Mutual exclusivity with proxy delivery:** A pool **cannot** use `deliveryMode: proxy` with `egressProfile: provider-direct`. The proxy mode routes all LLM traffic through the gateway to prevent API keys from reaching pods, but `provider-direct` gives pods a direct network path to providers -- combining them creates an incoherent security posture. The correct pairings are:

- `deliveryMode: proxy` with `egressProfile: restricted` (traffic goes only to the gateway proxy)
- `deliveryMode: direct` with `egressProfile: provider-direct` (pod contacts provider directly with a short-lived lease)

Pool registration validation rejects configurations that violate this constraint with an `InvalidPoolEgressDeliveryCombo` error.

### IMDS Blocking

Network policies block cloud metadata service (IMDS) addresses via `except` clauses on supplemental policies that include broad CIDR rules. The blocked addresses are:

- `169.254.169.254/32` (AWS/GCP/Azure IPv4 IMDS)
- `fd00:ec2::254/128` (AWS IPv6 IMDS)
- `100.100.100.200/32` (Alibaba Cloud IMDS)

These are configurable via the `egressCIDRs.excludeIMDS` Helm value. Deployers can extend the list for additional cloud providers. The base `allow-pod-egress-base` policy implicitly blocks IMDS because it is an allowlist-only policy (gateway gRPC + DNS only). Supplemental policies (`provider-direct`, `internet`) carry explicit `except` blocks.

### Internet Egress Profile

Pools with `egressProfile: internet` receive a supplemental policy that allows external traffic while excluding cluster-internal CIDRs:

```yaml
spec:
  podSelector:
    matchLabels:
      lenny.dev/egress-profile: internet
  egress:
    - to:
        - ipBlock:
            cidr: 0.0.0.0/0
            except:
              - 10.0.0.0/8          # Pod CIDR
              - 172.16.0.0/12       # Service CIDR
              - 169.254.169.254/32  # IMDS (AWS/GCP/Azure IPv4)
              - fd00:ec2::254/128   # IMDS (AWS IPv6)
              - 100.100.100.200/32  # IMDS (Alibaba Cloud)
```

`egressProfile: internet` requires a `sandboxed` or `microvm` isolation profile — pool admission rejects the combination with `standard` (runc).

The `NetworkPolicyCIDRDrift` critical alert fires when the configured exclusion CIDRs no longer match actual cluster CIDRs.

### Dedicated CoreDNS

Agent namespaces use a dedicated CoreDNS deployment (not the cluster-wide `kube-dns`) to:
- Apply DNS-level filtering and rate limiting
- Log DNS queries for security auditing
- Isolate agent DNS from cluster DNS failures

The `DedicatedDNSUnavailable` critical alert fires when all dedicated CoreDNS replicas have zero ready pods.

---

## RBAC Model

### Platform Roles

| Role | Scope | Capabilities |
|---|---|---|
| `platform-admin` | Cluster-wide | Full admin API access across all tenants; manage runtimes, pools, global configuration |
| `tenant-admin` | Per-tenant | Full access scoped to own tenant; user management, quotas, credential pools, legal holds |
| `tenant-viewer` | Per-tenant | Read-only access to own tenant's sessions, runtimes, pools, usage, configuration |
| `billing-viewer` | Per-tenant | Read-only access to usage and metering data for own tenant; no session content |
| `user` | Per-tenant | Create and manage own sessions; read other users' sessions only through a custom role a tenant-admin assigns |

### Kubernetes RBAC

| ServiceAccount | Namespace | Purpose | Key Permissions |
|---|---|---|---|
| `lenny-gateway` | `lenny-system` | Gateway replicas | Read/write AgentPod CRDs, read Secrets; KMS `Sign` and `GetPublicKey` on every key that `platform:jwt-signing`, `platform:jwt-verify`, or `platform:audit-signing` names, `GetPublicKey` on the key that `platform:audit-verify` names and on each key that `audit.retiredReceiptKeyIds` lists, and `Encrypt` and `Decrypt` on the key that `platform:credential-leases` names and on each `tenant:<id>` key |
| `lenny-gateway` | `credentials.namespace` | Credential Secret writer | `create`, `update`, `delete`, and `deletecollection` on `secrets`, with no `get`, `list`, `watch`, or `patch` |
| `lenny-controller` | `lenny-system` | Warm Pool Controller | Full AgentPod CRD management |
| `lenny-token-service` | `lenny-system` | Token Service | KMS decrypt; namespace-wide `get` on `secrets` in `credentials.namespace`, with no `list` or `watch`; KMS `Sign` and `GetPublicKey` on every key that `platform:jwt-signing` or `platform:jwt-verify` names |
| `lenny-ops-sa` | `lenny-system` | `lenny-ops` | KMS `GetPublicKey` on every key that `platform:jwt-signing` or `platform:jwt-verify` names; no `Sign` |

---

## Audit Logging

### Audit Event Properties

Every audit event includes:
- `session_id`, `tenant_id`, `trace_id`, `span_id`
- Structured error codes (TRANSIENT/PERMANENT/POLICY/UPSTREAM)
- Timestamp and sequence number

### Wire Format -- OCSF v1.1.0

Every audit event that leaves the Postgres hot tier (SIEM forwarding, pgaudit sink, webhook subscribers, `/v1/admin/audit-events` query responses) is serialized as an [OCSF v1.1.0](https://schema.ocsf.io/1.1.0/) JSON record. OCSF is the single wire format with no alternative format switch. The hash chain is computed over the canonical Postgres tuple (not OCSF bytes), so OCSF translation cannot affect chain integrity. See [Audit (OCSF wire format)](audit-ocsf.md) for the full field mapping, SIEM delivery configuration, and verifier guidance.

### Credential-Sensitive Exclusions

RPCs that handle credentials (`AssignCredentials`, `RotateCredentials`, and `ProbeSecretAccess` when its request names a key, because the response then carries a credential value) are excluded from:
- Payload-level logging
- gRPC access logs
- OTel trace span attributes

Only RPC name, lease ID, provider type, Secret name, and outcome are recorded.

### Audit Chain Integrity

Audit events use a hash chain for tamper detection:
- Each event references the hash of the previous event (`prev_hash`)
- Startup chain-continuity check detects gaps
- `AuditChainGap` alert fires if a broken chain is detected

Each `audit_log` row stores its own hash in the `row_hash` column: the SHA-256 of the row's canonical hash tuple as the INSERT wrote it. A row's `prev_hash` is the `row_hash` of the row before it, so the gateway appends a row by reading the tail row's `row_hash` under the tenant's audit advisory lock. No database role can change `row_hash`. The `lenny_erasure` role, which a GDPR erasure writes with, can update only the `payload` and `payload_canonical_json` columns, and the `lenny_audit_immutability` trigger refuses any UPDATE that changes `row_hash`, in erasure mode as well. The erasure-mode bypass of the trigger (`lenny.erasure_mode`) covers other UPDATEs and DELETEs only.

Every verifier recomputes each row's hash from its stored columns and compares it with `row_hash`: the chain verifier of the audit query API, the startup and periodic chain-continuity checks, the periodic redaction receipt scan, and an external verifier. A row whose recomputed hash differs from `row_hash` is `broken`, unless it carries the redaction marker and a signature-verifying redaction receipt whose `original_hash` equals `row_hash` and whose `new_hash` equals the recomputed hash, in which case it is `redacted_gdpr`. A rewrite of a row's payload without such a receipt therefore reads `broken` at the rewritten row itself, wherever the row sits: the tenant's newest row, which no later row links to yet, and a `gdpr.*` row kept before the start of the link checks are covered too. A row inserted with a `row_hash` other than its hash reads `broken` too. A database superuser can rewrite `row_hash` together with the content; the external SIEM copy (`audit.siem.endpoint`), which a database superuser cannot modify, is the record to compare against in that case.

The `lenny_audit_immutability` trigger also checks every INSERT into `audit_log`. It takes the tenant's audit advisory lock, reads the tenant's tail row, and refuses the INSERT when any of the following holds, for every database role and also in a transaction that sets `lenny.erasure_mode`:

- The new row's `prev_hash` differs from the tail's `row_hash`, or, when the tenant has no row, from the genesis sentinel. This refuses a forked chain written by code that bypasses the lock.
- The new row's `sequence_number` is not above the tail's, so no row is written anywhere but after the tail.
- The new row's `sequence_number` is above the last value the tenant's audit sequence (`audit_seq_` followed by 40 hexadecimal digits derived from the tenant id) has handed out, or the sequence does not exist or has handed out no value, so no row is written ahead of the sequence, which would leave every later append of the tenant below the tail and refused.
- The new row's `created_at` is more than `audit.maxCreatedAtSkewSeconds` (default 300, between 1 and 86400) seconds ahead of the database clock at the INSERT. The bound covers the clock difference between a gateway replica and the database, and it limits how long a row with a future `created_at` holds the audit retention sweep. Deferred and buffered writes carry a `created_at` in the past and are not affected.

A refused INSERT fails the audit write in the same way as any failed INSERT: the transaction rolls back and the caller's audit write fails. The gateway's own appends hold the lock across the tail read and the INSERT, so in normal operation the trigger refuses none of them. The [audit-chain-gap runbook](../runbooks/audit-chain-gap.md) describes how a refusal appears and what each one means.

The trigger reads the `created_at` bound from the `audit_integrity_settings` table. The `lenny-migrate` Job, which runs before each `helm install` and `helm upgrade`, writes the value of `audit.maxCreatedAtSkewSeconds` into that table, and only the migration role, which owns that table, holds any privilege on it. The trigger reads the bound through the `SECURITY DEFINER` function `lenny_audit_max_created_at_skew_seconds()`, so `lenny_app` and `lenny_erasure` hold no grant on the table and no role the trigger guards can change the bound. A change of `audit.maxCreatedAtSkewSeconds` takes effect at the next `helm upgrade`. Both functions schema-qualify every table and function they name and run with a `search_path` that puts `pg_temp` last, so a temporary table a session creates cannot stand in for the tail or the bound. The trigger also refuses an INSERT in a transaction that is not `READ COMMITTED`, whose snapshot would hide rows committed while it waited for the lock, and an INSERT whose `created_at` is not finite. A database superuser can disable or replace the trigger; the gateway's startup check and the periodic integrity check refuse or report an audit trigger that is disabled, no longer fires on INSERT, has lost its INSERT checks, or no longer puts `pg_temp` last in its `search_path`. A replica whose clock runs more than `audit.maxCreatedAtSkewSeconds` ahead of the database has every audit write it stamps with that clock refused, so keep the replicas' clocks within the bound.

### Redaction Receipt Signing Key

A GDPR erasure rewrites the payload of a dead-lettered audit row in place and writes a signed redaction receipt for the row. The receipt is the record that tells an authorized redaction apart from a tamper, so the chain verifier reports the rewritten row `redacted_gdpr` only when its receipt's signature verifies, and `broken` otherwise.

The receipt key is an ES256 (ECDSA over P-256 with SHA-256) key held in the KMS. The erasure job sends the digest of each receipt to the KMS `Sign` operation, as the JWT signer does, so the private key never leaves the KMS on a cloud provider and every gateway replica signs with the same key. Each receipt records the identifier of the key that signed it. The KMS key is created with the same key specification as the JWT signing key: `ECC_NIST_P256` on AWS KMS, `EC_SIGN_P256_SHA256` on GCP Cloud KMS, and `ES256` on Azure Key Vault.

Two reserved aliases in `kms.aliases` name the receipt keys:

| Alias | Key | Use |
|---|---|---|
| `platform:audit-signing` | The current receipt key | Signs every new receipt and verifies receipts it signed. Required on a cloud provider. |
| `platform:audit-verify` | The previous receipt key | Verifies receipts signed before the last rotation, and never signs. Optional. |

Each alias maps to an immutable key-version reference, as the JWT aliases do: an AWS key ID or key ARN, a GCP `cryptoKeyVersions/<n>` resource name, or an Azure `<name>@<version>` reference. The reference is the key identifier receipts record, so the gateway refuses to start when a receipt alias maps to an AWS alias name or an unversioned GCP or Azure key. The gateway loads the public keys of both aliases at startup and does not start when it cannot.

To rotate the receipt key, create a new key version and roll the gateway out twice, starting the second rollout only after the first has completed on every gateway replica:

1. Map `platform:audit-verify` to the new reference. When `platform:audit-verify` named an earlier reference, add that reference to `audit.retiredReceiptKeyIds` in the same rollout. Every replica then trusts the new key and still signs with the current one.
2. Swap the two mappings, so that `platform:audit-signing` names the new reference and `platform:audit-verify` names the previous one. Receipts signed before the rotation keep verifying through `platform:audit-verify`. An external verifier that caches the key set reads `GET /v1/admin/audit-receipt-keys` again after the first rollout completes and before the second starts, so that it trusts the new key before any receipt is signed with it.

Each replica loads the trusted receipt keys when it starts and keeps them until it restarts. A rotation in one rollout that changes both aliases at once lets a replica that has restarted sign a receipt with the new key while a replica that has not restarted does not trust it, so on that replica the redacted row reads `broken` and `AuditRedactionReceiptMissing` fires until it restarts, and an external verifier that read `GET /v1/admin/audit-receipt-keys` from it refuses the receipt. The gateway reads the public key of each listed key identifier from the KMS by the identifier itself at startup, and does not start when it cannot read one or when an identifier does not name one key version, as for the aliases. Receipts signed by a listed key keep verifying after any number of rotations. A listed key also verifies any receipt forged with it, so when a receipt key is rotated because it may have been misused, review the receipts it signed before adding it to the list, and remove the gateway's permission to sign with a retired key where the KMS allows it while keeping `GetPublicKey`. A receipt whose key neither alias names and the list does not hold does not verify, its row reads `broken`, and the `AuditRedactionReceiptMissing` alert fires, so a database writer cannot authorize a redaction with a key of its own. Keep each retired receipt key version enabled in the KMS, and its identifier in `audit.retiredReceiptKeyIds`, for as long as receipts it signed are retained, which is `audit.gdprRetentionDays` (default 2555 days). The gateway ServiceAccount needs `GetPublicKey` on every listed key.

A receipt authorizes only the redacted content it was signed for. The chain verifier and the periodic receipt scan recompute the redacted row's content hash and require it to equal the receipt's signed `new_hash`, so a redacted row whose payload is rewritten again after its receipt was signed reads `broken` and fires `AuditRedactionReceiptMissing`. A row that has a receipt counts as redacted even when its payload no longer carries the redaction marker, so writing a row back to its pre-redaction content is detected in the same way. An erasure redacts a row at most once: the erasure job skips rows that already carry the redaction marker, and the redacted payload names no user, so the erasure of another user the same row named finds nothing left to redact.

The erasure job redacts only rows whose OCSF translation state is `dead_lettered`, and the application role `lenny_app`, which runs the OCSF translator, sets that state. A compromised application role can mark an ordinary audit row `dead_lettered`, and the next erasure of a user the row names then redacts it with a valid receipt, so the row verifies as a lawful redaction and its original content is gone from `audit_log`. The SIEM copy keeps the original of a row the translator had already forwarded, so configure `audit.siem.endpoint` where this matters. A row marked `dead_lettered` before the translator read it never reaches the SIEM.

External verifiers read the trusted public keys from `GET /v1/admin/audit-receipt-keys`. [Audit (OCSF wire format)](audit-ocsf.md#verifying-redaction-receipts) describes how a verifier checks a receipt.

### Compliance Profiles

| Profile | Requirements |
|---|---|
| `soc2` | SIEM required for regulated tenants; 365-day retention |
| `fedramp` | SIEM required; pgaudit enabled; grant-check interval enforced |
| `hipaa` | SIEM required; 6-year audit retention; 6-year billing retention |
| `none` | No additional requirements (default) |

**Downgrade ratchet.** `complianceProfile` is subject to a strict one-way ratchet ordered `none < soc2 < fedramp < hipaa`. In-place lowering via `PUT /v1/admin/tenants/{id}` is rejected with `422 COMPLIANCE_PROFILE_DOWNGRADE_PROHIBITED` -- the profile may be tightened but never silently loosened. This mirrors the `workspaceTier` stricter-only rule (see Data Classification below). Legitimate wind-down (e.g., contract end-of-life, tenant migration, data-surface fully remediated) uses the dedicated `POST /v1/admin/tenants/{id}/compliance-profile/decommission` endpoint: `platform-admin` scope only, with `acknowledgeDataRemediation: true` and a required `justification`, plus a free-text `remediationAttestations` list describing the data-surface steps taken (e.g., "BAA-held PHI separately erased via /v1/admin/users/{userId}/erase jobs J-1, J-2"). The endpoint emits the critical `compliance.profile_decommissioned` audit event and raises the `CompliancePostureDecommissioned` warning alert so SIEM rules can distinguish this transition from generic tenant-update diffs.

### pgaudit Requirement

For regulated compliance profiles (`soc2`, `fedramp`, `hipaa`), `audit.pgaudit.enabled` **must** be set to `true` to provide tamper-evident database audit logging. When enabled, the gateway's startup preflight check validates that the `pgaudit` extension is installed and that `pgaudit.log` includes `DDL` and `ROLE` classes. If validation fails in production mode with a regulated `complianceProfile`, the gateway refuses to start.

```yaml
audit:
  pgaudit:
    enabled: true
    sinkEndpoint: "https://audit-sink.example.com"
```

pgaudit captures any `GRANT`, `REVOKE`, or DDL statement on audit tables -- including those by superusers -- and streams them to an external append-only sink. This closes the residual tamper window that remains between periodic grant checks.

### Cosign Image Verification

Container image signing is verified via a cosign `ValidatingAdmissionWebhook` configured as **fail-closed** (`failurePolicy: Fail`). If the webhook is unavailable, pod admission is blocked for agent namespaces -- no new pods can be scheduled, halting warm pool replenishment.

The verified agent-pod images include the runtime supervisor image (`controller.supervisorImage`), which an init container of every sidecar pod of a `type: agent` runtime runs.

The `CosignWebhookUnavailable` critical alert fires when the cosign webhook endpoint returns errors for > 60 seconds. See the admission webhook outage runbook for recovery steps.

Set the compliance profile per tenant or globally:

```yaml
tenants:
  - name: healthcare-tenant
    complianceProfile: hipaa
```

---

## Data Classification

Lenny uses a 4-tier data classification model configured per-tenant via the `workspaceTier` field:

| Tier | Label | Description |
|---|---|---|
| T1 | Public | No sensitivity constraints |
| T2 | Internal | Standard encryption, configurable retention |
| T3 | Confidential | Encryption at rest, audit logging, data residency enforcement |
| T4 | Restricted | Dedicated node pools, per-tenant KMS key isolation, cross-region transfer prohibited |

Each tier sets escalating requirements for encryption, retention, access control, and audit:

```yaml
tenants:
  - name: sensitive-tenant
    workspaceTier: "T4"
```

When a tenant sets `workspaceTier: T4`, the platform applies Restricted-tier controls to all workspace files, snapshots, and session transcripts. T4 requires dedicated node pools for per-tenant key isolation. The setting is inherited by all environments under the tenant unless explicitly overridden to a **stricter** (never looser) tier.

Idempotency records, the responses the gateway keeps for 24 hours so that a client retry with the same `Idempotency-Key` returns the first response, are T3 Confidential data in Postgres. The gateway files each record under the tenant and the user that sent the request, so [GDPR erasure](#gdpr-erasure) finds and deletes a user's records, and under a digest of the rest of the record's scope: the principal source (`lenny` for a Lenny-issued token, `idp` for an identity-provider token, `agent` for a platform tool call from a session's pod, `service` for a platform service account, and `dev` for the development header path), the session the credential is bound to, the route and its path parameters, the effective audience of a narrowed request, and the key. The `idempotency_keys` table keys a row by `tenant_id`, `subject`, and `scope_digest`. The scope names no identity of the credential, so a client's retry after any token refresh replays its stored response. No stored response holds an upload token, because no response carries one, and the gateway stores no response that carries any other credential, so a reader of the `idempotency_keys` table obtains no credential. The `422 IDEMPOTENCY_KEY_REUSED` refusal carries no hash of the stored request body, which holds the `uploadTokenDigest` of the request that created the record.

Every credential of one user that knows a key and the exact body of a request shares the request's record: a second device of the user, a token narrowed for the same audience, a web playground credential, an `a2a_delegation` token exchanged from the user's token, a refreshed token of a service account, and the development header path. The effective audience keeps the records of two audiences apart, and it protects no credential of a user from another credential of the same user. Before a replay, the gateway runs the route's authorization checks: the permission check of the route, the ownership check of a session route, the check that the credential may create a session on the routes and tools that create one, the user-invalidation check and the processing restriction, the creation fence, the environment check, and the web playground's runtime list. A platform-admin impersonation credential that reuses a user's key and body is refused at replay by the check that it may create a session, and the refusal writes a `token.exchanged` row with `exchange_type` `session_mint_replay`. The gateway does not store a `401` response, an upload-token refusal, the `digest_in_use` refusal, or a refusal whose condition can clear, so a caller of the same user that predicts a key and provokes a refusal does not occupy the key. On `/mcp` the gateway stores only the calls of `lenny/create_session`, `lenny/create_and_start_session`, and `lenny/delegate_task`.

Each row records the credential that stored it, in `stored_by_jti` (the credential's `jti`) and `stored_by_client` (the `azp` claim of an identity-provider token, or its `client_id` claim when it has no `azp`), outside the key. A replay to a request whose `jti` or client differs from the row's increments `lenny_idempotency_replay_other_credential_total`, labelled by `tenant_id` and `source`, and the gateway logs the replay at `INFO` level with the route and both pairs of values. A rise in the counter means the credentials of one user replay each other's stored responses: a user retrying from a second device, a client that refreshes its token between a request and its retry, or another party holding a credential of the user and the user's keys. Compare the counter with the user's sessions and with the `token.exchanged` audit events of the same tenant to tell them apart. The counter does not see a replay between two credentials that carry neither a `jti` nor a client claim: an identity-provider token with neither, a principal of the development header path, a service account token without a `jti`, and a platform tool call from a pod.

The gateway stores or releases a record after the operation ran even when the client disconnects first, within the bound of the gateway flag `--idempotency-final-write-timeout-seconds` (environment variable `LENNY_IDEMPOTENCY_FINAL_WRITE_TIMEOUT_SECONDS`, default 5 seconds; a value of zero or less selects the default). A store that fails within the bound leaves the pending record in place, and a retry with the same key receives `409 IDEMPOTENCY_KEY_IN_FLIGHT` until the record's 24-hour window ends.

Migration 0209, which replaces the `session_id` column with `scope_digest` and adds `stored_by_jti` and `stored_by_client`, empties the table. A request that is in flight while the migration runs, and that the client retries with the same key afterwards, runs again, and a gateway replica that has not been upgraded fails each keyed request with `500 INTERNAL_ERROR` until it runs the new version, so upgrade every replica together. The gateway's boundary normalization clears the `act` claim of an identity-provider token, because only a Lenny token exchange names an acting party, so an actor that the identity provider names reaches neither the caller identity Lenny records nor a token exchanged from the identity-provider token. The idempotency records of `lenny-ops` (`ops_idempotency_keys`) are kept by `lenny-ops` under rules of their own, which this section does not describe and which still store and replay responses that carry credentials, such as an impersonation bearer.

---

## GDPR Erasure

Lenny implements a `DeleteByUser` sequence that covers all storage layers in dependency order, ensuring complete data removal across Postgres, Redis, MinIO, and KMS.

### Erasure Process

- **Processing restriction (Article 18):** Before full deletion, a `processing_restricted` flag can be set on a user, blocking all new session creation while the erasure job runs.
- **Session drain:** Before any data is deleted, the erasure job force-terminates the user's running sessions. When it cannot terminate them, the job fails and the processing restriction stays set.
- **Terminal steps of drained sessions:** After the session drain, and before it deletes any data, the job waits until each terminal session of the user has finished its terminal steps, the final billing event included, and the gateway has released its pod, or until the terminal pipeline budget plus the pipeline wait margin has elapsed since the session ended. The budget is the largest `maxWorkspaceSealDurationSeconds` of any pool plus the gateway's release allowance (`--stream-failure-report-timeout`, default 30 s), and the margin is the gateway's `--terminal-pipeline-wait-margin` (default 30 s), which [Configuration](configuration.md#erasure-and-tenant-deletion-wait) describes. The wait covers sessions with and without a pod, and the job stays in `store_deleting` without recording a failure while it waits. A session whose terminal steps do not record their end, such as one cut by a gateway restart, delays the job by at most one budget plus the margin.
- **Quota checkpoints:** While the processing restriction is set, the gateway's periodic quota checkpoint writes no per-user checkpoint row for the user. Each checkpoint pass records the time it starts before it reads any usage counter. The pass also writes no per-user row for a user whose erasure job completed at or after that start minus the pipeline wait margin (`--terminal-pipeline-wait-margin`, [default 30 seconds](configuration.md#erasure-and-tenant-deletion-wait)), so the row stays deleted after the job's completion clears the restriction. The pass reads the restriction and the job's completion time on the Postgres primary in the transaction that writes the rows, so a checkpoint pass that read the user's usage counter before the job deleted the user's quota data does not write the row again, whether it writes before or after the job completes. The job's completion time comes from the clock of the gateway replica that runs the erasure job, and the pass's start from the clock of the replica that runs the pass, so the margin covers the offset between the two clocks. A user ID that is active again within one margin of its erasure's completion loses the periodic checkpoints of its per-user usage window that start in that margin: with the default 30-second margin, one at the default 30-second `quotaSyncIntervalSeconds`, and up to three at the 10-second minimum. Quota enforcement reads the Redis counters, which the skip does not change, and the skipped checkpoints matter only when a replica crash or a Redis loss in that interval makes the gateway rebuild the counter from the checkpoint. The per-tenant rollup row names no user and is written as before. The final quota checkpoint of a drained session runs before the deletion, because the job waits for the session's terminal steps. When Redis recovers, and on `POST /v1/admin/quota/reconcile`, the gateway restores each user's usage counter for the current window from the checkpoint row, from the usage that the replica keeps in memory for every window it records, and from the totals that live direct-mode sessions report. The erasure job clears only the in-memory usage of the replica that runs it, so before a replica restores a user's window from any of these sources, it reads the user's restriction and completed erasure jobs on the Postgres primary in one transaction. It restores nothing of the window, and discards its in-memory usage, when the restriction is set or when an erasure job of the user completed at or after the start of the window minus the pipeline wait margin. The start of a window is the start of its hour, day, or month in UTC, by the tenant's quota reset period. When that read fails, the replica restores nothing of the user's window, logs the failure, and keeps the in-memory usage for the next restore, which runs on the next Redis recovery or on `POST /v1/admin/quota/reconcile` and restores the window once the Postgres primary answers. When the read finds neither the restriction nor such a job, the replica writes the restored counter to Redis while that transaction still holds the user's row, and commits after the write returns. An erasure job that starts while the replica holds the user's row waits until the write returns before it sets the restriction. When the write returns while the row is held, the job's later deletion of the user's quota data therefore removes the counter that the restore wrote. The completion of an erasure job waits for the write in the same way, and so does any other change to the user's record, such as disabling the user. The wait lasts as long as the restore's Redis write, which the gateway's Redis client ends after its timeouts and retries. The client gives up on a command after its read timeout, 3 seconds by default, which the `read_timeout` query parameter of the Redis URL (`--redis-url` or `--redis-quota-url`) changes. A command that the client sent before that timeout and that reaches Redis only after the timeout, after the erasure job set the restriction, and after the job deleted the user's quota data recreates the user's counter under the raw user ID until the counter expires, two reset periods (two hours, days, or months) after that write. That needs a network delay longer than the client's read timeout plus two Postgres commits. New sessions of the user do not wait for it. When the Redis write fails, the replica restores nothing of the window, logs the failure, and keeps the in-memory usage for the next restore. The per-tenant rollup names no user and is restored as before. A user ID that is active again in the same window as its erasure's completion, or in a window that starts within one margin after it, has that window left out of the restore on every replica, so a Redis loss in that window can leave its counter lower than its usage.
- **Erasure SLA:** 72 hours for T3 data, 1 hour for T4 data.
- **Idempotency records:** The erasure job deletes every idempotency record the user stored, whatever the credential, route, or key it was stored under, before it deletes the user's sessions. A record names only the user who sent the request, so no record of another user holds the erased user's identity. The records of other users in the tenant stay in place. Tenant deletion deletes all of the tenant's idempotency records.
- **Billing pseudonymization:** Configurable per-tenant via `billingErasurePolicy`:
  - `default` -- billing events are pseudonymized using a per-tenant `erasure_salt` (salt is deleted immediately after pseudonymization for GDPR Recital 26 compliance). A `session.completed` event and a periodic `token_usage.checkpoint` event carry no user ID, so an event of either type that the gateway writes after the pseudonymization holds nothing to pseudonymize; [Metering and Billing](configuration.md#event-fields) describes how a consumer finds the user of those events.
  - `exempt` -- billing events retained as-is for financial reconciliation (no pseudonymization occurs)
- **Cryptographic receipt:** An erasure receipt is stored in the audit trail recording each phase's completion timestamp, errors, and final state.

### Initiating Erasure

```bash
# Initiate user-level erasure (returns a job ID)
curl -X POST \
  -H "Authorization: Bearer $LENNY_API_TOKEN" \
  "$LENNY_API_URL/v1/admin/users/<user-id>/erase"

# Check erasure job status
lenny-ctl admin erasure-jobs get <job-id>

# Retry a failed job
lenny-ctl admin erasure-jobs retry <job-id>
```

The `ErasureJobFailed` and `ErasureJobOverdue` alerts fire if the erasure job fails or exceeds its tier-specific deadline.

---

## Content Policy / Request Interceptors

The `RequestInterceptor` chain provides 13 hook phases spanning the full request lifecycle (`PreAuth`, `PostAuth`, `PreRoute`, `PreDelegation`, `PreExportMaterialization`, `PreMessageDelivery`, `PostRoute`, `PreToolResult`, `PostAgentOutput`, `PreLLMRequest`, `PostLLMResponse`, `PreConnectorRequest`, `PostConnectorResponse`). `PreExportMaterialization` is an opt-in, per-exported-file inspection point that fires after `PreDelegation` and before the file is persisted to the child's workspace (enabled by setting `contentPolicy.scanExportedFiles: true` on a `DelegationPolicy`).

### Configuration

Interceptors are configured via the `interceptors` Helm values. External interceptors are invoked via gRPC (like Kubernetes admission webhooks) and can `ALLOW`, `DENY`, or `MODIFY` content at any phase:

```yaml
interceptors:
  - name: content-filter
    endpoint: "dns:///content-filter.lenny-system:50053"
    phases: [PreDelegation, PreLLMRequest]
    timeoutMs: 500
    failPolicy: fail-closed        # fail-closed | fail-open
```

- **`fail-closed`:** Timeout or error is treated as REJECT (recommended for security-critical interceptors)
- **`fail-open`:** Timeout or error is treated as ALLOW

Content policy interceptors can be attached to delegation chains via `contentPolicy.interceptorRef` on `DelegationPolicy` definitions.
