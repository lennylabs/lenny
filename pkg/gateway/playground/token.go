// SPDX-License-Identifier: MIT

package playground

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/common/scopes"
	"github.com/lennylabs/lenny/pkg/storage/issuedtokenstore"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
)

// playgroundAllowedScope is the §27.3 / §10.2 playground_allowed_scope
// ceiling. The minted JWT's scope is the intersection of the subject
// token's scope and this set, never the union, so a playground bearer
// can never be broader than what the subject already held. The values
// are the canonical §25.1 `tools:<domain>:<action>` taxonomy. The §10.2
// auth chain parses every minted scope claim through scopes.Parse on
// each request, so a non-canonical value here would be rejected with
// TOKEN_INVALID before any handler sees the token.
//
// spec: §10.2 ("Playground mint invariants") and §25.1
// ("Playground-allowed scope set") pin the v1 set to
// {tools:sessions:*, tools:me:read, tools:runtimes:read,
// tools:pools:read, tools:operations:read, tools:events:read}: chat
// plus read-only runtime, pool, ops, and event introspection, with no
// write to runtimes, pools, credentials, experiments, or configuration.
var playgroundAllowedScope = []string{
	"tools:sessions:*",
	"tools:me:read",
	"tools:runtimes:read",
	"tools:pools:read",
	"tools:operations:read",
	"tools:events:read",
}

// tokenResponse is the §27.3.1 POST /v1/playground/token success
// body. EffectiveScope mirrors the minted JWT's scope claim — the
// space-separated intersection(subject.scope, playground_allowed_scope)
// — so the SPA can gate scope-conditional §27.4 affordances (the
// delegation-policy selection) without decoding the bearer.
//
// spec: §27.3.1 mint response; §25.1 "Playground-allowed scope set".
type tokenResponse struct {
	BearerToken      string `json:"bearerToken"`
	TokenType        string `json:"tokenType"`
	ExpiresInSeconds int64  `json:"expiresInSeconds"`
	Reusable         bool   `json:"reusable"`
	IssuedAt         string `json:"issuedAt"`
	EffectiveScope   string `json:"effectiveScope"`
}

// handleToken serves POST /v1/playground/token: the §27.3.1
// mode-polymorphic session-capability-JWT mint endpoint. It is the
// single mint surface for all three auth modes; the gateway reads
// playground.authMode from its own configuration and admits the
// caller accordingly (§27.3.1 "Mode enforcement is route-stamped").
func (h *Handler) handleToken(w http.ResponseWriter, r *http.Request) {
	// §27.3.1: the request body is an empty JSON object reserved for
	// future sessionMetadata fields. A malformed body is rejected.
	if !emptyJSONBody(r) {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR",
			"POST /v1/playground/token requires an empty JSON object body {}", nil)
		return
	}
	switch h.cfg.AuthMode {
	case AuthModeOIDC:
		h.mintOIDC(w, r)
	case AuthModeAPIKey:
		h.mintAPIKey(w, r)
	case AuthModeDev:
		h.mintDev(w, r)
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
			"the playground auth mode is not configured", nil)
	}
}

// mintOIDC handles the §27.3.1 oidc-mode admission: the caller is
// identified by the lenny_playground_session cookie. An
// Authorization: Bearer header on this endpoint is rejected to
// prevent bearer-to-bearer reissuance.
func (h *Handler) mintOIDC(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" {
		h.rejectWrongMaterial(w, "bearer")
		return
	}
	id, ok := parseSessionCookie(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"no lenny_playground_session cookie", nil)
		return
	}
	if h.sessions == nil {
		writeError(w, http.StatusServiceUnavailable, "LENNY_PLAYGROUND_OIDC_UNAVAILABLE",
			"the playground session store is not configured", nil)
		return
	}
	// §27.3.1: recover the tenant from the fan-in index since the
	// cookie carries only the opaque id. A store error fails closed (503);
	// a missing entry is an expired session (401). F-27.3.8.
	tenant, found, terr := h.sessions.TenantForSession(r.Context(), id)
	if terr != nil {
		writeError(w, http.StatusServiceUnavailable, "REDIS_UNAVAILABLE",
			"the playground session lookup did not complete: "+terr.Error(), nil)
		return
	}
	if !found {
		writeErrorReason(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"the playground session record has expired", "playground_session_expired")
		return
	}
	rec, err := h.sessions.GetSession(r.Context(), tenant, id)
	if err != nil {
		writeErrorReason(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"the playground session record has expired", "playground_session_expired")
		return
	}
	if rec.Invalidated {
		writeErrorReason(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"the playground user has been invalidated", "user_invalidated")
		return
	}
	// §27.3.1: the subject is the validated OIDC principal backing the
	// session record, normalized to typ = user_bearer. Its Expiry is the
	// record's fixed expiry (IssuedAt + oidcSessionTtlSeconds, the instant
	// completeMint keeps as the record TTL), so bearerExpiry clamps the
	// bearer to it and the bearer cannot outlive its session record.
	// spec: §10.2 (Authentication) "JWT claims" expiry.
	subject := jwt.Claims{
		Subject:    rec.UserID,
		TenantID:   rec.TenantID,
		CallerType: rec.CallerType,
		Scope:      rec.Scope,
		Typ:        auth.TokenUserBearer,
		Expiry:     h.sessionRecordExpiry(rec).Unix(),
	}
	h.completeMint(w, r, subject, rec.RotationChain, &recordRef{tenant: tenant, id: id, rec: rec})
}

// mintAPIKey handles the §27.3.1 apiKey-mode admission: the caller
// presents a pasted bearer in Authorization: Bearer. A cookie on this
// endpoint is rejected. The pasted bearer is validated by the
// standard gateway auth chain and must be a user_bearer.
func (h *Handler) mintAPIKey(w http.ResponseWriter, r *http.Request) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		h.rejectWrongMaterial(w, "cookie")
		return
	}
	if _, err := r.Cookie(sessionCookie); err == nil {
		h.rejectWrongMaterial(w, "both")
		return
	}
	if h.verifier == nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
			"the playground bearer verifier is not configured", nil)
		return
	}
	token := strings.TrimPrefix(header, "Bearer ")
	claims, source, err := jwt.VerifyWithSource(h.verifier, token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"the pasted bearer token did not validate: "+err.Error(), nil)
		return
	}
	// §10.2 tenant-claim extraction. In multi-tenant mode the tenant
	// claim is required and must name a provisioned tenant. Each
	// rejection emits the §10.2
	// `playground.bearer_mint_rejected` audit event + metric.
	if h.cfg.MultiTenant {
		if claims.TenantID == "" {
			h.emitMintRejected(r, "", claims.JWTID, string(claims.Typ), "tenant_claim_missing")
			writeError(w, http.StatusUnauthorized, "TENANT_CLAIM_MISSING",
				"the pasted bearer token carries no tenant_id claim", nil)
			return
		}
		if !tenantIDPattern.MatchString(claims.TenantID) {
			h.emitMintRejected(r, claims.TenantID, claims.JWTID, string(claims.Typ), "tenant_claim_invalid_format")
			writeError(w, http.StatusUnauthorized, "TENANT_CLAIM_INVALID_FORMAT",
				"the pasted bearer token tenant_id claim fails the format regex", nil)
			return
		}
		if h.tenants != nil {
			ok, regErr := h.tenants.IsRegistered(claims.TenantID)
			if regErr != nil {
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", regErr.Error(), nil)
				return
			}
			if !ok {
				h.emitMintRejected(r, claims.TenantID, claims.JWTID, string(claims.Typ), "tenant_not_found")
				writeError(w, http.StatusForbidden, "TENANT_NOT_FOUND",
					"the pasted bearer token tenant_id does not name a provisioned tenant", nil)
				return
			}
		}
	}
	// §27.3 / §10.2 playground mint invariant: the pasted bearer's typ
	// MUST be user_bearer. A session_capability, a2a_delegation, or
	// service_token is rejected so a narrowly-scoped capability JWT
	// cannot be re-minted into a broader playground JWT.
	// spec: §10.2.
	if claims.Typ != auth.TokenUserBearer {
		h.emitMintRejected(r, claims.TenantID, claims.JWTID, string(claims.Typ), "subject_typ_invalid")
		writeError(w, http.StatusUnauthorized, "LENNY_PLAYGROUND_BEARER_TYPE_REJECTED",
			"the pasted bearer token typ must be user_bearer, got "+string(claims.Typ),
			map[string]any{"subjectTyp": string(claims.Typ)})
		return
	}
	if !h.admitSubjectRow(w, r, claims) {
		return
	}
	subject := jwt.Claims{
		Subject:    claims.Subject,
		TenantID:   claims.TenantID,
		CallerType: claims.CallerType,
		Scope:      claims.Scope,
		Roles:      claims.Roles,
		Groups:     claims.Groups,
		Typ:        auth.TokenUserBearer,
		// JWTID names the pasted subject in a playground.bearer_mint_rejected
		// event; the minted bearer carries its own jti.
		JWTID: claims.JWTID,
		// spec: §10.2 (Authentication) "JWT claims" expiry — the
		// minted bearer's exp never passes the pasted subject's exp.
		Expiry: claims.Expiry,
	}
	h.completeMint(w, r, subject, apiKeyChain(claims, source), nil)
}

// apiKeyChain returns the rotation chain of an apiKey-mode bearer: `pg:`
// and the hexadecimal SHA-256 digest of the pasted subject's chain under the
// source of the verifier that accepted it. Every bearer minted from one
// pasted token therefore shares a chain that differs from the pasted token's
// own. A subject with no chain, which a verifier that reports no source
// yields, gets the empty string, and the mint starts a new chain.
//
// spec: §27.3.1 (OIDC cookie-to-MCP-bearer exchange) "Rotation chain of a
// playground bearer."
func apiKeyChain(subject jwt.Claims, source auth.PrincipalSource) string {
	chain := jwt.ChainOf(subject, source)
	if chain == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(chain))
	return "pg:" + hex.EncodeToString(sum[:])
}

// admitSubjectRow applies §13.3 "Write-before-issue ordering" step (1a)
// to the pasted subject: it reads the subject's issued_tokens row and
// refuses a revoked token or a platform-admin impersonation bearer, so a
// playground JWT is never minted from a token that would otherwise outlive
// its own revocation or the end of an impersonation session. A token with
// no row passes. A refusal emits playground.bearer_mint_rejected with the
// step (1a) reason and returns the invariant 1 response; any other read
// error fails the mint closed with 500. Both paths return before signing.
// It returns true when the mint may proceed. A nil reader skips the read.
//
// spec: §10.2 (Playground mint invariants, invariant 1), §13.3 (Credential
// Flow: Write-before-issue ordering, step (1a); Platform-admin
// impersonation, rule 5).
func (h *Handler) admitSubjectRow(w http.ResponseWriter, r *http.Request, claims jwt.Claims) bool {
	if h.issued == nil {
		return true
	}
	row, err := h.issued.Get(r.Context(), claims.TenantID, claims.JWTID)
	if errors.Is(err, issuedtokenstore.ErrNotFound) {
		return true
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
			"the pasted bearer token's issued-token record could not be read", nil)
		return false
	}
	refusal := row.SourceRefusal(issuedtokenstore.SourceSubjectToken)
	if refusal == nil {
		return true
	}
	reason := refusalReason(refusal)
	h.emitMintRejected(r, claims.TenantID, claims.JWTID, string(claims.Typ), reason)
	writeError(w, http.StatusUnauthorized, "LENNY_PLAYGROUND_BEARER_TYPE_REJECTED",
		"the pasted bearer token is refused by the write-before-issue re-read: "+reason,
		map[string]any{"subjectTyp": string(claims.Typ)})
	return false
}

// recordBearer records the minted bearer in issued_tokens before it is
// returned, with the pasted subject's jti as its parent in the apiKey mode
// and no parent in the oidc and dev modes, whose subject carries no jti.
// The record re-reads the subject's row under the per-tenant audit
// advisory lock, so a subject revoked after admitSubjectRow read it
// refuses the mint as admitSubjectRow does. It maps an unavailable
// Postgres to SERVICE_UNAVAILABLE and every other record error to
// INTERNAL_ERROR. It returns true when the mint may proceed. A nil store
// records nothing.
//
// spec: §10.2 (Playground mint invariants, invariant 6), §13.3 (Credential
// Flow: Lineage of derived tokens; Write-before-issue ordering, step (1a)).
func (h *Handler) recordBearer(w http.ResponseWriter, r *http.Request, subject, minted jwt.Claims, signed string) bool {
	if h.issued == nil {
		return true
	}
	hash := sha256.Sum256([]byte(signed))
	row := issuedtokenstore.IssuedToken{
		JTI:       minted.JWTID,
		TenantID:  minted.TenantID,
		Subject:   minted.Subject,
		TokenHash: hash[:],
		Scope:     strings.Fields(minted.Scope),
		Audience:  strings.Join(minted.Audience, " "),
		Audiences: append([]string(nil), minted.Audience...),
		IssuedAt:  time.Unix(minted.IssuedAt, 0).UTC(),
		ExpiresAt: time.Unix(minted.Expiry, 0).UTC(),
		ParentJTI: subject.JWTID,
	}
	var sources []issuedtokenstore.SourceToken
	if subject.JWTID != "" {
		sources = []issuedtokenstore.SourceToken{{Role: issuedtokenstore.SourceSubjectToken, JTI: subject.JWTID}}
	}
	err := h.issued.RecordWithSources(r.Context(), row, sources)
	if err == nil {
		return true
	}
	if reason, ok := sourceRefusal(err); ok {
		h.emitMintRejected(r, subject.TenantID, subject.JWTID, string(subject.Typ), reason)
		writeError(w, http.StatusUnauthorized, "LENNY_PLAYGROUND_BEARER_TYPE_REJECTED",
			"the pasted bearer token is refused by the write-before-issue re-read: "+reason,
			map[string]any{"subjectTyp": string(subject.Typ)})
		return false
	}
	if pgtenant.IsUnavailable(err) {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE",
			"the playground bearer could not be recorded during a Postgres outage", nil)
		return false
	}
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
		"the playground bearer could not be recorded", nil)
	return false
}

// sourceRefusal returns the step (1a) reason of a revoked or
// impersonation source the record refused.
func sourceRefusal(err error) (string, bool) {
	var revoked *issuedtokenstore.SourceRevokedError
	if errors.As(err, &revoked) {
		return revoked.Reason(), true
	}
	var imp *issuedtokenstore.SourceImpersonationError
	if errors.As(err, &imp) {
		return imp.Reason(), true
	}
	return "", false
}

// refusalReason returns the step (1a) reason a SourceRefusal error
// carries.
func refusalReason(err error) string {
	if rr, ok := err.(interface{ Reason() string }); ok {
		return rr.Reason()
	}
	return err.Error()
}

// devCallerType is the §13.3 caller_type the synthetic dev-mode
// playground principal carries.
const devCallerType = "human"

// mintDev handles the §27.3.1 dev-mode admission: no admission
// material is required. The subject is synthesized from
// playground.devTenantId and a synthetic dev-user principal. Any
// cookie or bearer presented in dev mode is ignored.
func (h *Handler) mintDev(w http.ResponseWriter, r *http.Request) {
	subject := jwt.Claims{
		Subject:    DevUserPrincipal,
		TenantID:   h.cfg.DevTenantID,
		CallerType: devCallerType,
		Scope:      strings.Join(playgroundAllowedScope, " "),
		Typ:        auth.TokenUserBearer,
	}
	// spec: §27.3.1 "Rotation chain of a playground bearer." — each dev
	// mint starts a new chain.
	h.completeMint(w, r, subject, "", nil)
}

// recordRef bundles the oidc-mode session record so completeMint can
// rewrite it in place with the new bearer jti after a successful mint
// (§27.3.1 silent-refresh tracking).
type recordRef struct {
	tenant string
	id     string
	rec    SessionRecord
}

// completeMint applies the §10.2 playground mint invariants, mints
// the session-capability JWT with the origin claim, records the
// minted jti on the oidc session record, emits the §27.3.1 audit
// event, and writes the response. The scope narrowing runs first, so
// a refused subject is refused whatever the signer's state, and a
// refusal signs nothing and leaves the session record unchanged.
//
// chain is the rotation chain of the mode, which the bearer carries in its
// rch claim; the empty string starts a new chain, the bearer's jti.
//
// spec: §27.3.1 (OIDC cookie-to-MCP-bearer exchange) "Rotation chain of a
// playground bearer."
func (h *Handler) completeMint(w http.ResponseWriter, r *http.Request, subject jwt.Claims, chain string, ref *recordRef) {
	narrowed, ok := h.narrowSubjectScope(w, r, subject)
	if !ok {
		return
	}
	if h.signer == nil {
		writeSigningUnavailable(w, nil, "the playground JWT signer is not configured")
		return
	}
	now := h.now().UTC()
	exp := h.bearerExpiry(now, subject)
	jti := newJTI()
	if chain == "" {
		chain = jti
	}

	// §27.3 / §27.3.1: the origin: "playground" claim is stamped on the
	// minted session-capability JWT in all three auth modes. The
	// attachment is driven by the /playground/* ingress route, not by
	// the subject material.
	out := jwt.Claims{
		Issuer:        "https://lenny.dev.local/playground",
		Subject:       subject.Subject,
		Audience:      []string{"lenny-gateway"},
		Expiry:        exp.Unix(),
		NotBefore:     now.Unix(),
		IssuedAt:      now.Unix(),
		JWTID:         jti,
		TenantID:      subject.TenantID,
		CallerType:    subject.CallerType,
		Scope:         narrowed,
		Roles:         subject.Roles,
		Groups:        subject.Groups,
		Typ:           auth.TokenSessionCapability,
		Origin:        PlaygroundOrigin,
		RotationChain: chain,
	}
	signed, err := h.signer.Sign(r.Context(), out)
	if err != nil {
		writeSigningUnavailable(w, err, "the playground JWT mint failed: "+err.Error())
		return
	}
	if !h.recordBearer(w, r, subject, out, signed) {
		return
	}

	// §27.3.1: rewrite the oidc session record in place with the new
	// bearer jti so logout revokes it. The cookie-anchored TTL is not
	// reset.
	if ref != nil && h.sessions != nil {
		updated := ref.rec
		updated.BearerJTIs = appendBoundedJTI(updated.BearerJTIs, jti, h.maxTrackedJTIs())
		updated.CurrentExp = exp.Unix()
		// §27.6: a bearer mint is the playground session's
		// activity heartbeat; refresh the idle clock so the sweep does not
		// reclaim a session the user is actively re-minting against.
		updated.LastActivityAt = h.now()
		ttl := h.sessionRecordExpiry(updated).Sub(h.now())
		if ttl < 0 {
			ttl = 0
		}
		if err := h.sessions.PutSession(r.Context(), ref.tenant, ref.id, updated, ttl); err != nil {
			writeError(w, http.StatusServiceUnavailable, "REDIS_UNAVAILABLE",
				"the playground session-record update did not commit: "+err.Error(), nil)
			return
		}
	}

	h.emitBearerMintedAudit(r, subject.TenantID, subject.Subject, jti, ref)

	writeJSON(w, http.StatusOK, tokenResponse{
		BearerToken:      signed,
		TokenType:        "Bearer",
		ExpiresInSeconds: exp.Unix() - now.Unix(),
		Reusable:         true,
		IssuedAt:         now.Format(time.RFC3339),
		// spec: §27.3.1 — EffectiveScope carries the same narrowed value
		// the bearer holds (set on the JWT scope claim above), so the SPA
		// reads it without decoding the token.
		EffectiveScope: narrowed,
	})
}

// bearerExpiry returns the exp of a playground bearer minted at now:
// now + auth.capabilityTokenTtlSeconds, clamped to the subject token's exp
// when the subject carries one. The bearer is truncated to whole seconds
// because exp is a Unix-seconds claim. The gateway applies no per-dialect
// cap of its own to this mint, and every lenny-gateway cap exceeds the
// 3600s upper bound of the lifetime.
//
// spec: §10.2 (Authentication) "JWT claims" expiry, §27.3.1.
func (h *Handler) bearerExpiry(now time.Time, subject jwt.Claims) time.Time {
	exp := now.Add(h.cfg.CapabilityTokenTTL).Truncate(time.Second)
	if subject.Expiry > 0 {
		if subjectExp := time.Unix(subject.Expiry, 0); subjectExp.Before(exp) {
			exp = subjectExp
		}
	}
	return exp
}

// sessionRecordExpiry returns the fixed expiry of an oidc-mode session
// record, IssuedAt + oidcSessionTtlSeconds truncated to whole seconds. A
// mint does not reset it. spec: §27.3.1.
func (h *Handler) sessionRecordExpiry(rec SessionRecord) time.Time {
	return time.Unix(rec.IssuedAt.Add(h.cfg.OIDCSessionTTL).Unix(), 0)
}

// maxTrackedJTIs returns the §27.3.1 bound on the number of bearer
// jtis a session record tracks: ⌈oidcSessionTtlSeconds /
// auth.capabilityTokenTtlSeconds⌉ + 1.
func (h *Handler) maxTrackedJTIs() int {
	if h.cfg.CapabilityTokenTTL <= 0 {
		return 2
	}
	n := int((h.cfg.OIDCSessionTTL + h.cfg.CapabilityTokenTTL - 1) / h.cfg.CapabilityTokenTTL)
	return n + 1
}

// appendBoundedJTI appends jti to jtis, dropping the oldest entries
// so the slice never exceeds maxN.
func appendBoundedJTI(jtis []string, jti string, maxN int) []string {
	jtis = append(jtis, jti)
	if len(jtis) > maxN {
		jtis = jtis[len(jtis)-maxN:]
	}
	return jtis
}

// rejectWrongMaterial writes the §27.3.1
// LENNY_PLAYGROUND_WRONG_AUTH_MATERIAL error envelope. presented is
// the material the caller supplied (cookie, bearer, or both).
func (h *Handler) rejectWrongMaterial(w http.ResponseWriter, presented string) {
	writeError(w, http.StatusBadRequest, "LENNY_PLAYGROUND_WRONG_AUTH_MATERIAL",
		"the presented auth material does not match the configured playground auth mode",
		map[string]any{
			"configuredAuthMode": string(h.cfg.AuthMode),
			"presentedMaterial":  presented,
		})
}

// errSubjectScopeInvalid is returned by intersectScope when the subject's
// scope claim carries a value the §25.1 canonical form refuses.
var errSubjectScopeInvalid = errors.New("playground: subject scope claim is not in the canonical tools:<domain>:<action> form")

// errScopeIntersectionEmpty is returned by intersectScope when a parsed
// subject scope has no value in common with the allowed set.
var errScopeIntersectionEmpty = errors.New("playground: subject scope shares no value with the playground allowed scope")

// intersectScope returns the narrowing of the subject scope by the
// playground_allowed_scope ceiling: the largest scope claim whose values
// are matched by both. The narrowing is wildcard-aware through the shared
// scopes package, so a subject `tools:sessions:read` survives against the
// allowed `tools:sessions:*`. An absent or empty subject scope carries no
// restriction, so the result is the allowed set.
//
// It never returns an empty claim with a nil error. An empty scope claim
// is the absent claim, which every scope gate treats as unrestricted, so a
// subject the mint cannot narrow is refused: errSubjectScopeInvalid for a
// subject scope the parser refuses, and errScopeIntersectionEmpty for a
// parsed subject scope disjoint from the allowed set. Set.Intersect marks
// the disjoint case with a sentinel Raw that keeps Matches fail-closed for
// its other callers; this function reads it through Scopes rather than
// writing the sentinel into a token.
//
// spec: §10.2 (Authentication), §25.1 (Design Philosophy and Agent Model)
func intersectScope(subjectScope string, allowed []string) (string, error) {
	subjectSet, err := scopes.Parse(subjectScope)
	if err != nil {
		return "", errSubjectScopeInvalid
	}
	allowedSet, err := scopes.Parse(strings.Join(allowed, " "))
	if err != nil {
		// The allowed set is a package constant of canonical values, so
		// this branch is unreachable; it refuses rather than mint from a
		// ceiling that did not parse.
		return "", fmt.Errorf("playground: allowed scope set does not parse: %w", err)
	}
	narrowed := subjectSet.Intersect(allowedSet)
	if len(narrowed.Scopes()) == 0 {
		return "", errScopeIntersectionEmpty
	}
	return narrowed.Raw, nil
}

// narrowSubjectScope computes the minted bearer's scope claim from the
// subject and returns it with true, or emits the mint-rejected event,
// writes the refusal for the intersectScope error, and returns false.
//
// spec: §10.2 (Authentication), §27.3.1 (OIDC cookie-to-MCP-bearer exchange)
func (h *Handler) narrowSubjectScope(w http.ResponseWriter, r *http.Request, subject jwt.Claims) (string, bool) {
	narrowed, err := intersectScope(subject.Scope, playgroundAllowedScope)
	switch {
	case err == nil:
		return narrowed, true
	case errors.Is(err, errSubjectScopeInvalid):
		h.emitMintRejected(r, subject.TenantID, subject.JWTID, string(subject.Typ), "subject_scope_invalid")
		writeErrorReason(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"the subject's scope claim carries a value outside the tools:<domain>:<action> form, so the playground cannot narrow it",
			"subject_scope_invalid")
	case errors.Is(err, errScopeIntersectionEmpty):
		h.emitMintRejected(r, subject.TenantID, subject.JWTID, string(subject.Typ), "scope_intersection_empty")
		writeError(w, http.StatusForbidden, "SCOPE_FORBIDDEN",
			"the subject's scope claim grants none of the scopes a playground bearer may carry",
			map[string]any{
				"requiredScope": strings.Join(playgroundAllowedScope, " "),
				"activeScope":   strings.TrimSpace(subject.Scope),
			})
	default:
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
	}
	return "", false
}

// emptyJSONBody reports whether the request body is empty or an empty
// JSON object. §27.3.1 requires callers to send {}.
func emptyJSONBody(r *http.Request) bool {
	if r.Body == nil {
		return true
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096))
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		// An empty body decodes to io.EOF, which is acceptable.
		return strings.Contains(err.Error(), "EOF")
	}
	return len(m) == 0
}

// writeJSON writes v as a JSON response with the supplied status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
