// SPDX-License-Identifier: MIT

// Package tokenservice implements the §13.3 POST /v1/oauth/token
// endpoint as an http.Handler. The handler decodes RFC 8693
// token-exchange requests, drives pkg/tokenexchange.Validate against
// the supplied subject (and optional actor), signs the issued token
// with the configured Signer, and returns the RFC 8693 response
// envelope.
//
// The Server signs with any jwt.Signer. §10.2 requires every
// Lenny-issued token to be ES256-signed through the KMS provider
// (jwt.RemoteSigner behind a jwt.BreakerSigner), and every verifier to
// check it against the §10.2 key set, which the Server takes as its
// required Verifier. jwt.HMACSigner does not satisfy jwt.Signer; tests
// adapt it through tests/testinfra/jwtsign. Without an IssuedTokenStore
// the Server keeps no durable record and takes no Postgres advisory
// lock; a durable IssuedTokenStore makes the §13.3 write-before-issue
// record durable.
package tokenservice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
	obsaudit "github.com/lennylabs/lenny/pkg/observability/audit"
	"github.com/lennylabs/lenny/pkg/storage/issuedtokenstore"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
	"github.com/lennylabs/lenny/pkg/tokenexchange"
)

// IssuedTokenStore records issued-token metadata. The §13.3
// write-before-issue rule means the Token Service commits a record
// here before it returns a minted token to the caller, so every live
// token can be matched against its revocation state.
type IssuedTokenStore interface {
	Record(ctx context.Context, tok issuedtokenstore.IssuedToken) error
}

// IssuedTokenAuditStore extends IssuedTokenStore with the §13.3
// write-before-issue combined transaction: the issued_tokens INSERT
// and the token.exchanged audit_log INSERT happen in one Postgres
// transaction under the §11.7 per-tenant advisory lock. When the
// configured IssuedTokens dependency satisfies this interface (the
// Postgres-backed issuedtokenstore.Store does), the Token Service
// drives the combined path; otherwise it falls back to the in-memory
// Auditor.
// spec: §13.3.
type IssuedTokenAuditStore interface {
	IssuedTokenStore
	RecordWithAudit(ctx context.Context, tok issuedtokenstore.IssuedToken, sources []issuedtokenstore.SourceToken, auditEventType string, auditPayload json.RawMessage, auditAt time.Time) (audit.Row, error)
}

// IssuedTokenRotationStore extends IssuedTokenAuditStore with the §13.3 atomic token-rotation path: the new token's INSERT, its
// `token.exchanged` audit row, and the revoked_at stamp on the previous
// token all commit in one transaction. When the configured IssuedTokens
// dependency satisfies it (the Postgres-backed issuedtokenstore.Store
// does), a detected self-rotation revokes the caller's previous token
// the instant the replacement is minted, with no grace period. The
// returned `revoked` reports whether the previous token was live and got
// revoked, and `revokedSub` is its subject for the §16.7 token.revoked
// row. F-16.7.5.
//
// Both store methods take the exchange's source tokens and re-read their
// revocation state under the §11.7 lock before any issuance statement
// (§13.3 write-before-issue step 1a). A revoked source returns a
// *issuedtokenstore.SourceRevokedError, and otherwise an impersonation
// source returns a *issuedtokenstore.SourceImpersonationError; either way
// the store commits nothing.
type IssuedTokenRotationStore interface {
	IssuedTokenAuditStore
	RecordWithRotationAudit(ctx context.Context, tok issuedtokenstore.IssuedToken, sources []issuedtokenstore.SourceToken, prevJTI, revokedReason, exchangeEventType string, exchangePayload json.RawMessage, at time.Time) (revokedSub string, revoked bool, err error)
}

// The Postgres-backed issuedtokenstore.Store is the production
// IssuedTokenRotationStore; this assertion fails the build if the
// rotation write-before-issue surface ever drops off the store.
var _ IssuedTokenRotationStore = (*issuedtokenstore.Store)(nil)

// The Postgres-backed store also carries the recursive revocation and its
// impersonation step; these assertions fail the build if one drops off.
var (
	_ RevocationStore        = (*issuedtokenstore.Store)(nil)
	_ ImpersonationStepStore = (*issuedtokenstore.Store)(nil)
)

// RevocationStore is the optional §13.3 / §8.3 recursive
// revocation surface. When the configured IssuedTokens dependency
// satisfies it (the Postgres-backed issuedtokenstore.Store does), the
// Token Service serves the `requested_token_type=...:access_token:revoked`
// revocation request: it revokes the subject token and cascades to its
// lineage descendants. F-16.7.5.
//
// RevokeLineage reads the caller token's row under a share lock in the
// transaction that revokes, and returns issuedtokenstore.ErrCallerRevoked,
// revoking nothing, when that row is revoked. It records a root without a
// row from the row the request supplies.
type RevocationStore interface {
	RevokeLineage(ctx context.Context, req issuedtokenstore.LineageRevocation) (issuedtokenstore.CascadeResult, error)
}

// ImpersonationStepStore runs the impersonation step of a recursive
// revocation: in one transaction in the request's tenant it refuses a
// revoked caller or an invalidated caller user, and revokes the active
// impersonation rows whose impersonator link names a token of the root's
// subtree, in the request's tenant and in each target tenant a start
// record names, without the __all__ sentinel. The Postgres-backed
// issuedtokenstore.Store satisfies it.
type ImpersonationStepStore interface {
	RevokeImpersonationStep(ctx context.Context, req issuedtokenstore.ImpersonationStep) (issuedtokenstore.ImpersonationStepResult, error)
}

// Auditor writes §16.7 audit rows on the Token Service's behalf. The
// in-memory dev path uses an Auditor backed by audit.ChainSet (via
// pkg/audit.ChainSetAppender), so a dev install still emits
// `token.exchanged`, `token.revoked`, and `token.exchange_rate_limited`
// rows even though the rows are lost on restart. The Postgres path
// reaches the durable chain through IssuedTokenAuditStore so the audit
// row and the issued-token INSERT share one COMMIT.
// spec: §13.3.
type Auditor interface {
	Append(ctx context.Context, tenantID, eventType string, payload json.RawMessage, at time.Time) (audit.Row, error)
}

// Server is the §13.3 Token Service http handler.
//
// The Server is fully stateless across replicas: every minted token's
// metadata lives in the configured IssuedTokenStore (Postgres in
// production), and the jti primary key plus ErrAlreadyExists is the
// duplicate-detection contract. There is no in-process jti cache, so
// any replica can serve any request.
// spec: §4.3.
type Server struct {
	signer   jwt.Signer
	verifier jwt.Verifier
	// callerVerifier authenticates the §13.3 caller credential. It is
	// verifier unless Options.CallerVerifier is set.
	callerVerifier jwt.Verifier
	issuer         string
	perDialect     map[string]time.Duration
	issuedTokens   IssuedTokenStore

	// capabilityTokenTTL is the §10.2 auth.capabilityTokenTtlSeconds
	// default lifetime of a token requested without expires_in.
	capabilityTokenTTL time.Duration

	// now is Options.Now: the injected clock, nil in production.
	now func() time.Time

	auditor Auditor
	metrics Metrics

	rateLimiter *RateLimiter

	// driftDegraded is the §13.3 self-check consulted on
	// every exchange. A non-nil function returning true causes the
	// exchange to fail with 503 token_validation_unavailable. F-13.3.5.
	driftDegraded func() bool

	// revocationPropagator, when set, publishes a revoked jti onto the
	// §12.6 Redis EventBus so peer replicas load it into their
	// in-memory revocation cache. Its success/failure sets the §16.7
	// token.revoked `propagation_mode` field (`eventbus` on success,
	// `postgres_only` on a nil propagator or a publish error — peers
	// then fall back to the authoritative Postgres check). F-16.7.5.
	revocationPropagator func(ctx context.Context, tenantID, jti string) error

	// platformRoles resolves the caller's platform-managed role
	// assignment for the recursive-revocation request. Nil leaves the
	// caller token's roles claim authoritative.
	platformRoles PlatformRoleResolver
}

// PlatformRoleResolver returns the platform-managed role assignment of
// (tenantID, subject), and whether one exists, so the assignment replaces
// the token's roles claim. It returns the store error on a failed lookup.
// userstore.PlatformRoles satisfies it, as it does the gateway's.
type PlatformRoleResolver interface {
	ResolveRoles(ctx context.Context, tenantID, subject string) (roles []auth.Role, found bool, err error)
}

// Options configures the Server.
type Options struct {
	// Signer mints the issued JWTs. Sign receives the request context,
	// which bounds the remote KMS Sign call (§10.2).
	Signer jwt.Signer

	// Verifier authenticates the caller, subject, and actor tokens. It
	// is required; production passes the §10.2 key set.
	Verifier jwt.Verifier

	// CallerVerifier, when set, authenticates the caller credential in
	// place of Verifier. §13.3 admits two caller credentials: an upstream
	// OIDC ID token from the deployer's IdP (the bootstrap credential)
	// and a previously issued Lenny access token. Production passes the
	// key set joined by the IdP verifier when the IdP is configured. The
	// subject_token and actor_token stay on Verifier, because §13.3 names
	// the IdP token as a caller credential only. Nil uses Verifier.
	CallerVerifier jwt.Verifier
	Issuer         string

	// PlatformRoles, when set, resolves the caller's platform-managed
	// role assignment for the recursive-revocation request, and the
	// assignment replaces the caller token's roles claim. Production
	// passes userstore.PlatformRoles over the users table. Nil leaves the
	// roles claim authoritative.
	PlatformRoles PlatformRoleResolver

	// PerDialectCap is the §13.3 per-dialect lifetime ceiling keyed
	// by audience. Empty map means no cap (the validator falls
	// through to min(requested, subject.exp, actor.exp)).
	PerDialectCap map[string]time.Duration

	// CapabilityTokenTTL is the §10.2 auth.capabilityTokenTtlSeconds
	// value: the default lifetime of a JWT requested without expires_in,
	// except an actor_token exchange, whose requested exp is left absent.
	// It is required; NewServer returns ErrNoCapabilityTokenTTL when it
	// is not positive.
	CapabilityTokenTTL time.Duration

	// IssuedTokens, when set, records every minted token before it is
	// returned (§13.3 write-before-issue). When nil, no durable
	// issued-token record is kept. The Postgres-backed
	// issuedtokenstore.Store satisfies IssuedTokenAuditStore so the
	// handler binds the issued_tokens INSERT and the token.exchanged
	// audit INSERT in a single COMMIT (§13.3).
	IssuedTokens IssuedTokenStore

	// Auditor, when set, receives the §13.3 token-exchange audit
	// events: `token.exchanged` on every accepted (and rejected)
	// exchange, `token.exchange_rate_limited` on a sampled rate-limit
	// rejection, and `token.revoked` from the GRPCServer revocation
	// hot path. When IssuedTokens satisfies IssuedTokenAuditStore the
	// Auditor is reached only for the rate-limit and revocation paths
	// (the write-before-issue success path uses the combined
	// IssuedTokenAuditStore.RecordWithAudit transaction).
	//
	// A nil Auditor disables emission, used by tests that do not
	// exercise the §16.7 audit catalog assertions.
	Auditor Auditor

	// Metrics, when set, receives the §16.1 Token Service catalog
	// emissions. Pass NoMetrics (or leave zero) for the test path.
	Metrics Metrics

	// RateLimit configures the §13.3 per-(tenant, sub) and global
	// per-tenant rate limits on POST /v1/oauth/token. Zero means
	// unlimited; production callers populate via flags.
	RateLimit RateLimitOptions

	// DriftDegraded, when non-nil, is consulted on every exchange.
	// When it reports true (the §13.3 5s NTP-drift ceiling
	// is exceeded), the handler short-circuits the exchange with
	// 503 token_validation_unavailable rather than issuing or
	// validating a token whose `exp` it cannot trust. F-13.3.5.
	DriftDegraded func() bool

	// Now overrides time.Now for the handler and the rate limiter.
	// Tests inject a fixed clock; production leaves this nil.
	Now func() time.Time

	// RevocationPropagator, when set, publishes a revoked jti onto the
	// §12.6 EventBus for cluster-wide cache invalidation. It backs the
	// §16.7 token.revoked `propagation_mode` field. Nil leaves every
	// revocation `postgres_only` (Postgres remains the authoritative
	// store, so correctness is preserved; peers fall back to the
	// issued_tokens.revoked_at check). F-16.7.5.
	RevocationPropagator func(ctx context.Context, tenantID, jti string) error
}

// ErrNoVerifier is returned by NewServer when Options.Verifier is nil.
var ErrNoVerifier = errors.New("tokenservice: Options.Verifier is required")

// ErrNoCapabilityTokenTTL is returned by NewServer when
// Options.CapabilityTokenTTL is not positive. A zero default would issue
// every token without expires_in at the subject's exp instead of the §10.2
// default lifetime.
var ErrNoCapabilityTokenTTL = errors.New("tokenservice: Options.CapabilityTokenTTL is required")

// NewServer returns a Server, or ErrNoVerifier when Options.Verifier is
// nil, or ErrNoCapabilityTokenTTL when Options.CapabilityTokenTTL is not
// positive. The verifier authenticates the caller, subject, and actor tokens;
// in production it is the §10.2 key set. A remote signer holds no key
// material that can verify, so the Server never falls back to its
// signer as the verifier.
//
// spec: §10.2 (Authentication) "Verifier key set and rotation", §4.3.
func NewServer(opts Options) (*Server, error) {
	if opts.Verifier == nil {
		return nil, ErrNoVerifier
	}
	if opts.CapabilityTokenTTL <= 0 {
		return nil, ErrNoCapabilityTokenTTL
	}
	if opts.PerDialectCap == nil {
		opts.PerDialectCap = map[string]time.Duration{}
	}
	if opts.Metrics == nil {
		opts.Metrics = NoMetrics{}
	}
	s := &Server{
		signer:   opts.Signer,
		verifier: opts.Verifier,

		callerVerifier: opts.CallerVerifier,
		issuer:         opts.Issuer,
		perDialect:     opts.PerDialectCap,

		capabilityTokenTTL: opts.CapabilityTokenTTL,
		now:                opts.Now,
		issuedTokens:       opts.IssuedTokens,
		auditor:            opts.Auditor,
		metrics:            opts.Metrics,
		driftDegraded:      opts.DriftDegraded,

		revocationPropagator: opts.RevocationPropagator,
		platformRoles:        opts.PlatformRoles,
	}
	if s.callerVerifier == nil {
		s.callerVerifier = s.verifier
	}
	if !opts.RateLimit.IsZero() {
		s.rateLimiter = NewRateLimiter(opts.RateLimit, opts.Now)
	}
	return s, nil
}

// Handler returns the http.Handler that routes POST /v1/oauth/token.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/oauth/token", s.handle)
	return mux
}

// Request is the RFC 8693 form-or-JSON request body.
type Request struct {
	GrantType          string `json:"grant_type"`
	SubjectToken       string `json:"subject_token"`
	SubjectTokenType   string `json:"subject_token_type"`
	ActorToken         string `json:"actor_token"`
	ActorTokenType     string `json:"actor_token_type"`
	RequestedTokenType string `json:"requested_token_type"`
	Scope              string `json:"scope"`
	Audience           string `json:"audience"`

	// ExpiresIn is the optional requested lifetime in seconds. Nil means
	// the request carried no expires_in, which selects the §10.2 default
	// lifetime; a present value below minRequestedExpiresIn is rejected.
	ExpiresIn *int64 `json:"expires_in,omitempty"`
}

// Response is the RFC 8693 successful response.
type Response struct {
	AccessToken     string `json:"access_token"`
	IssuedTokenType string `json:"issued_token_type"`
	TokenType       string `json:"token_type"`
	ExpiresIn       int64  `json:"expires_in"`
	Scope           string `json:"scope,omitempty"`
}

// minRequestedExpiresIn is the smallest expires_in, in seconds, a request
// may carry. spec: §10.2 (Authentication) "JWT claims" expiry.
const minRequestedExpiresIn = 60

const (
	grantTypeExchange = "urn:ietf:params:oauth:grant-type:token-exchange"
	tokenTypeJWT      = "urn:ietf:params:oauth:token-type:jwt"

	// revokedTokenType is the §13.3 requested_token_type that
	// turns a token-exchange into a recursive-revocation request.
	revokedTokenType = "urn:ietf:params:oauth:token-type:access_token:revoked"
)

// §16.7 token.revoked revocation_reason and propagation_mode enums.
const (
	revocationReasonExplicit         = "explicit_revoke"
	revocationReasonCascade          = "cascade_from_parent"
	revocationReasonRotationReplaced = "rotation_replaced"

	propagationModeEventBus     = "eventbus"
	propagationModePostgresOnly = "postgres_only"
)

// §16.7 token.exchanged `exchange_type` enum. The Token
// Service's /v1/oauth/token exchange path emits every value except
// `admin_rotation`'s gateway-direct bootstrap variant (the gateway
// emits that on its in-process admin-Secret rotation, §13.3);
// the general self/service-principal rotation grant on /v1/oauth/token
// is classified `admin_rotation` here.
const (
	exchangeTypeAdminRotation  = "admin_rotation"
	exchangeTypeDelegationMint = "delegation_mint"
	exchangeTypeLeaseIssue     = "lease_issue"
	exchangeTypeScopeNarrow    = "scope_narrow"
)

// classifyExchangeType maps one /v1/oauth/token exchange to its §16.7. The order is significant: a delegation mint
// (actor token present) takes precedence over a self-rotation because
// an actor-bearing exchange always mints a delegation child; a
// self-rotation (the general rotation grant presenting the current
// token as subject) is `admin_rotation`; a credential-lease issuance
// (the issued token is a session-capability lease) is `lease_issue`;
// every other narrowing derivation is `scope_narrow`. spec: §16.7. SEC-TS-1.
func classifyExchangeType(issued tokenexchange.Issued, isRotation bool, actorClaims *jwt.Claims) string {
	switch {
	case actorClaims != nil:
		return exchangeTypeDelegationMint
	case isRotation:
		return exchangeTypeAdminRotation
	case issued.Typ == tokenexchange.TypeSessionCapability:
		return exchangeTypeLeaseIssue
	default:
		return exchangeTypeScopeNarrow
	}
}

// classifyRejectedExchangeType maps a *rejected* /v1/oauth/token
// exchange to its §16.7 from the request
// inputs alone, since no token was issued and self-rotation cannot be
// confirmed without the minted token. A rejected delegation-mint
// attempt (actor token present) is `delegation_mint`; a rejected lease
// issuance (requested a session-capability lease) is `lease_issue`;
// every other rejected derivation is `scope_narrow`. spec: §16.7. SEC-TS-1.
func classifyRejectedExchangeType(req tokenexchange.Request) string {
	switch {
	case req.Actor != nil:
		return exchangeTypeDelegationMint
	case req.Requested.Typ == tokenexchange.TypeSessionCapability:
		return exchangeTypeLeaseIssue
	default:
		return exchangeTypeScopeNarrow
	}
}

// revokedAuditPayload is the §16.7 audit row
// payload. It carries claim identifiers and revocation provenance only,
// never the raw token bytes.
type revokedAuditPayload struct {
	RevokedJTI       string    `json:"revoked_jti"`
	RevokedSub       string    `json:"revoked_sub,omitempty"`
	RevocationReason string    `json:"revocation_reason"`
	CascadeRootJTI   string    `json:"cascade_root_jti,omitempty"`
	PropagationMode  string    `json:"propagation_mode"`
	Timestamp        time.Time `json:"timestamp"`
}

// handle dispatches POST /v1/oauth/token through the §13.3 exchange
// pipeline: a drift gate, caller authentication, request parse and
// validation, rate limiting, and then either the recursive-revocation
// branch or the mint-and-write-before-issue branch. Each stage is a
// helper that owns its error envelope and `// spec:` citations; handle
// is the ordered sequence and returns as soon as a stage has written a
// response. spec: §13 token service.
func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	finish := s.newRequestFinisher()

	if !s.checkDrift(w, finish) {
		return
	}
	callerClaims, ok := s.authenticateCaller(w, r, finish)
	if !ok {
		return
	}
	req, ok := parseAndValidateRequest(w, r, finish)
	if !ok {
		return
	}
	subjectClaims, actorClaims, ok := s.verifyExchangeTokens(w, req, finish)
	if !ok {
		return
	}

	now := s.clockNow()
	if !s.allowRateLimited(w, r, callerClaims, now, finish) {
		return
	}

	// §13.3 / §8.3 recursive revocation: a token-exchange
	// carrying requested_token_type=...:access_token:revoked is a
	// revocation request, not a mint. The subject_token is the root to
	// revoke; the Token Service cascades to its delegation descendants
	// and emits one token.revoked per revoked node. F-16.7.5.
	if req.RequestedTokenType == revokedTokenType {
		s.handleRevocationRequest(w, r, req.SubjectToken, callerClaims, subjectClaims, now, finish)
		return
	}

	s.handleExchange(w, r, req, callerClaims, subjectClaims, actorClaims, now, finish)
}

// newRequestFinisher returns the per-request metric finisher closed over
// the request start time. Calling it with a non-empty error class
// records the §16.1 error counter (and the 5xx counter for 5xx classes,
// per F-13.3.4); calling it with "" records only the request duration on
// the success path.
func (s *Server) newRequestFinisher() func(errClass string) {
	start := s.clockNow()
	const op = "exchange"
	return func(errClass string) {
		s.metrics.RecordRequestDuration(op, s.clockNow().Sub(start))
		if errClass != "" {
			s.metrics.IncErrors(op, errClass)
			// §16.1 lenny_oauth_token_5xx_total feeds the §16.5
			// TokenStoreUnavailable alert; record every 5xx error class so a
			// Postgres outage is distinguishable from a client error. The
			// 4xx classes (invalid_*, rate_limited) are excluded. F-13.3.4.
			if is5xxErrorClass(errClass) {
				s.metrics.Inc5xx(errClass)
			}
		}
	}
}

// checkDrift is the §13.3 drift gate. It reports false (and
// writes 503 token_validation_unavailable) when this replica's NTP drift
// exceeds the 5s ceiling, so the handler refuses to issue or validate a
// token whose `exp` it cannot trust. The replica's /healthz
// simultaneously reports degraded so the Service controller removes it
// from endpoints. F-13.3.5.
func (s *Server) checkDrift(w http.ResponseWriter, finish func(string)) bool {
	if s.driftDegraded != nil && s.driftDegraded() {
		writeOAuthError(w, http.StatusServiceUnavailable, "token_validation_unavailable",
			"replica wall-clock drift exceeds the §13.3 5s ceiling")
		finish("token_validation_unavailable")
		return false
	}
	return true
}

// authenticateCaller verifies the §13.3 Authorization: Bearer caller
// token with the caller verifier, which admits the upstream IdP ID token
// beside a Lenny-issued token when the IdP is configured. It returns the
// caller claims and true on success; on a missing or invalid token it
// writes 401 invalid_client and returns false.
//
// spec: §13.3 "Client authentication on /v1/oauth/token".
func (s *Server) authenticateCaller(w http.ResponseWriter, r *http.Request, finish func(string)) (jwt.Claims, bool) {
	callerToken := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if callerToken == "" {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "missing Authorization: Bearer caller token")
		finish("invalid_client")
		return jwt.Claims{}, false
	}
	callerClaims, err := s.callerVerifier.Verify(callerToken)
	if err != nil {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", err.Error())
		finish("invalid_client")
		return jwt.Claims{}, false
	}
	// A token carrying origin: "playground" is not a caller credential.
	// The subject_token and actor_token of a mint take their origin check
	// in tokenexchange.Validate; the revocation request takes none.
	if callerClaims.Origin == jwt.OriginPlayground {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "a playground-origin token is not a caller credential")
		finish("invalid_client")
		return jwt.Claims{}, false
	}
	return callerClaims, true
}

// parseAndValidateRequest decodes the RFC 8693 request body and enforces
// the §13.3 request preconditions (grant_type is the token-exchange
// grant and subject_token is present). It returns the request and true
// on success; on a malformed body or a failed precondition it writes the
// matching 400 envelope and returns false.
func parseAndValidateRequest(w http.ResponseWriter, r *http.Request, finish func(string)) (Request, bool) {
	req, err := parseRequest(r)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", err.Error())
		finish("invalid_request")
		return Request{}, false
	}
	if req.GrantType != grantTypeExchange {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", req.GrantType)
		finish("unsupported_grant_type")
		return Request{}, false
	}
	if req.SubjectToken == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "subject_token is required")
		finish("invalid_request")
		return Request{}, false
	}
	// spec: §10.2 (Authentication) "JWT claims" expiry — a request
	// that carries expires_in below 60 is rejected with invalid_request.
	if req.ExpiresIn != nil && *req.ExpiresIn < minRequestedExpiresIn {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request",
			fmt.Sprintf("expires_in must be at least %d seconds", minRequestedExpiresIn))
		finish("invalid_request")
		return Request{}, false
	}
	return req, true
}

// verifyExchangeTokens verifies the subject token and the optional actor
// token. It returns the subject claims, the actor claims (nil when no
// actor_token was supplied), and true on success; on a verification
// failure it writes 400 invalid_grant and returns false. The subject of a
// recursive-revocation request is verified with the caller verifier, which
// also accepts an upstream IdP ID token, so a token derived from an ID
// token can be revoked through it; every mint verifies its subject with
// the Lenny key set only.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization."
func (s *Server) verifyExchangeTokens(w http.ResponseWriter, req Request, finish func(string)) (jwt.Claims, *jwt.Claims, bool) {
	subjectVerifier := s.verifier
	if req.RequestedTokenType == revokedTokenType {
		subjectVerifier = s.callerVerifier
	}
	subjectClaims, err := subjectVerifier.Verify(req.SubjectToken)
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", err.Error())
		finish("invalid_grant")
		return jwt.Claims{}, nil, false
	}

	var actorClaims *jwt.Claims
	if req.ActorToken != "" {
		ac, err := s.verifier.Verify(req.ActorToken)
		if err != nil {
			writeOAuthError(w, http.StatusBadRequest, "invalid_grant", err.Error())
			finish("invalid_grant")
			return jwt.Claims{}, nil, false
		}
		actorClaims = &ac
	}
	return subjectClaims, actorClaims, true
}

// allowRateLimited applies the §13.3 per-(tenant,
// sub) and global per-tenant rate limits. It returns true when the
// request is allowed (or no limiter is configured); on a rejection it
// emits the unconditional and sampled metrics, the sampled audit row,
// the Retry-After header, the 429 rate_limited envelope, and returns
// false. The check fires before any signing or audit work so a
// brute-force attacker cannot consume signer cycles.
func (s *Server) allowRateLimited(w http.ResponseWriter, r *http.Request, callerClaims jwt.Claims, now time.Time, finish func(string)) bool {
	if s.rateLimiter == nil {
		return true
	}
	dec := s.rateLimiter.Allow(now, callerClaims.TenantID, callerClaims.Subject)
	if dec.Allowed {
		return true
	}
	retryAfter := dec.RetryAfter
	if retryAfter <= 0 {
		retryAfter = time.Second
	}
	s.metrics.IncRateLimited(dec.LimitTier)
	if dec.AuditSampled {
		s.metrics.IncRateLimitedSampled(dec.LimitTier)
		s.emitRateLimitAudit(r.Context(), callerClaims.TenantID, callerClaims.Subject, dec.LimitTier, now)
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
	writeOAuthError(w, http.StatusTooManyRequests, "rate_limited",
		"§13.3 "+dec.LimitTier+" rate limit exceeded")
	finish("rate_limited")
	return false
}

// handleExchange runs the mint branch of the §13.3 pipeline: it
// validates the exchange, mints and signs the issued token, and commits
// the write-before-issue record. Each step writes its own error envelope
// on failure and returns; on success it renders the RFC 8693 response.
func (s *Server) handleExchange(w http.ResponseWriter, r *http.Request, req Request, callerClaims, subjectClaims jwt.Claims, actorClaims *jwt.Claims, now time.Time, finish func(string)) {
	exchangeReq := s.buildExchangeRequest(req, callerClaims, subjectClaims, actorClaims, now)

	issued, ok := s.validateExchange(w, r, req, callerClaims, subjectClaims, exchangeReq, now, finish)
	if !ok {
		return
	}

	// spec: §13.3 "Rotation chain." — the self-rotation decision is made
	// once, before signing, and sets the issued token's rch claim, the
	// audit exchange_type, and the revocation of the replaced token.
	isRotation := s.isSelfRotation(issued, callerClaims, subjectClaims, actorClaims)

	jti, signed, ok := s.mintToken(r.Context(), w, issued, rotationChainSource(isRotation, subjectClaims), now, finish)
	if !ok {
		return
	}

	if !s.persistIssuedToken(w, r, req, jti, issued, signed, isRotation, exchangeReq.PerDialectCap, callerClaims, subjectClaims, actorClaims, now, finish) {
		return
	}

	writeJSON(w, http.StatusOK, Response{
		AccessToken:     signed,
		IssuedTokenType: tokenTypeJWT,
		TokenType:       "Bearer",
		ExpiresIn:       issued.Exp.Unix() - now.Unix(),
		Scope:           strings.Join(issued.Scope, " "),
	})
	finish("")
}

// buildExchangeRequest assembles the tokenexchange.Request from the
// caller, subject, and optional actor claims, and resolves the §13.3
// per-dialect lifetime cap.
func (s *Server) buildExchangeRequest(req Request, callerClaims, subjectClaims jwt.Claims, actorClaims *jwt.Claims, now time.Time) tokenexchange.Request {
	audience := requestedAudience(req.Audience)
	exchangeReq := tokenexchange.Request{
		Subject: toExchangeToken(subjectClaims),
		Caller:  toExchangeToken(callerClaims),
		Requested: tokenexchange.Token{
			Scope:    splitScope(req.Scope),
			Audience: audience,
		},
		RequestedExp: s.requestedExp(req, actorClaims != nil, now),
		Now:          now,
	}
	if actorClaims != nil {
		actor := toExchangeToken(*actorClaims)
		exchangeReq.Actor = &actor
	}
	if dialectCap := s.resolveDialectCap(audience, strings.Join(audience, " ")); dialectCap > 0 {
		exchangeReq.PerDialectCap = dialectCap
	}
	return exchangeReq
}

// requestedAudience returns the audience an exchange requests: the
// request's space-separated audience values, or
// tokenexchange.DefaultAudience when the request names none, so a self-exchange without audience of a
// lenny-gateway subject is a rotation and the issued token carries an aud
// claim.
//
// spec: §13.3 (Credential Flow) "RFC 8693 parameter mapping to Lenny
// claims" (the `audience` row), "Scope narrowing enforcement." rule (c).
func requestedAudience(raw string) []string {
	if aud := splitSpace(raw); len(aud) > 0 {
		return aud
	}
	return []string{tokenexchange.DefaultAudience}
}

// requestedExp returns the §10.2 requested_exp of an exchange: now +
// expires_in when the request carries it, and now +
// auth.capabilityTokenTtlSeconds when it does not. An actor_token exchange
// without expires_in returns the zero time, which tokenexchange.Derive treats
// as absent, so the child's exp is min(subject exp, actor exp, per-dialect
// cap) and the capability default never applies to it.
//
// spec: §10.2 (Authentication) "JWT claims" expiry; §13.3 "exp
// granularity and parent-expiry handling".
func (s *Server) requestedExp(req Request, hasActor bool, now time.Time) time.Time {
	switch {
	case req.ExpiresIn != nil:
		return now.Add(expiresInDuration(*req.ExpiresIn))
	case hasActor:
		return time.Time{}
	default:
		return now.Add(s.capabilityTokenTTL)
	}
}

// maxExpiresInSeconds is the largest expires_in, in seconds, that converts
// to a time.Duration without overflowing int64 nanoseconds (about 292
// years).
const maxExpiresInSeconds = int64(math.MaxInt64 / int64(time.Second))

// expiresInDuration converts a request's expires_in to a duration,
// saturating a value above maxExpiresInSeconds. §10.2 places no upper bound
// on expires_in and the §13.3 min(requested_exp, subject_token.exp,
// per-dialect cap) clamps it, so an oversized value must stay far in the
// future rather than wrap to a past or short-lived requested_exp. Values
// below the 60 s minimum are rejected before this conversion.
//
// spec: §10.2 (Authentication) "JWT claims" expiry; §13.3 "exp
// granularity and parent-expiry handling".
func expiresInDuration(seconds int64) time.Duration {
	if seconds > maxExpiresInSeconds {
		seconds = maxExpiresInSeconds
	}
	return time.Duration(seconds) * time.Second
}

// resolveDialectCap returns the §13.3 per-dialect lifetime cap to apply.
// The cap key is one audience dialect (e.g. lenny-gateway, lenny-ops,
// llm-proxy). An exchange can request a multi-value audience (RFC 8693),
// so it iterates the requested audiences and applies the tightest
// matching cap. This closes the F-13.3.12 lookup bug where a multi-value
// string was passed verbatim and never matched a single-key entry. The
// returned value is recorded on the issued_tokens row for forensic
// reconstruction. spec: §4.3, §13.3.
func (s *Server) resolveDialectCap(requestedAudience []string, rawAudience string) time.Duration {
	var applied time.Duration
	for _, aud := range requestedAudience {
		if c, ok := s.perDialect[aud]; ok {
			if applied == 0 || c < applied {
				applied = c
			}
		}
	}
	if applied == 0 {
		// Back-compat: callers that still pass a singleton through
		// req.Audience (the raw form, before whitespace splitting) hit
		// the original direct lookup. This preserves dialect cap
		// enforcement on the singleton "lenny-gateway" path even when
		// the exchange request carried no Audience list (e.g.
		// non-RFC-8693 callers).
		if c, ok := s.perDialect[rawAudience]; ok {
			applied = c
		}
	}
	return applied
}

// validateExchange runs tokenexchange.Validate and renders the §13.3
// rejection path. It returns the issued token and true on acceptance; on
// a rejection it emits the §13.3 token.exchanged audit row,
// writes the mapped error envelope, and returns false. A failed
// rejection-audit write fails closed with 500 token_exchange_failed
// (§13.3).
func (s *Server) validateExchange(w http.ResponseWriter, r *http.Request, req Request, callerClaims, subjectClaims jwt.Claims, exchangeReq tokenexchange.Request, now time.Time, finish func(string)) (tokenexchange.Issued, bool) {
	issued, verr := tokenexchange.Validate(exchangeReq)
	if verr == nil {
		return issued, true
	}
	var ee *tokenexchange.ExchangeError
	if errors.As(verr, &ee) {
		// §13.3: rejected exchanges still
		// emit a `token.exchanged` audit row with the
		// policy_result reason so the SIEM has cross-tenant
		// probe evidence.
		if auditErr := s.recordExchangeAudit(r.Context(), subjectClaims.TenantID, exchangeAuditPayload{
			ExchangeType:   classifyRejectedExchangeType(exchangeReq),
			CallerSub:      callerClaims.Subject,
			SubjectSub:     subjectClaims.Subject,
			PolicyResult:   "rejected:" + ee.Reason,
			ErrorCode:      ee.Code,
			Audience:       exchangeReq.Requested.Audience,
			RequestedScope: splitScope(req.Scope),
			Now:            now,
		}); auditErr != nil {
			// §13.3: fail closed when the rejection-audit
			// write fails. Return 500 token_exchange_failed with the
			// originally intended rejection reason in the error
			// body's detail so operators can reconstruct the attempt,
			// rather than silently swallowing the rejection by
			// returning the 4xx the client could retry.
			writeOAuthError(w, http.StatusInternalServerError, "token_exchange_failed",
				"§13.3 rejection-audit write failed; intended rejection: "+ee.Reason)
			finish("token_exchange_failed")
			return tokenexchange.Issued{}, false
		}
		writeOAuthError(w, mapStatus(ee.Code), ee.Code, ee.Reason)
		finish(ee.Code)
		return tokenexchange.Issued{}, false
	}
	writeOAuthError(w, http.StatusInternalServerError, "server_error", verr.Error())
	finish("server_error")
	return tokenexchange.Issued{}, false
}

// mintToken builds the issued JWT claims and signs them. It returns the
// freshly minted jti, the signed token, and true on success. The jti is
// a crypto/rand-derived 128-bit identifier so two replicas minting at
// the same wall-clock instant do not collide on the issued_tokens
// primary key. spec: §4.3. Every Sign failure, including an open
// JWTSigner circuit breaker and provider throttling, fails with 503
// KMS_SIGNING_UNAVAILABLE, `retryable: true`, and the breaker's
// `Retry-After` (§10.2, F-10.2.6).
//
// chain is the rotation chain the issued token continues, empty when the
// exchange starts a new chain, whose value is then the issued jti.
func (s *Server) mintToken(ctx context.Context, w http.ResponseWriter, issued tokenexchange.Issued, chain string, now time.Time, finish func(string)) (string, string, bool) {
	jti, err := newJTI()
	if err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "server_error", err.Error())
		finish("server_error")
		return "", "", false
	}
	if chain == "" {
		chain = jti
	}

	out := jwt.Claims{
		Issuer:          s.issuer,
		Subject:         issued.Subject,
		Audience:        issued.Audience,
		Expiry:          issued.Exp.Unix(),
		IssuedAt:        now.Unix(),
		JWTID:           jti,
		TenantID:        issued.TenantID,
		SessionID:       issued.SessionID,
		CallerType:      string(issued.CallerType),
		DelegationDepth: issued.DelegationDepth,
		Scope:           strings.Join(issued.Scope, " "),
		// §13.3: stamp the preserved/narrowed operability-tool
		// allowlist onto the issued token so an operability-scope surface
		// has the claim to enforce against. F-13.3.11.
		AuthorizedTools: issued.AuthorizedTools,
		Typ:             auth.TokenType(issued.Typ),
		// §13.3: an exchange with an actor_token stamps the RFC 8693
		// `act` claim naming the delegating caller; every other
		// exchange omits it. F-13.3.23.
		Act:           actorClaim(issued.Act),
		RotationChain: chain,
	}
	signed, err := s.signer.Sign(ctx, out)
	if err != nil {
		// spec: §10.2 "KMS signing failure mode" — a mint whose
		// signature cannot be obtained, whether the breaker refused it,
		// the KMS throttled it, or the KMS failed, fails with 503
		// KMS_SIGNING_UNAVAILABLE, `retryable: true`, and the breaker's
		// `Retry-After`. The §16.5 KMSSigningUnavailable alert reads
		// `lenny_gateway_kms_signing_errors_total`. F-10.2.6.
		writeKMSUnavailable(w, err.Error(), jwt.SigningRetryAfterSeconds(err))
		finish("kms_signing_unavailable")
		return "", "", false
	}
	return jti, signed, true
}

// rotationChainSource returns the rotation chain a mint continues: the
// subject_token's chain on a self-rotation, which is its rch claim, or its
// jti when the claim is absent, and the empty string for every other
// exchange, which starts a new chain.
//
// spec: §13.3 (Credential Flow) "Rotation chain."
func rotationChainSource(isRotation bool, subjectClaims jwt.Claims) string {
	if !isRotation {
		return ""
	}
	if subjectClaims.RotationChain != "" {
		return subjectClaims.RotationChain
	}
	return subjectClaims.JWTID
}

// actorClaim maps the validated §13.3 actor identity onto the JWT `act`
// claim. A nil actor, which every exchange without an actor_token
// produces, yields a nil claim, so the signed payload carries no `act`.
//
// spec: §13.3 "Lenny JWT claim structure" (the `act` row).
func actorClaim(a *tokenexchange.Actor) *jwt.ActorClaim {
	if a == nil {
		return nil
	}
	return &jwt.ActorClaim{
		Subject:         a.Subject,
		TenantID:        a.TenantID,
		SessionID:       a.SessionID,
		DelegationDepth: a.DelegationDepth,
	}
}

// persistIssuedToken commits the §13.3 write-before-issue record: the
// issued_tokens row and the token.exchanged audit row commit in one
// Postgres transaction under the per-tenant audit advisory lock, so the
// signed token is not handed to the caller until COMMIT succeeds. The
// token was signed before this transaction opened, outside the lock.
// When the in-lock re-read (step 1a) finds the subject or actor token
// revoked, or an impersonation bearer, the signed token is discarded and
// the exchange is rejected with 400 invalid_grant. It returns true once the record is durable.
// spec: §13.3 (Credential Flow: Write-before-issue ordering).
func (s *Server) persistIssuedToken(w http.ResponseWriter, r *http.Request, req Request, jti string, issued tokenexchange.Issued, signed string, isRotation bool, dialectCap time.Duration, callerClaims, subjectClaims jwt.Claims, actorClaims *jwt.Claims, now time.Time, finish func(string)) bool {
	rec := issuedRecord(jti, issued, signed, dialectCap, subjectClaims, actorClaims, now)
	auditPayload := exchangeAuditPayload{
		ExchangeType:    classifyExchangeType(issued, isRotation, actorClaims),
		CallerSub:       callerClaims.Subject,
		SubjectSub:      issued.Subject,
		JTI:             jti,
		RequestedScope:  splitScope(req.Scope),
		GrantedScope:    issued.Scope,
		Audience:        issued.Audience,
		DelegationDepth: issued.DelegationDepth,
		PolicyResult:    "accepted",
		Now:             now,
	}
	sources := exchangeSources(subjectClaims, actorClaims, callerClaims)

	err := s.commitIssued(r.Context(), rec, sources, isRotation, subjectClaims.JWTID, auditPayload)
	if reason, ok := sourceRefusalReason(err); ok {
		s.rejectRevokedSource(w, r, issued.TenantID, reason, callerRefusal(err), auditPayload, finish)
		return false
	}
	if err != nil {
		writeIssueStoreError(w, finish, err)
		return false
	}
	return true
}

// issuedRecord builds the issued_tokens row for a signed token. The row
// carries the SHA-256 digest of the token, never the token itself, and the
// lineage derivedLineage returns.
func issuedRecord(jti string, issued tokenexchange.Issued, signed string, dialectCap time.Duration, subjectClaims jwt.Claims, actorClaims *jwt.Claims, now time.Time) issuedtokenstore.IssuedToken {
	hash := sha256.Sum256([]byte(signed))
	actSub, parentJTI := derivedLineage(subjectClaims, actorClaims)
	return issuedtokenstore.IssuedToken{
		JTI:       jti,
		TenantID:  issued.TenantID,
		Subject:   issued.Subject,
		TokenHash: hash[:],
		Scope:     issued.Scope,
		// Audience: legacy space-joined form for back-compat with
		// pre-0058 readers. Audiences carries the list form so a
		// forensic reverse lookup can match individual audiences.
		// spec: §4.3, migration 0058.
		Audience:                 strings.Join(issued.Audience, " "),
		Audiences:                append([]string{}, issued.Audience...),
		DialectCapAppliedSeconds: int(dialectCap.Seconds()),
		IssuedAt:                 now,
		ExpiresAt:                issued.Exp,
		ActSubject:               actSub,
		ParentJTI:                parentJTI,
	}
}

// derivedLineage returns the act_sub and parent_jti of the issued_tokens
// row an exchange writes. RevokeCascade walks parent_jti, so the parent
// is the token whose recursive revocation must reach the issued token.
//
// An a2a_delegation mint is the exchange that carries an actor_token, the
// delegating caller's token. The child's act claim names the actor, so
// act_sub is the actor's sub and the parent is the actor's jti. The two
// columns are written together or not at all for a child: a row with
// act_sub set and parent_jti null is an impersonation row, which the
// impersonation listing, the platform-admin full revoke, and the step (1a)
// re-read would treat as an impersonation bearer, so an actor token with
// no jti records no lineage.
//
// Every other exchange (a self-rotation, a scope narrowing, a lease
// issuance, or an exchange by another caller) derives the issued token
// from the subject_token, so the parent is the subject's jti and act_sub
// stays empty. A self-rotation's subject is the token it replaces, so
// revoking that token, such as a leaked one, reaches the replacement, and
// a rotated derived token stays under its ancestors. A row with
// parent_jti set is never an impersonation row. A subject without a jti
// records no parent. Every Lenny mint stamps a jti, so the empty-jti
// branches are defensive.
//
// spec: §13.3 (Credential Flow) "Lineage of derived tokens.",
// "Platform-admin impersonation." rule 2; §12.2 (TokenIssuanceStore
// act_sub and parent_jti columns).
func derivedLineage(subjectClaims jwt.Claims, actorClaims *jwt.Claims) (actSub, parentJTI string) {
	if actorClaims != nil {
		if actorClaims.JWTID == "" {
			return "", ""
		}
		return actorClaims.Subject, actorClaims.JWTID
	}
	return "", subjectClaims.JWTID
}

// exchangeSources lists the source tokens the issuance transaction
// re-reads under the lock, each with its jti and its sub: the
// subject_token, on a delegation child mint the actor_token, and the
// caller token. The subject is listed first and the caller last, so a
// token that plays several roles is reported in its first role, and a
// refused subject or actor is reported before a refused caller. A caller
// token that is also the subject or the actor (the same jti) is listed
// once, in that role. A caller without a jti, such as an upstream OIDC ID
// token, is listed without one, so its user row is still read.
//
// spec: §13.3 (Credential Flow: Write-before-issue ordering, step (1a))
func exchangeSources(subjectClaims jwt.Claims, actorClaims *jwt.Claims, callerClaims jwt.Claims) []issuedtokenstore.SourceToken {
	sources := []issuedtokenstore.SourceToken{{Role: issuedtokenstore.SourceSubjectToken, JTI: subjectClaims.JWTID, Subject: subjectClaims.Subject}}
	if actorClaims != nil {
		sources = append(sources, issuedtokenstore.SourceToken{Role: issuedtokenstore.SourceActorToken, JTI: actorClaims.JWTID, Subject: actorClaims.Subject})
	}
	if callerClaims.JWTID != "" {
		for _, src := range sources {
			if src.JTI == callerClaims.JWTID {
				return sources
			}
		}
	}
	return append(sources, issuedtokenstore.SourceToken{Role: issuedtokenstore.SourceCallerToken, JTI: callerClaims.JWTID, Subject: callerClaims.Subject})
}

// callerRefusal reports whether a step (1a) refusal names the caller
// token, which the Token Service refuses with 401 invalid_client rather
// than 400 invalid_grant: a revoked caller row or an invalidated caller
// user.
//
// spec: §13.3 (Credential Flow: Write-before-issue ordering)
func callerRefusal(err error) bool {
	var revokedErr *issuedtokenstore.SourceRevokedError
	if errors.As(err, &revokedErr) {
		return revokedErr.Role == issuedtokenstore.SourceCallerToken
	}
	var userErr *issuedtokenstore.SourceUserInvalidatedError
	return errors.As(err, &userErr) && userErr.Role == issuedtokenstore.SourceCallerToken
}

// commitIssued routes the write-before-issue record between the rotation,
// transactional-audit, in-memory dev, and test-only store paths. The two
// Postgres paths re-read the sources under the §11.7 lock and return a
// *issuedtokenstore.SourceRevokedError when one is revoked, or a
// *issuedtokenstore.SourceImpersonationError when one is an impersonation
// bearer. The in-memory
// paths hold no durable revocation state to re-read.
// spec: §13.3.
func (s *Server) commitIssued(ctx context.Context, rec issuedtokenstore.IssuedToken, sources []issuedtokenstore.SourceToken, isRotation bool, prevJTI string, auditPayload exchangeAuditPayload) error {
	auditStore, _ := s.issuedTokens.(IssuedTokenAuditStore)
	rotationStore, _ := s.issuedTokens.(IssuedTokenRotationStore)
	now := auditPayload.Now
	switch {
	case isRotation && rotationStore != nil:
		// Postgres rotation path: the new issued-token INSERT, the
		// token.exchanged audit row, and the revoked_at stamp on the
		// previous token commit in one transaction (§13.3).
		revokedSub, revoked, err := rotationStore.RecordWithRotationAudit(ctx, rec, sources,
			prevJTI, revocationReasonRotationReplaced,
			string(obsaudit.EventTokenExchanged), auditPayload.JSON(), now)
		if err != nil {
			return err
		}
		if revoked {
			// The token.revoked row and cluster propagation run after the
			// durable commit so propagation_mode reflects the real publish
			// outcome.
			s.emitRotationRevoked(ctx, rec.TenantID, prevJTI, revokedSub, now)
		}
		return nil
	case auditStore != nil:
		// Postgres path: one transaction binds the issued-token
		// INSERT and the audit_log INSERT under the §11.7 lock.
		_, err := auditStore.RecordWithAudit(ctx, rec, sources, string(obsaudit.EventTokenExchanged),
			auditPayload.JSON(), now)
		return err
	case s.issuedTokens != nil:
		// In-memory dev path: no advisory lock is needed because the
		// issued-tokens record and the audit append share no Postgres
		// state. The issued record is written first so the audit row
		// references a durable jti.
		if err := s.issuedTokens.Record(ctx, rec); err != nil {
			return err
		}
		// The accepted-exchange write-before-issue fail-closed obligation
		// (§13.3) is met by the production Postgres paths above. This
		// in-memory dev path is non-production, so the audit write is
		// best-effort and the returned error is discarded.
		_ = s.recordExchangeAudit(ctx, rec.TenantID, auditPayload)
		return nil
	default:
		// Test-only path with no durable issued-token store; the audit
		// write is best-effort here too (non-production), so the error is
		// discarded.
		_ = s.recordExchangeAudit(ctx, rec.TenantID, auditPayload)
		return nil
	}
}

// sourceRefusalReason reports the §13.3 step (1a) reason when err is a
// source refusal: a revoked source, an impersonation source, a source whose
// user is invalidated, or a parent at the lineage depth cap.
//
// spec: §13.3 (Credential Flow: Write-before-issue ordering)
func sourceRefusalReason(err error) (string, bool) {
	var refusal interface {
		error
		Reason() string
	}
	var (
		revokedErr *issuedtokenstore.SourceRevokedError
		impErr     *issuedtokenstore.SourceImpersonationError
		userErr    *issuedtokenstore.SourceUserInvalidatedError
		depthErr   *issuedtokenstore.LineageDepthError
	)
	switch {
	case errors.As(err, &revokedErr):
		refusal = revokedErr
	case errors.As(err, &impErr):
		refusal = impErr
	case errors.As(err, &userErr):
		refusal = userErr
	case errors.As(err, &depthErr):
		refusal = depthErr
	default:
		return "", false
	}
	return refusal.Reason(), true
}

// rejectRevokedSource renders the §13.3 step (1a) rejection. The signed
// token is discarded by the caller and never returned. The rejection
// token.exchanged audit row, with policy_result rejected:<reason> (one of
// subject_token_revoked, actor_token_revoked, caller_token_revoked,
// subject_token_impersonation, actor_token_impersonation,
// subject_user_invalidated, actor_user_invalidated,
// caller_user_invalidated, or lineage_depth_exceeded), is written through
// the Auditor, whose production implementation takes the §11.7 lock and
// commits before it returns, so the client receives the error only after
// the rejection audit is durable: 401 invalid_client for a refused caller
// token, and 400 invalid_grant otherwise. A failed
// rejection audit write returns 500 token_exchange_failed with the
// intended reason in the description, matching the §13.3 rejected-exchange
// discipline.
// spec: §13.3 (Credential Flow: Write-before-issue ordering).
func (s *Server) rejectRevokedSource(w http.ResponseWriter, r *http.Request, tenantID, reason string, caller bool, accepted exchangeAuditPayload, finish func(string)) {
	status, code := http.StatusBadRequest, "invalid_grant"
	if caller {
		status, code = http.StatusUnauthorized, "invalid_client"
	}
	rejection := accepted
	rejection.JTI = "" // The discarded token was never issued.
	rejection.GrantedScope = nil
	rejection.PolicyResult = "rejected:" + reason
	rejection.ErrorCode = code
	if err := s.recordExchangeAudit(r.Context(), tenantID, rejection); err != nil {
		writeOAuthError(w, http.StatusInternalServerError, "token_exchange_failed",
			"§13.3 rejection-audit write failed; intended rejection: "+reason)
		finish("token_exchange_failed")
		return
	}
	writeOAuthError(w, status, code, reason)
	finish(code)
}

// isSelfRotation reports whether this exchange is a §13.3
// self-rotation: the caller presents its own current token as the
// subject and requests a privilege-equivalent replacement (same audience
// set, same scope, no actor/delegation). On detection the previous token
// is revoked atomically with the mint, and a §16.7 token.revoked row with
// revocation_reason=rotation_replaced is emitted. The guard is
// deliberately narrow: a cross-audience or scope-narrowing self-exchange
// is a scope_narrow / dialect derivation, not a rotation, so its subject
// token is left live. A subject without an aud claim is compared as
// tokenexchange.DefaultAudience, the audience it grants. F-16.7.5.
//
// spec: §13.3 (Credential Flow) "Lineage of derived tokens.", "Scope
// narrowing enforcement." rule (c).
func (s *Server) isSelfRotation(issued tokenexchange.Issued, callerClaims, subjectClaims jwt.Claims, actorClaims *jwt.Claims) bool {
	return actorClaims == nil &&
		callerClaims.JWTID != "" &&
		callerClaims.JWTID == subjectClaims.JWTID &&
		sameStringSet(issued.Audience, tokenexchange.SubjectAudience(subjectClaims.Audience)) &&
		sameStringSet(issued.Scope, splitScope(subjectClaims.Scope))
}

// exchangeAuditPayload is the §16.7 / §25.4 token.exchanged audit row
// payload. The §13.3 record contains only claim identifiers and
// metadata — never the raw token, the subject_token bytes, or the
// actor_token bytes.
// spec: §13.3.
type exchangeAuditPayload struct {
	// ExchangeType is the §16.7 mandatory classification of the
	// exchange: `admin_rotation` (the general self/service-principal
	// rotation grant), `delegation_mint` (an actor-token delegation
	// child mint), `lease_issue` (credential-lease issuance), or
	// `scope_narrow` (an operability-scope narrowing derivation). Every
	// `token.exchanged` row carries it. spec: §16.7. SEC-TS-1.
	ExchangeType string `json:"exchange_type"`
	CallerSub    string `json:"caller_sub,omitempty"`
	SubjectSub   string `json:"subject_sub,omitempty"`
	JTI          string `json:"jti,omitempty"`
	// RequestedScope is the request's `scope` parameter, empty when the
	// request named none. GrantedScope is the issued token's scope, which
	// a rejected row does not carry.
	RequestedScope  []string  `json:"requested_scope,omitempty"`
	GrantedScope    []string  `json:"granted_scope,omitempty"`
	Audience        []string  `json:"audience,omitempty"`
	DelegationDepth int       `json:"delegation_depth,omitempty"`
	PolicyResult    string    `json:"policy_result"`
	ErrorCode       string    `json:"error_code,omitempty"`
	Now             time.Time `json:"timestamp"`
}

// JSON returns the audit payload as canonical JSON for the audit row.
func (p exchangeAuditPayload) JSON() json.RawMessage {
	b, _ := json.Marshal(p)
	return json.RawMessage(b)
}

// recordExchangeAudit writes a token.exchanged audit row through the
// configured Auditor (the in-memory dev path) and returns the
// auditor.Append error so callers can fail closed on a rejection-audit
// write failure (§13.3). When no Auditor is configured the call
// is a no-op returning nil; the durable Postgres write-before-issue path
// covers the accepted-exchange success case via IssuedTokenAuditStore.
// spec: §13.3.
func (s *Server) recordExchangeAudit(ctx context.Context, tenantID string, payload exchangeAuditPayload) error {
	if s.auditor == nil || tenantID == "" {
		return nil
	}
	_, err := s.auditor.Append(ctx, tenantID, string(obsaudit.EventTokenExchanged), payload.JSON(), payload.Now)
	return err
}

// rateLimitAuditPayload is the §13.3 token.exchange_rate_limited audit
// row body. Sampling guarantees one row per (tenant_id, sub,
// limit_tier) per 10s window per replica (§13.3).
type rateLimitAuditPayload struct {
	TenantID  string    `json:"tenant_id"`
	Sub       string    `json:"sub,omitempty"`
	LimitTier string    `json:"limit_tier"`
	Timestamp time.Time `json:"timestamp"`
}

// JSON returns the audit payload as canonical JSON for the audit row.
func (p rateLimitAuditPayload) JSON() json.RawMessage {
	b, _ := json.Marshal(p)
	return json.RawMessage(b)
}

// emitRateLimitAudit writes a token.exchange_rate_limited audit row on
// a sampled rate-limit rejection (one row per (tenant, sub, tier) per
// 10s window per replica, per §13.3 sampling discipline).
// spec: §13.3.
func (s *Server) emitRateLimitAudit(ctx context.Context, tenantID, sub, limitTier string, now time.Time) {
	if s.auditor == nil || tenantID == "" {
		return
	}
	payload := rateLimitAuditPayload{
		TenantID:  tenantID,
		Sub:       sub,
		LimitTier: limitTier,
		Timestamp: now,
	}
	_, _ = s.auditor.Append(ctx, tenantID, string(obsaudit.EventTokenExchangeRateLimited), payload.JSON(), now)
}

// EmitRevocation writes a token.revoked audit row for a Token Service-
// driven revocation (the GRPCServer.RevokeCredentials path). spec:
// §13.3.
func (s *Server) EmitRevocation(ctx context.Context, tenantID, sub, jti, reason string, at time.Time) {
	if s.auditor == nil || tenantID == "" {
		return
	}
	body, _ := json.Marshal(struct {
		Sub       string    `json:"sub,omitempty"`
		JTI       string    `json:"jti,omitempty"`
		Reason    string    `json:"reason,omitempty"`
		Timestamp time.Time `json:"timestamp"`
	}{Sub: sub, JTI: jti, Reason: reason, Timestamp: at})
	_, _ = s.auditor.Append(ctx, tenantID, string(obsaudit.EventTokenRevoked), json.RawMessage(body), at)
}

// handleRevocationRequest serves the §13.3 / §8.3 recursive
// revocation request (`requested_token_type=...:access_token:revoked`).
// It accepts the request only from the subject's own principal or a
// tenant administrator (authorizeRevocation), and refuses a caller whose
// own token is revoked. It revokes the subject token (the root) and every
// descendant reachable through parent_jti, recording the root first when
// it has no issued_tokens row, then emits one §16.7 token.revoked audit
// row per revoked node — `explicit_revoke` for the root and
// `cascade_from_parent` for each descendant — and pushes each revoked jti
// onto the cluster revocation propagation seam. Before the cascade it ends
// the impersonation sessions whose impersonator link names a token of the
// root's subtree (revokeImpersonationsFrom), so a failure there leaves the
// caller live for a retry. The revocation is durable in Postgres before
// the success response is returned. F-16.7.5.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization.", "Lineage of derived tokens."
func (s *Server) handleRevocationRequest(w http.ResponseWriter, r *http.Request, rawSubject string, caller, subject jwt.Claims, now time.Time, finish func(string)) {
	if caller.TenantID != subject.TenantID {
		writeOAuthError(w, http.StatusForbidden, "invalid_grant", "cross-tenant revocation is not permitted")
		finish("invalid_grant")
		return
	}
	allowed, err := s.authorizeRevocation(r.Context(), caller, subject)
	if err != nil {
		writeRoleLookupError(w, finish, err)
		return
	}
	if !allowed {
		writeOAuthError(w, http.StatusForbidden, "unauthorized_client",
			"a revocation request is accepted only from the token's own user or a tenant administrator")
		finish("unauthorized_client")
		return
	}
	if subject.JWTID == "" {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "subject_token carries no jti to revoke")
		finish("invalid_request")
		return
	}
	rs, ok := s.issuedTokens.(RevocationStore)
	if !ok {
		w.Header().Set("Retry-After", "5")
		writeOAuthError(w, http.StatusServiceUnavailable, "token_store_unavailable",
			"§13.3 recursive revocation requires a durable issued-token store")
		finish("token_store_unavailable")
		return
	}
	stepRevoked, err := s.revokeImpersonationsFrom(r.Context(), caller, subject.TenantID, subject.JWTID, now)
	if err != nil {
		writeImpersonationStepError(w, finish, err)
		return
	}
	res, err := rs.RevokeLineage(r.Context(), issuedtokenstore.LineageRevocation{
		TenantID:           subject.TenantID,
		CallerJTI:          caller.JWTID,
		CallerSubject:      caller.Subject,
		StepRevokedCallers: stepRevoked,
		Root:               revocationRoot(rawSubject, subject, now),
		RootReason:         revocationReasonExplicit,
		ChildReason:        revocationReasonCascade,
		At:                 now,
	})
	if err != nil {
		writeCascadeError(w, finish, err)
		return
	}
	for _, rt := range res.Revoked {
		s.emitTokenRevoked(r.Context(), subject.TenantID, rt, subject.JWTID, now)
	}
	// revoked_count counts the request's own tenant only; the impersonation
	// sessions ended in other tenants are reported by their token.revoked
	// rows in those tenants.
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked":       true,
		"revoked_count": len(res.Revoked),
	})
	finish("")
}

// writeImpersonationStepError renders a failure of the impersonation
// step, which runs before the request's cascade: a revoked caller token or
// an invalidated caller user is refused with 401 invalid_client, and any
// other failure, a deadlock on the last attempt included, with 500
// token_exchange_failed. The step's transaction rolled back in every
// tenant either way, so a retry runs both steps again.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization.", "Platform-admin impersonation." rule 7.
func writeImpersonationStepError(w http.ResponseWriter, finish func(string), err error) {
	if writeCallerRefusal(w, finish, err) {
		return
	}
	writeOAuthError(w, http.StatusInternalServerError, "token_exchange_failed",
		"the impersonation sessions the lineage started were not ended, and nothing was revoked; retry the request: "+err.Error())
	finish("token_exchange_failed")
}

// writeCascadeError renders a failure of the recursive revocation's
// cascade: a refused caller with 401 invalid_client, an unknown root with
// 400 invalid_grant, a lock acquisition or statement timeout with the
// retryable 503 REVOCATION_TIMEOUT, and any other failure as a store
// failure.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization."
func writeCascadeError(w http.ResponseWriter, finish func(string), err error) {
	switch {
	case writeCallerRefusal(w, finish, err):
	case errors.Is(err, issuedtokenstore.ErrNotFound):
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant",
			"subject_token jti is not a known issued token")
		finish("invalid_grant")
	case errors.Is(err, issuedtokenstore.ErrRevocationTimeout):
		writeRevocationTimeout(w)
		finish("revocation_timeout")
	default:
		writeIssueStoreError(w, finish, err)
	}
}

// writeCallerRefusal renders the refusal of a recursive revocation's
// caller and reports whether err was one: 401 invalid_client for a revoked
// caller token, and 401 invalid_client with the reason
// caller_user_invalidated for an invalidated caller user.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization."
func writeCallerRefusal(w http.ResponseWriter, finish func(string), err error) bool {
	switch {
	case errors.Is(err, issuedtokenstore.ErrCallerRevoked):
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "the caller token is revoked")
	case errors.Is(err, issuedtokenstore.ErrCallerUserInvalidated):
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "caller_user_invalidated")
	default:
		return false
	}
	finish("invalid_client")
	return true
}

// revocationTimeoutRetryAfterSeconds is the Retry-After of a cascade that
// timed out. One second lets the issuances that queued behind the
// advisory lock drain before the client retries.
const revocationTimeoutRetryAfterSeconds = 1

// writeRevocationTimeout writes the retryable 503 REVOCATION_TIMEOUT of a
// cascade that did not acquire the per-tenant audit advisory lock within
// its acquisition timeout or reached its statement timeout, in the Lenny
// error envelope with retryable true and Retry-After.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization.", §15.1
func writeRevocationTimeout(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", strconv.Itoa(revocationTimeoutRetryAfterSeconds))
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":      "REVOCATION_TIMEOUT",
			"message":   "the revocation did not complete within its lock or statement timeout and revoked nothing; retry the request",
			"retryable": true,
		},
	})
}

// revocationRoot returns the row a recursive revocation records for its
// root when the root has no issued_tokens row: the subject's jti, tenant,
// sub, scope, audience, issue and expiry instants, and the SHA-256 of the
// raw subject token. A subject without an exp yields a row without a
// token hash, which RevokeLineage refuses as unknown rather than record a
// row the expired-row GC could not bound.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization."
func revocationRoot(rawSubject string, subject jwt.Claims, now time.Time) issuedtokenstore.IssuedToken {
	root := issuedtokenstore.IssuedToken{JTI: subject.JWTID}
	exp := subject.ExpiryTime()
	if exp.IsZero() {
		return root
	}
	issuedAt := now
	if subject.IssuedAt > 0 {
		issuedAt = time.Unix(subject.IssuedAt, 0).UTC()
	}
	hash := sha256.Sum256([]byte(rawSubject))
	root.TenantID = subject.TenantID
	root.Subject = subject.Subject
	root.TokenHash = hash[:]
	root.Scope = splitScope(subject.Scope)
	root.Audience = strings.Join(subject.Audience, " ")
	root.Audiences = append([]string{}, subject.Audience...)
	root.IssuedAt = issuedAt
	root.ExpiresAt = exp
	return root
}

// revokeImpersonationsFrom runs the impersonation step of a recursive
// revocation before the request's cascade revokes anything: in one
// transaction in the request's tenant it refuses a revoked caller or an
// invalidated caller user, and revokes the active impersonation rows whose
// impersonator link names a token of the root's subtree, in the request's
// tenant and in each target tenant a start record names. It then audits
// and propagates each ended session through emitTokenRevoked under the
// session's own tenant, and returns the jtis it revoked in the request's
// tenant, which the cascade accepts as a revoked caller. A store without
// the step (the in-memory dev store) ends nothing.
//
// spec: §13.3 (Credential Flow) "Lineage of derived tokens.",
// "Platform-admin impersonation." rules 4 and 7, "Recursive-revocation
// request authorization."
func (s *Server) revokeImpersonationsFrom(ctx context.Context, caller jwt.Claims, tenantID, rootJTI string, now time.Time) ([]string, error) {
	store, ok := s.issuedTokens.(ImpersonationStepStore)
	if !ok {
		return nil, nil
	}
	res, err := store.RevokeImpersonationStep(ctx, issuedtokenstore.ImpersonationStep{
		TenantID:      tenantID,
		CallerJTI:     caller.JWTID,
		CallerSubject: caller.Subject,
		RootJTI:       rootJTI,
		Reason:        revocationReasonCascade,
		At:            now,
	})
	if err != nil {
		return nil, err
	}
	for _, imp := range res.Revoked {
		s.emitTokenRevoked(ctx, imp.TenantID, issuedtokenstore.RevokedToken{JTI: imp.JTI, Subject: imp.Subject}, rootJTI, now)
	}
	return res.JTIsIn(tenantID), nil
}

// authorizeRevocation reports whether the caller may revoke the subject
// token: the caller is the subject's own principal, or it holds the
// tenant-admin or platform-admin role. The caller's roles are its
// platform-managed assignment when one exists, and its token's roles
// claim otherwise; a failed lookup returns the error, and the caller
// refuses the request. The tenant check runs before it, so an
// administrator acts only within its own tenant.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization."
func (s *Server) authorizeRevocation(ctx context.Context, caller, subject jwt.Claims) (bool, error) {
	if caller.Subject != "" && caller.Subject == subject.Subject {
		return true, nil
	}
	roles := caller.Roles
	if s.platformRoles != nil && caller.Subject != "" {
		assigned, found, err := s.platformRoles.ResolveRoles(ctx, caller.TenantID, caller.Subject)
		if err != nil {
			return false, err
		}
		if found {
			roles = assigned
		}
	}
	for _, r := range roles {
		if r == auth.RoleTenantAdmin || r == auth.RolePlatformAdmin {
			return true, nil
		}
	}
	return false, nil
}

// writeRoleLookupError refuses a revocation request whose caller role
// lookup failed: 503 token_store_unavailable during a Postgres outage, and
// 500 token_exchange_failed otherwise.
//
// spec: §13.3 (Credential Flow) "Recursive-revocation request
// authorization."
func writeRoleLookupError(w http.ResponseWriter, finish func(string), err error) {
	if pgtenant.IsUnavailable(err) {
		w.Header().Set("Retry-After", "5")
		writeOAuthError(w, http.StatusServiceUnavailable, "token_store_unavailable",
			"the caller's role assignment cannot be read during a Postgres outage")
		finish("token_store_unavailable")
		return
	}
	writeOAuthError(w, http.StatusInternalServerError, "token_exchange_failed",
		"the caller's role assignment lookup failed: "+err.Error())
	finish("token_exchange_failed")
}

// emitTokenRevoked writes the §16.7 token.revoked audit row for one
// revoked node and propagates the revocation cluster-wide. The root of
// a cascade carries `revocation_reason=explicit_revoke` and no
// `cascade_root_jti`; each descendant carries `cascade_from_parent` and
// the root jti. F-16.7.5.
func (s *Server) emitTokenRevoked(ctx context.Context, tenantID string, rt issuedtokenstore.RevokedToken, rootJTI string, at time.Time) {
	reason := revocationReasonCascade
	cascadeRoot := rootJTI
	if rt.IsRoot {
		reason = revocationReasonExplicit
		cascadeRoot = ""
	}
	mode := s.propagateRevocation(ctx, tenantID, rt.JTI)
	if s.auditor == nil || tenantID == "" {
		return
	}
	body, _ := json.Marshal(revokedAuditPayload{
		RevokedJTI:       rt.JTI,
		RevokedSub:       rt.Subject,
		RevocationReason: reason,
		CascadeRootJTI:   cascadeRoot,
		PropagationMode:  mode,
		Timestamp:        at,
	})
	_, _ = s.auditor.Append(ctx, tenantID, string(obsaudit.EventTokenRevoked), json.RawMessage(body), at)
}

// emitRotationRevoked writes the §16.7 token.revoked row for a
// rotation_replaced revocation and propagates the revoked jti
// cluster-wide. The revoked token is the caller's previous token, which
// was atomically revoked inside the write-before-issue transaction that
// minted its replacement (§13.3). A rotation is not a cascade,
// so the row carries no cascade_root_jti. F-16.7.5.
func (s *Server) emitRotationRevoked(ctx context.Context, tenantID, revokedJTI, revokedSub string, at time.Time) {
	mode := s.propagateRevocation(ctx, tenantID, revokedJTI)
	if s.auditor == nil || tenantID == "" {
		return
	}
	body, _ := json.Marshal(revokedAuditPayload{
		RevokedJTI:       revokedJTI,
		RevokedSub:       revokedSub,
		RevocationReason: revocationReasonRotationReplaced,
		PropagationMode:  mode,
		Timestamp:        at,
	})
	_, _ = s.auditor.Append(ctx, tenantID, string(obsaudit.EventTokenRevoked), json.RawMessage(body), at)
}

// propagateRevocation publishes a revoked jti onto the cluster EventBus
// and reports the resulting §16.7 propagation_mode. A nil propagator or
// a publish failure yields `postgres_only`: Postgres remains the
// authoritative revocation store, so peers fall back to the
// issued_tokens.revoked_at check. F-16.7.5.
//
// It also observes the §16.1 lenny_token_revocation_propagation_seconds
// histogram keyed by the resulting outcome, measuring the elapsed time
// from the durable revocation write (this call is invoked once the
// revoked_at COMMIT has landed) to the propagation-path completion, so
// the §16.5 TokenRevocationPropagationLag alert on the `eventbus`
// outcome is fireable. spec: §16.5, §16.7. SEC-TS-1.
func (s *Server) propagateRevocation(ctx context.Context, tenantID, jti string) string {
	start := s.clockNow()
	mode := propagationModePostgresOnly
	if s.revocationPropagator != nil {
		if err := s.revocationPropagator(ctx, tenantID, jti); err == nil {
			mode = propagationModeEventBus
		}
	}
	s.metrics.ObserveRevocationPropagation(mode, s.clockNow().Sub(start))
	return mode
}

// clockNow returns the Options.Now clock, or time.Now when none is
// configured. The handler and the rate limiter read the same clock.
func (s *Server) clockNow() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func parseRequest(r *http.Request) (Request, error) {
	switch {
	case strings.HasPrefix(r.Header.Get("Content-Type"), "application/json"):
		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return Request{}, err
		}
		return req, nil
	default:
		if err := r.ParseForm(); err != nil {
			return Request{}, err
		}
		expiresIn, err := parseFormExpiresIn(r.PostForm)
		if err != nil {
			return Request{}, err
		}
		return Request{
			GrantType:          r.PostForm.Get("grant_type"),
			SubjectToken:       r.PostForm.Get("subject_token"),
			SubjectTokenType:   r.PostForm.Get("subject_token_type"),
			ActorToken:         r.PostForm.Get("actor_token"),
			ActorTokenType:     r.PostForm.Get("actor_token_type"),
			RequestedTokenType: r.PostForm.Get("requested_token_type"),
			Scope:              r.PostForm.Get("scope"),
			Audience:           r.PostForm.Get("audience"),
			ExpiresIn:          expiresIn,
		}, nil
	}
}

// parseFormExpiresIn returns the expires_in form field as a pointer, nil
// when the form does not carry the field, or an error when the value is not
// an integer.
func parseFormExpiresIn(form url.Values) (*int64, error) {
	if !form.Has("expires_in") {
		return nil, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(form.Get("expires_in")), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("expires_in is not an integer: %w", err)
	}
	return &n, nil
}

func toExchangeToken(c jwt.Claims) tokenexchange.Token {
	return tokenexchange.Token{
		TenantID:        c.TenantID,
		Subject:         c.Subject,
		SessionID:       c.SessionID,
		CallerType:      tokenexchange.CallerType(c.CallerType),
		DelegationDepth: c.DelegationDepth,
		Scope:           splitScope(c.Scope),
		Audience:        append([]string{}, c.Audience...),
		// §13.3(e): the subject's narrowed operability-tool
		// allowlist is carried into the exchange so Validate can preserve
		// or further narrow it rather than dropping it.
		AuthorizedTools: append([]string{}, c.AuthorizedTools...),
		Typ:             tokenexchange.TokenType(c.Typ),
		Exp:             c.ExpiryTime(),
		Origin:          c.Origin,
		Act:             exchangeActor(c.Act),
	}
}

// exchangeActor maps a token's `act` claim onto the validator's Actor,
// nil when the token carries none.
func exchangeActor(a *jwt.ActorClaim) *tokenexchange.Actor {
	if a == nil {
		return nil
	}
	return &tokenexchange.Actor{
		Subject:         a.Subject,
		TenantID:        a.TenantID,
		SessionID:       a.SessionID,
		DelegationDepth: a.DelegationDepth,
	}
}

// sameStringSet reports whether a and b contain the same set of
// non-empty strings, ignoring order and duplicates. The §13.3 rotation
// guard uses it to distinguish a privilege-equivalent self-rotation
// (issued audience and scope equal the subject's) from a scope-narrowing
// or cross-dialect self-exchange. F-16.7.5.
func sameStringSet(a, b []string) bool {
	sa := stringSet(a)
	sb := stringSet(b)
	if len(sa) != len(sb) {
		return false
	}
	for k := range sa {
		if _, ok := sb[k]; !ok {
			return false
		}
	}
	return true
}

func stringSet(xs []string) map[string]struct{} {
	s := make(map[string]struct{}, len(xs))
	for _, x := range xs {
		if x != "" {
			s[x] = struct{}{}
		}
	}
	return s
}

func splitScope(s string) []string { return splitSpace(s) }
func splitSpace(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return strings.Fields(s)
}

func mapStatus(rfcCode string) int {
	switch rfcCode {
	case "invalid_request", "invalid_grant", "unauthorized_client", "unsupported_grant_type":
		return http.StatusBadRequest
	case "invalid_client":
		return http.StatusUnauthorized
	case "invalid_scope":
		return http.StatusBadRequest
	}
	return http.StatusBadRequest
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":             code,
		"error_description": description,
	})
}

// is5xxErrorClass reports whether the RFC 8693 / §13.3 error class maps
// to a 5xx response, so the §16.1 lenny_oauth_token_5xx_total counter is
// incremented for it. The 4xx classes (invalid_client, invalid_grant,
// invalid_request, unsupported_grant_type, invalid_scope) and the 429
// rate_limited class are excluded. spec: §16.1. F-13.3.4.
func is5xxErrorClass(c string) bool {
	switch c {
	case "server_error", "token_exchange_failed", "token_store_unavailable",
		"token_validation_unavailable", "kms_signing_unavailable", "revocation_timeout":
		return true
	}
	return false
}

// writeIssueStoreError maps a write-before-issue store failure to the
// §13.3 response. A Postgres outage (primary unreachable or in failover)
// is unavailability: the caller receives `503 token_store_unavailable`
// and the §16.5 TokenStoreUnavailable alert fires; the platform does not
// fall back to issuing tokens without audit coverage. Any other failure
// (a constraint violation, a logic bug) is a `500 token_exchange_failed`:
// the write-before-issue invariant could not be satisfied so no token is
// issued, matching the §13.3 code for a failed exchange write.
// spec: §13.3. F-13.3.4.
func writeIssueStoreError(w http.ResponseWriter, finish func(string), err error) {
	if pgtenant.IsUnavailable(err) {
		w.Header().Set("Retry-After", "5")
		writeOAuthError(w, http.StatusServiceUnavailable, "token_store_unavailable",
			"§13.3 token issuance is unavailable during a Postgres outage: "+err.Error())
		finish("token_store_unavailable")
		return
	}
	writeOAuthError(w, http.StatusInternalServerError, "token_exchange_failed",
		"§13.3 write-before-issue failed: "+err.Error())
	finish("token_exchange_failed")
}

// writeKMSUnavailable writes the §10.2 / §15.1
// KMS_SIGNING_UNAVAILABLE envelope: HTTP 503 with `retryable: true` and
// `Retry-After: retryAfterSeconds`, the breaker's remaining cooldown
// when it is open and 1 second otherwise. The body uses the Lenny error envelope (rather than the
// OAuth envelope) because §15.1's catalog row carries the code and
// transient classification, and a client matching on the catalog
// expects the lenny shape.
func writeKMSUnavailable(w http.ResponseWriter, description string, retryAfterSeconds int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds))
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":      "KMS_SIGNING_UNAVAILABLE",
			"message":   description,
			"retryable": true,
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Helpers to keep go vet quiet about unused imports if we ever
// rearrange the types.
var _ = auth.TokenUserBearer

// newJTI returns a fresh RFC 7519 token identifier. The identifier is a
// hex-encoded 128-bit value drawn from crypto/rand so two simultaneously
// started Token Service replicas cannot collide on the
// `issued_tokens.jti` primary key. spec: §4.3 — replicas serve
// any request with no affinity requirements, which requires
// collision-safe identifiers across processes.
//
// The same pattern is used at pkg/credential/lease_mint.go for lease
// IDs.
func newJTI() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("tokenservice: generate jti: %w", err)
	}
	return "jti_" + hex.EncodeToString(b[:]), nil
}
