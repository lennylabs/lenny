---
layout: default
title: Authentication
parent: "Client Guide"
nav_order: 1
---

# Authentication

Lenny uses **OIDC/OAuth 2.1** (OpenID Connect, layered on OAuth 2.1) for client authentication. Clients obtain a bearer token from your identity provider and include it on every API request. This page covers how to obtain tokens, register LLM provider credentials, and handle token lifecycle.

---

## Authentication Flow Overview

![OAuth 2.1 flow with three actors: Client, Identity provider, and Lenny gateway. Steps 1 through 4 happen between Client and Identity provider: authorization request, authorization code, token request with the code, then ID token and access token. Steps 5 and 6 happen between Client and Lenny gateway: an API request carrying Authorization Bearer access_token, then a response.](../assets/diagrams/oauth-flow.svg)

<!--
ASCII fallback for the diagram above (oauth-flow):

  Client                     Identity Provider                    Lenny Gateway
    |                                 |                                |
    |==== Authorization Request =====>|                                |
    |<=== Authorization Code =========|                                |
    |==== Token Request (code) ======>|                                |
    |<=== ID Token + Access Token ====|                                |
    |                                 |                                |
    |==== API Request ====================================================>|
    |     Authorization: Bearer <access_token>                              |
    |                                 |                                |
    |<=== Response ========================================================|
-->


### Token Acquisition

Lenny supports two OAuth 2.1 grant types:

#### Authorization Code Flow (interactive users)

For browser-based applications and interactive CLIs:

1. Redirect the user to the identity provider's authorization endpoint
2. Receive the authorization code on your callback URL
3. Exchange the code for tokens at the token endpoint
4. Use the access token as a bearer token in API requests

#### Client Credentials Flow (automated clients)

For CI/CD pipelines, service accounts, and server-to-server integration:

1. Register a client with your identity provider
2. Exchange `client_id` and `client_secret` directly for an access token
3. Use the access token as a bearer token in API requests

---

## Bearer Token Usage

Include the access token in the `Authorization` header of every request:

```
Authorization: Bearer eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9...
```

The gateway validates the token signature, checks expiry, and extracts:

- `user_id`: the authenticated user
- `tenant_id`: the tenant context (see [Tenant Context](#tenant-context))
- Role claims (e.g., `lenny_role`): determines authorization level

### Upload Token

The uploads and the finalize of a session in `created` carry a second credential, the upload token, in the `X-Lenny-Upload-Token` header beside the bearer token. The client generates the upload token, sends only its SHA-256 digest when it creates the session, and keeps the token secret; no response returns it. The [session lifecycle guide](session-lifecycle.md#upload-token) states how to generate, persist, and present it.

### Tenant Context

In multi-tenant deployments, every request is scoped to a tenant. The gateway reads the tenant from the claim configured via `auth.tenantIdClaim` (default: `tenant_id`) in an identity-provider token, and from the `tenant_id` claim in a token the gateway issued:

| Condition | Behavior |
|---|---|
| Single-tenant deployment (`auth.multiTenant: false`) | Tenant claim is ignored; all requests use the built-in `default` tenant |
| Claim present and tenant registered | Request proceeds with the extracted `tenant_id` |
| Claim absent or empty | `401 Unauthorized` with code `TENANT_CLAIM_MISSING` |
| Claim present but tenant not registered, or the tenant is in the `deleting` or `deleted` state | `403 Forbidden` with code `TENANT_NOT_FOUND` |

There is no silent fallback to a default tenant in multi-tenant mode.

### Token Refresh and Expiry

Access tokens have a limited lifetime (configured by your identity provider, typically 1 hour). When a token expires:

- The gateway returns `401 UNAUTHORIZED`
- Your application should use the refresh token to obtain a new access token
- Retry the failed request with the new token

Best practice: refresh proactively before expiry. Most identity providers include an `expires_in` field in the token response.

### Token Rotation and Exchange (`/v1/oauth/token`)

For token lifecycle operations inside Lenny (rotating an admin token or minting a narrowed scoped token for an agent service account) Lenny exposes the OAuth token endpoint `POST /v1/oauth/token` compliant with [RFC 6749 §5](https://www.rfc-editor.org/rfc/rfc6749#section-5) and [RFC 8693 (Token Exchange)](https://www.rfc-editor.org/rfc/rfc8693).

**Example: rotate an admin token.** A rotation names every audience the current token carries in `audience` and leaves `scope` out, so the new token has the same audience and scope as the current one. A request that names fewer audiences, or a narrower scope, is a narrowing rather than a rotation, and it leaves the current token valid.

```http
POST /v1/oauth/token
Content-Type: application/x-www-form-urlencoded
Authorization: Bearer <current_admin_token>

grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Atoken-exchange
&subject_token=<current_admin_token>
&subject_token_type=urn%3Aietf%3Aparams%3Aoauth%3Atoken-type%3Ajwt
&requested_token_type=urn%3Aietf%3Aparams%3Aoauth%3Atoken-type%3Ajwt
&audience=lenny-gateway
```

For a token whose `aud` claim names several audiences, name them all in the one `audience` parameter, separated by spaces, such as `audience=lenny-gateway%20lenny-ops`.

**Example: narrow scope for an automation agent:**

```http
POST /v1/oauth/token
Content-Type: application/x-www-form-urlencoded
Authorization: Bearer <agent_token>

grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Atoken-exchange
&subject_token=<agent_token>
&subject_token_type=urn%3Aietf%3Aparams%3Aoauth%3Atoken-type%3Ajwt
&scope=tools%3Adiagnostics%3Aread+tools%3Apools%3Aread
```

**Response:**

```json
{
  "access_token": "eyJhbGciOi...",
  "issued_token_type": "urn:ietf:params:oauth:token-type:jwt",
  "token_type": "Bearer",
  "expires_in": 900,
  "scope": "tools:diagnostics:read tools:pools:read"
}
```

The response `scope` field carries the scope of the issued token. It is omitted when the issued token carries no `scope` claim.

**Scope narrowing is monotonic.** An exchange may only request scope values that the `subject_token`'s scope grants. Each requested value must be a valid scope value (`tools:<domain>:<action>` or `tools:*`). A `subject_token` with no `scope` claim grants every value, `tools:*` grants every value, and `tools:<domain>:*` grants every action of its domain, so an agent token without a `scope` claim can be narrowed to any set of scope values. A value the `subject_token` does not grant, or a value that is not a valid scope value, is rejected with `invalid_scope`. A request whose `scope` parameter is absent or empty receives the `subject_token`'s scope unchanged, so the issued token is never broader than the token it was exchanged from; a `subject_token` with no `scope` claim yields a token with no `scope` claim, which carries no scope restriction. A request without an `audience` parameter requests the `lenny-gateway` audience. A `subject_token` without an `aud` claim grants the `lenny-gateway` audience and no other, so it can be rotated or narrowed without an `audience` parameter, and an exchange that names another audience is rejected with `invalid_request` and the description `audience_broadened`. An exchange without an `actor_token` whose `subject_token` is the caller's own bearer token, and whose issued token has the same audience and scope, is a rotation: the Token Service revokes the presented token when it issues the new one. An exchange without an `actor_token` copies the `subject_token`'s `act` claim, so a narrowed or rotated delegated token still names the user who delegated it.

**Exchanging another user's token.** In an exchange without an `actor_token`, when the caller's bearer token names a different user (`sub`) than the `subject_token`, or a different `caller_type` when both tokens carry one, the request must name a `scope` strictly narrower than the `subject_token`'s scope: the `subject_token` grants every requested value, and the requested values leave out part of what it grants. A request with an equal scope, or with no `scope`, is rejected with `invalid_scope` and the description `scope_not_narrowed`. A `tools:<domain>:*` value also grants the actions its domain adds later, so a request that lists every current action of such a domain is narrower than the wildcard and is accepted. A child-minting exchange follows the rule below instead.

**Child-minting exchanges.** In an `a2a_delegation` child-minting exchange, which carries an `actor_token`, the `actor_token` must name the same user (`sub`) as the caller's bearer token, or the exchange is rejected with `400 invalid_grant` and the description `actor_token_not_caller`. When the `subject_token` names a different user than the `actor_token`, the request must name a `scope` strictly narrower than the `subject_token`'s scope, under the same rule as above, or it is rejected with `400 invalid_scope` and the description `scope_not_narrowed`. A child minted for the caller's own user has no such requirement. On every child-minting exchange, the `actor_token`'s scope must also grant every value of the child's scope, so a child is never broader than the token that delegates it; a child whose scope carries no restriction needs an `actor_token` with no `scope` claim or with `tools:*`. Otherwise the exchange is rejected with `400 invalid_scope` and the description `scope_exceeds_actor`. The child's `delegation_depth` is the `actor_token`'s depth plus one, whatever the `subject_token`'s depth.

**Revoked caller tokens.** Every exchange that issues a token checks the caller's bearer token against the record of issued tokens, and rejects a revoked one with `401 invalid_client` and the description `caller_token_revoked`. A token that a rotation replaced therefore cannot authenticate another exchange.

**Disabled and revoked users.** After an administrator hard-disables a user or fully revokes the user, the Token Service refuses every token of that user, including an identity provider ID token it has no record of. An exchange rejects such a `subject_token` with `400 invalid_grant` and the description `subject_user_invalidated`, such an `actor_token` with `400 invalid_grant` and `actor_user_invalidated`, and such a caller token with `401 invalid_client` and `caller_user_invalidated`. A soft disable does not change what the Token Service accepts.

**Depth of derived tokens.** Each token an exchange issues is one link further from the first token it was derived from. An exchange whose parent token (the `actor_token` of a child-minting exchange, and the `subject_token` of every other exchange) is already at the depth limit is rejected with `400 invalid_grant` and the description `lineage_depth_exceeded`. The default limit is 32 links, and the operator can change it.

**Playground tokens.** A token issued by the web playground carries the `origin: "playground"` claim. The Token Service refuses it as the caller with `401 invalid_client`, and as the `subject_token` or `actor_token` of an exchange with `400 invalid_grant`. The playground records each token it issues as derived from the token pasted into it, so revoking the pasted token also revokes the playground tokens issued from it.

**Revocation reaches derived tokens.** The Token Service records the token each exchange was derived from: the `actor_token` for a child-minting exchange, and the `subject_token` for every other exchange, including a rotation, whose `subject_token` is the token it replaces. Revoking a token that was rotated away, such as a leaked one, therefore also revokes the token that replaced it, and revoking a token the replaced token was derived from revokes both. Revoking a token with `requested_token_type=urn:ietf:params:oauth:token-type:access_token:revoked` also revokes every token derived from it, directly or through further exchanges, and ends every platform-admin impersonation session started with it or with a token derived from it. A token that the Token Service has no record of, such as an identity provider ID token or a token issued outside the token exchange, can also be the `subject_token` of a revocation request when it carries an expiry: the request records it as revoked and revokes the tokens derived from it, and the token is refused afterwards. An identity provider ID token is accepted as the `subject_token` of a revocation request only, and never as the `subject_token` of an exchange that issues a token.

**Who can revoke a token.** The Token Service accepts a revocation request only when the caller's bearer token names the same user as the `subject_token`, or belongs to a user who holds the `tenant-admin` or `platform-admin` role in the same tenant. A role assigned through the admin API replaces the roles the token carries. It rejects any other caller with `403 unauthorized_client`. It rejects a caller whose own bearer token is revoked with `401 invalid_client`, and a caller whose user is hard-disabled or fully revoked with `401 invalid_client` and the description `caller_user_invalidated`. A caller that is a platform-admin impersonation session started from the `subject_token` or from a token derived from it is accepted: the request ends that session together with the others it reaches, and revokes the `subject_token`. A `subject_token` that is already revoked is accepted, and the request revokes the tokens derived from it that are still live, so a user whose token was revoked completes the cleanup with another valid token.

**Revocation that times out.** While a revocation request revokes a token and the tokens derived from it, the tenant's other token exchanges wait for it. The revocation is bounded by a timeout, 5 seconds by default. A revocation that reaches the timeout, or that cannot start within the same bound, revokes none of those tokens and is answered with `503` and the error code `REVOCATION_TIMEOUT`, marked `retryable: true` with a `Retry-After` header. The impersonation sessions the request ended before the timeout stay ended. Retry the request after the delay.

See [Security -> Credential Flow](../operator-guide/security.md) for the full claim-mapping table and scope-narrowing rules.

This endpoint serves self and service-principal rotation. The bootstrap admin credential rotates through a dedicated route instead: `lenny-ctl admin users rotate-token --user lenny-admin` calls `POST /v1/admin/users/{user}/rotate-token`, and the gateway mints the new admin token in process and patches the `lenny-admin-token` Secret without going through `/v1/oauth/token`.

### Retrying Across a Token Refresh

An `Idempotency-Key` replays a stored response only for a credential of the rotation chain that stored it ([Idempotency](../api/rest.html#idempotency)). Every Lenny-issued token carries its chain in its `rch` claim. A self-rotation, the exchange of a token for itself with every audience it carries and its scope unchanged, issues a token of the same chain, so a retry with the rotated token replays the stored response. Every other way of obtaining a new token starts a new chain: narrowing the token again, minting a new one, and logging in again. A rotation has these limits:

- A token can be rotated only before its `exp`.
- Each rotation adds a link to the token's lineage, and an exchange whose parent is at the lineage depth limit (`auth.tokenLineageMaxDepth`, 32 links by default) is refused, so a chain ends after that many rotations.
- A rotation revokes the token it replaces, so a token that several processes share cannot be rotated by one of them without cutting off the others.

A client that presents identity-provider tokens directly keeps replay across a refresh, because the chain of an identity-provider token names its issuer and its client rather than the token.

A retry under a new chain runs the operation again, and a request of the first chain that is still running does not block it:

- CreateSession and derive create a second session. The first session stays in `created`, holding its pod, until the created-state timeout ends it, because its `uploadToken` is not issued again.
- Create-and-start starts a second session.
- FinalizeWorkspace, StartSession, Resume, and the approval or denial of a delegated tool call run against the state the first request left.

---

## Credential Registration for LLM Providers

Lenny sessions need credentials to access LLM providers (Anthropic, AWS Bedrock, Vertex AI, Azure OpenAI, etc.). There are two flows for providing these credentials.

### Pre-Authorized Flow (Admin Manages Credential Pools)

The deployer or tenant admin registers credential pools via the admin API. Sessions are automatically assigned credentials from the pool at creation time. This is the recommended approach for production deployments.

Users do not need to register individual credentials; the platform handles assignment, rotation, and revocation.

### On-Demand Flow (Per-User Credentials)

Users register their own credentials, which are used when no pool credential is available or when the credential policy specifies user-sourced credentials.

#### Register a Credential

```
POST /v1/credentials
Content-Type: application/json
Authorization: Bearer <access_token>

{
  "provider": "anthropic_direct",
  "secretMaterial": {
    "apiKey": "sk-ant-..."
  },
  "label": "My Anthropic Key"
}
```

**Response** (`201 Created`):

```json
{
  "credentialRef": "cred_abc123",
  "provider": "anthropic_direct",
  "label": "My Anthropic Key",
  "createdAt": "2026-01-15T10:30:00Z",
  "status": "active"
}
```

One credential per provider is allowed. Re-registering for the same provider replaces the existing credential.

#### List Credentials

```
GET /v1/credentials
Authorization: Bearer <access_token>
```

**Response** (`200 OK`):

```json
{
  "items": [
    {
      "credentialRef": "cred_abc123",
      "provider": "anthropic_direct",
      "label": "My Anthropic Key",
      "createdAt": "2026-01-15T10:30:00Z",
      "status": "active"
    }
  ],
  "cursor": null,
  "hasMore": false
}
```

No secret material is ever returned in GET responses.

#### Rotate a Credential

```
PUT /v1/credentials/cred_abc123
Content-Type: application/json
Authorization: Bearer <access_token>

{
  "secretMaterial": {
    "apiKey": "sk-ant-new-key..."
  },
  "label": "My Anthropic Key (rotated)"
}
```

**Response** (`200 OK`):

Active leases backed by this credential are immediately rotated; running sessions receive the new credential without interruption.

#### Revoke a Credential

```
POST /v1/credentials/cred_abc123/revoke
Authorization: Bearer <access_token>
```

**Response** (`200 OK`):

Revocation immediately invalidates all active leases backed by this credential. Running sessions that depend on this credential will be terminated.

#### Remove a Credential

```
DELETE /v1/credentials/cred_abc123
Authorization: Bearer <access_token>
```

**Response** (`204 No Content`):

Removes the credential record. Active session leases are unaffected (they continue with the previously assigned credential until the session ends).

---

## Credential Policy and Delivery

### Credential Policy

Tenants configure a `CredentialPolicy` that controls how credentials are sourced for sessions. The fields are:

- **`preferredSource`**: determines the credential resolution order: `pool` (pool-only), `user` (user credentials only), `prefer-user-then-pool` (try user first, fall back to pool), or `prefer-pool-then-user` (try pool first, fall back to user).
- **`userCredentialsEnabled`**: when `false`, user-scoped credentials registered via `POST /v1/credentials` are ignored regardless of the `preferredSource` setting. When `true`, the gateway resolves user-scoped credentials from the credential store according to the fallback configuration.

Per-session overrides can be passed at session creation time via the `credentialPolicy` field, but they can only restrict the tenant policy, never expand it.

### Delivery Modes

Credentials reach agent pods in one of two ways:

| Mode | How It Works | Security Implications |
|---|---|---|
| **Proxy** | The gateway injects credentials into upstream LLM requests on behalf of the pod. Pods receive a lease token and a proxy URL; they never see the raw API key. | More secure. Recommended for most deployments. |
| **Direct** | The credential is written to a file on the pod filesystem. The runtime reads the file and calls LLM APIs directly. | Less secure (credential is present on the pod). Required for runtimes that call LLM APIs directly and cannot use the gateway proxy. |

The delivery mode is configured per credential pool by the deployer. In regulated environments, consider requiring explicit admin approval for pools configured with `deliveryMode: direct`.

### Pod-bound Lease Tokens

In multi-tenant deployments, proxy-mode lease tokens are cryptographically bound to the pod that requested them. Each pod has a unique cryptographic identity issued at pod startup (implemented as a SPIFFE identity), and on every LLM proxy request the gateway checks that the requesting pod's identity matches the one recorded when the credential was assigned. A mismatch is rejected with `LEASE_SPIFFE_MISMATCH`, so a lease token lifted from one pod cannot be replayed by another. This binding is enforced on the gateway side; no protocol change is required on the pod side.

---

## Roles and Permissions (RBAC)

Lenny uses role-based access control (RBAC) to decide what an authenticated user can do. Five built-in roles are defined:

| Role | Access Level |
|---|---|
| `platform-admin` | Full access across all tenants |
| `tenant-admin` | Full access scoped to own tenant |
| `tenant-viewer` | Read-only access scoped to own tenant |
| `billing-viewer` | Usage and metering data for own tenant |
| `user` | Create and manage own sessions |

Roles are conveyed via identity-provider claims (e.g., a `lenny_role` claim) or via platform-managed user-to-role mappings. When both are present, the platform-managed mapping takes precedence.

---

## Examples

### curl -- Complete Auth Flow

```bash
# Step 1: Get an access token via client credentials grant
TOKEN=$(curl -s -X POST https://your-identity-provider.com/oauth/token \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "grant_type=client_credentials" \
  -d "client_id=YOUR_CLIENT_ID" \
  -d "client_secret=YOUR_CLIENT_SECRET" \
  -d "scope=openid profile" \
  | jq -r '.access_token')

echo "Access token: ${TOKEN:0:20}..."

# Step 2: Verify the token works by listing runtimes
curl -s https://lenny.example.com/v1/runtimes \
  -H "Authorization: Bearer $TOKEN" \
  | jq .

# Step 3: Register a user credential (optional, for on-demand flow)
curl -s -X POST https://lenny.example.com/v1/credentials \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "provider": "anthropic_direct",
    "secretMaterial": {"apiKey": "sk-ant-..."},
    "label": "My API Key"
  }' | jq .
```

### Python -- Token Acquisition and API Call

```python
import httpx

# Client credentials flow
token_response = httpx.post(
    "https://your-identity-provider.com/oauth/token",
    data={
        "grant_type": "client_credentials",
        "client_id": "YOUR_CLIENT_ID",
        "client_secret": "YOUR_CLIENT_SECRET",
        "scope": "openid profile",
    },
)
token_response.raise_for_status()
access_token = token_response.json()["access_token"]

# Use the token to call Lenny
client = httpx.Client(
    base_url="https://lenny.example.com",
    headers={"Authorization": f"Bearer {access_token}"},
)

# List available runtimes
runtimes = client.get("/v1/runtimes").json()
for rt in runtimes["items"]:
    print(f"Runtime: {rt['name']} ({rt['type']})")

# Register a credential
client.post("/v1/credentials", json={
    "provider": "anthropic_direct",
    "secretMaterial": {"apiKey": "sk-ant-..."},
    "label": "My API Key",
})
```

### TypeScript -- Token Acquisition and API Call

```typescript
// Client credentials flow
const tokenResponse = await fetch(
  "https://your-identity-provider.com/oauth/token",
  {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      grant_type: "client_credentials",
      client_id: "YOUR_CLIENT_ID",
      client_secret: "YOUR_CLIENT_SECRET",
      scope: "openid profile",
    }),
  }
);
const { access_token } = await tokenResponse.json();

// Use the token to call Lenny
const headers = { Authorization: `Bearer ${access_token}` };

const runtimesResponse = await fetch(
  "https://lenny.example.com/v1/runtimes",
  { headers }
);
const runtimes = await runtimesResponse.json();
console.log("Available runtimes:", runtimes.items.map((r: any) => r.name));

// Register a credential
await fetch("https://lenny.example.com/v1/credentials", {
  method: "POST",
  headers: { ...headers, "Content-Type": "application/json" },
  body: JSON.stringify({
    provider: "anthropic_direct",
    secretMaterial: { apiKey: "sk-ant-..." },
    label: "My API Key",
  }),
});
```
