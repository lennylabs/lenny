// SPDX-License-Identifier: MIT

// Package idempotencymw wraps any http.Handler with §11.5 idempotency
// enforcement. The middleware reads the Idempotency-Key header on
// every POST, hashes the request body, and consults the configured
// Store. On a match-with-same-body it replays the cached Response.
// On a match-with-different-body it returns the §11.5
// 422 IDEMPOTENCY_KEY_REUSED envelope.
//
// The Store interface is small enough that callers can plug in either
// the in-memory implementation in this package or a Postgres-backed
// implementation in a later phase. Both implementations satisfy the
// same wire-level contract; the contract tests in
// tests/contract/rest_idempotency/ exercise the middleware
// itself, not the store.
package idempotencymw

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lennylabs/lenny/pkg/api/errorclassify"
	"github.com/lennylabs/lenny/pkg/idempotency"
)

// Store is the persistence contract the middleware drives. Production
// uses a Postgres-backed implementation; the in-memory store below
// satisfies the same shape for tests and the minimal gateway.
//
// Every method addresses a record by its full idempotency.Key, the record
// scope of the request: the principal's tenant, subject, source, and session
// dimension, the method, the route and its path parameters, the effective
// audience, and the caller's key string. A store keys a record by
// the tenant, the subject, and Key.Digest, and never matches a record across
// scopes.
type Store interface {
	// Get returns the stored Record for key or the zero value when no
	// record exists.
	Get(ctx context.Context, key idempotency.Key) (idempotency.Record, bool, error)

	// Put inserts or replaces a record under record.Key, with the storing
	// credential of record.StoredBy. Implementations MUST honour the §11.5
	// 24-hour TTL via Record.StoredAt.
	Put(ctx context.Context, record idempotency.Record) error

	// Claim atomically reserves key. When no live record exists, a
	// pending row (Response.StatusCode == 0) is written with the inbound
	// bodyHash and the call returns claimed=true. When a live record
	// already exists, it is returned with claimed=false so the middleware
	// can branch on its state (pending → in-flight, matching hash →
	// replay, different hash → 422 reuse). An expired record (older than
	// the §11.5 24-hour TTL) is treated as absent and overwritten by the
	// fresh claim. spec: §11.5; F-11.5.2.
	Claim(ctx context.Context, key idempotency.Key, bodyHash string, now time.Time) (existing idempotency.Record, claimed bool, err error)

	// Release deletes the row for key. The middleware calls it when the
	// inner handler returns a 5xx (so a retry can re-execute) or when the
	// captured response was streamed and is not safely replayable.
	// Releasing a non-existent row is not an error.
	// spec: §11.5; F-11.5.2, F-11.5.3, F-11.5.10.
	Release(ctx context.Context, key idempotency.Key) error
}

// MemoryStore is an in-memory Store backing tests and the minimal
// gateway. The map is keyed by idempotency.Key.MapKey (the tenant, the
// subject, and the scope digest) and protected by an RWMutex.
type MemoryStore struct {
	mu      sync.RWMutex
	records map[string]idempotency.Record
	now     func() time.Time
}

// NewMemoryStore returns an empty in-memory Store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		records: make(map[string]idempotency.Record),
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// Get returns the live record filed under key.
func (m *MemoryStore) Get(_ context.Context, key idempotency.Key) (idempotency.Record, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.records[key.MapKey()]
	if !ok {
		return idempotency.Record{}, false, nil
	}
	// Treat expired records as absent so the middleware writes a fresh entry.
	if rec.IsExpired(m.now()) {
		return idempotency.Record{}, false, nil
	}
	return rec, true, nil
}

// Put inserts or replaces the record filed under rec.Key. Like the
// Postgres store, it refuses a key that fails validation, so neither store
// files a record under an empty tenant or subject.
func (m *MemoryStore) Put(_ context.Context, rec idempotency.Record) error {
	if err := rec.Key.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.StoredAt.IsZero() {
		rec.StoredAt = m.now()
	}
	m.records[rec.Key.MapKey()] = rec
	return nil
}

// Claim atomically inserts a pending row for key when no live record
// exists, or returns the existing record without modifying it. The
// pending row's Response.StatusCode is zero — the sentinel the
// middleware reads when a concurrent retry arrives mid-execution. An
// expired record (older than the §11.5 24-hour TTL) is treated as
// absent so the new caller wins the slot. A key that fails validation is
// refused. spec: §11.5; F-11.5.2.
func (m *MemoryStore) Claim(_ context.Context, key idempotency.Key, bodyHash string, now time.Time) (idempotency.Record, bool, error) {
	if err := key.Validate(); err != nil {
		return idempotency.Record{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec, ok := m.records[key.MapKey()]; ok && !rec.IsExpired(now) {
		return rec, false, nil
	}
	m.records[key.MapKey()] = idempotency.Record{
		Key:      key,
		BodyHash: bodyHash,
		Response: idempotency.Response{StatusCode: 0},
		StoredAt: now,
	}
	return idempotency.Record{}, true, nil
}

// Release removes the pending or final row for key. Used by the
// middleware on 5xx/streaming paths so a retry can re-execute against a
// healthy backend. A missing row is not an error.
// spec: §11.5; F-11.5.2, F-11.5.3.
func (m *MemoryStore) Release(_ context.Context, key idempotency.Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.records, key.MapKey())
	return nil
}

// DeleteByUser deletes every record of one user in one tenant, whatever its
// scope digest, and returns the number deleted. User erasure runs it as
// its idempotency-records step.
//
// spec: §12.8 (Compliance Interfaces)
func (m *MemoryStore) DeleteByUser(_ context.Context, tenantID, subject string) (int, error) {
	if tenantID == "" || subject == "" {
		return 0, errors.New("idempotency: DeleteByUser needs a tenant and a subject")
	}
	return m.deleteWhere(func(k idempotency.Key) bool {
		return k.TenantID == tenantID && k.Subject == subject
	}), nil
}

// DeleteByTenant deletes every record of one tenant and returns the number
// deleted. Tenant deletion Phase 4 runs it as its idempotency-records step.
//
// spec: §12.8 (Compliance Interfaces)
func (m *MemoryStore) DeleteByTenant(_ context.Context, tenantID string) (int, error) {
	if tenantID == "" {
		return 0, errors.New("idempotency: DeleteByTenant needs a tenant")
	}
	return m.deleteWhere(func(k idempotency.Key) bool { return k.TenantID == tenantID }), nil
}

// deleteWhere deletes the records whose key matches and returns the count.
func (m *MemoryStore) deleteWhere(match func(idempotency.Key) bool) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for k, rec := range m.records {
		if match(rec.Key) {
			delete(m.records, k)
			n++
		}
	}
	return n
}

// HeaderName is the §11.5 HTTP header that carries the idempotency
// key on REST requests.
const HeaderName = "Idempotency-Key"

// Metrics is the subset of gatewaymetrics.Metrics the §11.5 middleware
// emits. A nil Metrics passes every call through to a no-op so the
// middleware remains usable in tests and minimal gateways that do not
// register a registry. spec: §11.5.
type Metrics interface {
	// IncIdempotencyCacheWriteFailure increments
	// lenny_idempotency_cache_write_failures_total when the durable
	// store rejects a Put after the inner handler already executed —
	// the silent-failure case F-11.5.4 calls out.
	IncIdempotencyCacheWriteFailure(tenantID string)

	// IncIdempotencyCacheSkipped increments
	// lenny_idempotency_cache_skipped_total when the middleware
	// declines to persist the response by policy (5xx status from the
	// inner handler) — the 24-hour-error-replay case F-11.5.3.
	// reason is one of: "server_error", "streamed", "forward_refused" (a
	// §29.3 Forwarding rule 6 or rule 7 refusal), "credential" (a response
	// carrying a credential a replay cannot mint again), or "refusal" (a
	// refusal whose condition can clear).
	IncIdempotencyCacheSkipped(tenantID, reason string)

	// IncIdempotencyReplayOtherCredential increments
	// lenny_idempotency_replay_other_credential_total when the middleware
	// replays a stored response to a request whose credential differs from
	// the one that stored it. source is the principal source of the
	// replaying request.
	IncIdempotencyReplayOtherCredential(tenantID, source string)
}

// Options configures a Middleware.
type Options struct {
	// PrincipalFromRequest returns the request's authenticated principal
	// as an idempotency.Key: its tenant, its subject, its source, and its
	// session dimension. The middleware fills the method, the route, the
	// path parameters, and the key itself. The gateway wires it to the principal
	// the auth middleware attaches to the request context. There is no
	// default: a nil resolver resolves no tenant, and the middleware refuses
	// every keyed request.
	PrincipalFromRequest func(*http.Request) idempotency.Key

	// CredentialFromRequest returns the credential of the request's
	// principal, its jti and the client of an identity-provider token. The
	// middleware records it on a stored record and compares it with the
	// stored one on a replay. Nil records the empty credential.
	CredentialFromRequest func(*http.Request) idempotency.Credential

	// Stored reports whether a keyed request that passed AllowedMethods and
	// AllowedPaths is stored, from its buffered body. A request it refuses
	// runs without a claim and is never stored. The gateway wires it for
	// /mcp, which stores only the tools/call requests of the allow-listed
	// tools. Nil stores every admitted request.
	Stored func(r *http.Request, body []byte) bool

	// Route returns the pattern of the route the request router matches
	// for the request, with every wildcard it registered, and the values
	// the wildcards match. The gateway wires RouteOf over its client mux.
	// Nil scopes each request by its literal path, which never merges two
	// paths into one route.
	Route func(*http.Request) (string, map[string]string)

	// MaxBodyBytes caps the body the middleware buffers in memory
	// before hashing. Required because the middleware must read the
	// entire body, hash it, then either replay (no inner handler call)
	// or pass to the inner handler with a fresh reader.
	// Zero means 1 MiB.
	MaxBodyBytes int64

	// AllowedMethods restricts the methods the middleware will admit
	// when an Idempotency-Key header is present. Requests on any other
	// method pass through to the inner handler untouched (header is
	// ignored, no cache lookup, no cache write). Nil defaults to
	// {http.MethodPost} — the §11.5 critical operations are all POSTs.
	// spec: §11.5; F-11.5.7.
	AllowedMethods []string

	// AllowedPaths restricts which paths the middleware admits. Each
	// entry is a literal prefix match against r.URL.Path (so
	// "/v1/sessions" matches "/v1/sessions" and
	// "/v1/sessions/{id}/start"). Nil leaves every path admissible,
	// preserving the legacy behaviour for tests that wire the
	// middleware directly on a single handler; production callers
	// SHOULD pass the §11.5 enumerated set so a misguided client cannot
	// drag a non-critical endpoint into the cache. spec: §11.5; F-11.5.7.
	AllowedPaths []string

	// Admit holds the replay admission hook of each route, keyed by the
	// route pattern Route resolves. Before the middleware replays a stored
	// response, it runs the hook of the request's route; a hook that writes
	// a refusal and returns false ends the request with that refusal, and
	// the record stays in place. A route with no hook replays without a
	// check.
	Admit map[string]AdmitFunc

	// Metrics receives §11.5 cache-write failure and skip counters.
	// Nil leaves observability disabled — the middleware still enforces
	// and still skips identically. spec: §11.5; F-11.5.4.
	Metrics Metrics

	// FinalWriteTimeout bounds the final store or release of a record after
	// the operation ran, which runs without the request's cancellation.
	// Zero means DefaultFinalWriteTimeout.
	FinalWriteTimeout time.Duration

	// Logger receives a structured WARN line whenever the durable
	// store rejects a Put or the middleware declines to cache an inner
	// 5xx response. Nil uses log.Default(). spec: F-11.5.3, F-11.5.4.
	Logger *log.Logger
}

// AdmitFunc is a replay admission hook: it runs the checks a route's
// operation runs before it executes that can refuse the caller after the
// first request, writes the refusal and returns false when one refuses, and
// returns true otherwise.
type AdmitFunc func(w http.ResponseWriter, r *http.Request) bool

// Wrap returns an http.Handler that applies §11.5 idempotency before
// invoking inner. Requests without an Idempotency-Key header pass
// through untouched.
func Wrap(inner http.Handler, store Store, opts Options) http.Handler {
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = 1 << 20
	}
	if opts.AllowedMethods == nil {
		opts.AllowedMethods = []string{http.MethodPost}
	}
	return &middleware{inner: inner, store: store, opts: opts}
}

type middleware struct {
	inner http.Handler
	store Store
	opts  Options
}

// methodAllowed reports whether method is in opts.AllowedMethods. The
// default set is {POST}; an empty slice (zero-value after Wrap's
// fixup) admits nothing — the caller is expected to leave AllowedMethods
// nil if they want the default.
func (m *middleware) methodAllowed(method string) bool {
	for _, ok := range m.opts.AllowedMethods {
		if strings.EqualFold(ok, method) {
			return true
		}
	}
	return false
}

// pathAllowed reports whether path is admissible under opts.AllowedPaths.
// A nil/empty slice admits every path so single-handler test wiring
// continues to work without an explicit allow-list. Each entry uses
// the same `{var}` placeholder syntax as the Go 1.22 mux pattern (e.g.
// `/v1/sessions/{id}/finalize` matches `/v1/sessions/abc/finalize`); a
// trailing `/...` admits the segment subtree (e.g. `/v1/sessions/{id}/tool-use/...`
// matches the whole approve/deny suffix tree). spec: §11.5; F-11.5.7.
func (m *middleware) pathAllowed(path string) bool {
	if len(m.opts.AllowedPaths) == 0 {
		return true
	}
	for _, pattern := range m.opts.AllowedPaths {
		if pattern == "" {
			continue
		}
		if matchPathPattern(pattern, path) {
			return true
		}
	}
	return false
}

// matchPathPattern reports whether the request path satisfies the
// pattern. Segments matching `{name}` consume one segment of any
// (non-empty) value; a literal `...` tail (preceded by /) matches the
// rest of the path. spec: §11.5; F-11.5.7.
func matchPathPattern(pattern, path string) bool {
	patSegs := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	pathSegs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, ps := range patSegs {
		if ps == "..." {
			return true
		}
		if i >= len(pathSegs) {
			return false
		}
		if strings.HasPrefix(ps, "{") && strings.HasSuffix(ps, "}") {
			if pathSegs[i] == "" {
				return false
			}
			continue
		}
		if ps != pathSegs[i] {
			return false
		}
	}
	return len(patSegs) == len(pathSegs)
}

func (m *middleware) logger() *log.Logger {
	if m.opts.Logger != nil {
		return m.opts.Logger
	}
	return log.Default()
}

func (m *middleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get(HeaderName)
	if key == "" {
		m.inner.ServeHTTP(w, r)
		return
	}

	// spec: §11.5 — the six "critical operations" are all
	// mutating POSTs. An Idempotency-Key header on any other method
	// is a caller mistake; passing the request through (instead of
	// caching it) keeps the §11.5 contract honest and prevents a
	// stale GET response from masking subsequent state changes for
	// 24 hours. Closes F-11.5.7.
	if !m.methodAllowed(r.Method) || !m.pathAllowed(r.URL.Path) {
		m.inner.ServeHTTP(w, r)
		return
	}

	body, err := readBodyLimited(r, m.opts.MaxBodyBytes)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", err.Error(), nil)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	if m.opts.Stored != nil && !m.opts.Stored(r, body) {
		// A keyed request the storage allow-list leaves out runs and is
		// not stored.
		m.inner.ServeHTTP(w, r)
		return
	}

	idemKey, ok := m.resolveKey(w, r, key)
	if !ok {
		return
	}
	if err := idemKey.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", err.Error(), nil)
		return
	}
	cred := m.credential(r)
	hash := idempotency.HashBody(body)

	now := time.Now().UTC()
	// spec: §11.5 — "without re-executing the operation". The
	// atomic Claim inserts a pending row (Response.StatusCode == 0)
	// before the inner handler runs, so a concurrent retry that arrives
	// mid-execution observes the claim and is rejected with
	// IDEMPOTENCY_KEY_IN_FLIGHT instead of executing in parallel. Closes
	// F-11.5.2.
	existing, claimed, err := m.store.Claim(r.Context(), idemKey, hash, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
		return
	}
	if !claimed {
		// A live record already exists. Branch on its state.
		if existing.Response.StatusCode == 0 {
			// Pending claim — the original retry is still in flight.
			// Concurrent retries (same or different body) are rejected
			// rather than served stale or double-executed. The caller
			// retries when Retry-After elapses and replays from the
			// completed cache. spec: §11.5; F-11.5.2.
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusConflict, "IDEMPOTENCY_KEY_IN_FLIGHT",
				"a request with this idempotency key is currently in flight; retry after the original completes",
				map[string]any{"key": key})
			return
		}
		action, derr := idempotency.DetectReuse(existing, hash, now)
		if derr != nil {
			var reuseErr *idempotency.ReuseError
			if asReuseError(derr, &reuseErr) {
				// §11.5 (Idempotency) Mechanism — the details carry
				// no hash of the stored body, which holds the
				// uploadTokenDigest of the request that created the record.
				writeError(w, reuseErr.Code(), reuseErr.ErrorCode(), reuseErr.Error(), map[string]any{
					"inboundHash": reuseErr.InboundHash,
				})
				return
			}
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", derr.Error(), nil)
			return
		}
		switch action {
		case idempotency.ActionReplay:
			if !m.admitReplay(w, r, idemKey) {
				return
			}
			m.attributeReplay(idemKey, cred, existing.StoredBy)
			replayResponse(w, existing.Response)
			return
		case idempotency.ActionStoreNew:
			// The existing row expired between the Claim's TTL check and
			// here (unlikely race), so re-claim and proceed.
			_, claimed, err = m.store.Claim(r.Context(), idemKey, hash, now)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error(), nil)
				return
			}
			if !claimed {
				writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
					"idempotency: failed to claim slot after observed expiry", nil)
				return
			}
		}
	}

	// We won the claim; execute the inner handler and persist the
	// finalized record. A panic inside the inner handler leaves the
	// pending row in place; the deferred Release tears it down so a
	// retry can re-execute. Closes F-11.5.2 (claim cleanup on panic).
	// spec: §11.5 — install the no-store gate a handler sets when a forward
	// to the coordinating replica is refused (§29.3 Forwarding rules 6 and
	// 7), so maybePersist releases the claim instead of storing the refusal.
	r = r.WithContext(WithGate(r.Context()))
	captured := &captureWriter{header: http.Header{}, w: w}
	finalized := false
	defer func() {
		if !finalized {
			ctx, cancel := m.finalContext(r.Context())
			defer cancel()
			_ = m.store.Release(ctx, idemKey)
		}
	}()
	m.inner.ServeHTTP(captured, r)
	captured.flush(w)
	finalized = true
	ctx, cancel := m.finalContext(r.Context())
	defer cancel()
	m.maybePersist(ctx, idemKey, hash, cred, captured)
}

// DefaultFinalWriteTimeout bounds the final store or release of a record
// after the operation ran, when Options.FinalWriteTimeout is zero.
const DefaultFinalWriteTimeout = 5 * time.Second

// finalContext returns the context of the final store or release of a
// record, bounded by the middleware's final write timeout.
func (m *middleware) finalContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return FinalContext(ctx, m.opts.FinalWriteTimeout)
}

// FinalContext is the context of the final store or release of a record
// after the operation ran: ctx's values without its cancellation, so a
// client that disconnects after the operation ran still leaves a stored
// response or a released claim, bounded by timeout, or by
// DefaultFinalWriteTimeout when timeout is zero. The REST middleware and the
// MCP idempotency hook both run their final write under it.
//
// spec: §11.5 (Idempotency)
func FinalContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		timeout = DefaultFinalWriteTimeout
	}
	return context.WithTimeout(context.WithoutCancel(ctx), timeout)
}

// credential returns the request's credential for the record's attribution.
func (m *middleware) credential(r *http.Request) idempotency.Credential {
	if m.opts.CredentialFromRequest == nil {
		return idempotency.Credential{}
	}
	return m.opts.CredentialFromRequest(r)
}

// attributeReplay records a replay of the record under key whose
// credential differs from the one that stored it.
func (m *middleware) attributeReplay(key idempotency.Key, cred, stored idempotency.Credential) {
	AttributeReplay(m.opts.Metrics, m.logger(), key, cred, stored)
}

// ReplayAttribution counts and logs the replays by another credential for a
// path that stores records outside this middleware, such as the MCP
// idempotency hook. The zero value and a nil pointer count nothing and log
// through log.Default().
type ReplayAttribution struct {
	metrics Metrics
	logger  *log.Logger
}

// NewReplayAttribution returns a ReplayAttribution that counts on metrics
// and logs on logger; a nil logger uses log.Default().
func NewReplayAttribution(metrics Metrics, logger *log.Logger) *ReplayAttribution {
	return &ReplayAttribution{metrics: metrics, logger: logger}
}

// Attribute is AttributeReplay with a's metrics and logger.
//
// spec: §11.5 (Idempotency)
func (a *ReplayAttribution) Attribute(key idempotency.Key, cred, stored idempotency.Credential) {
	var (
		metrics Metrics
		logger  = log.Default()
	)
	if a != nil {
		metrics = a.metrics
		if a.logger != nil {
			logger = a.logger
		}
	}
	AttributeReplay(metrics, logger, key, cred, stored)
}

// AttributeReplay counts a replay of the record under key to a request whose
// credential cred differs from stored, the credential that stored the
// record, on lenny_idempotency_replay_other_credential_total labelled by the
// tenant and the principal source, and logs it at info level with the
// record's route and both credentials. A replay between two credentials that
// both carry neither a jti nor a client is not counted. The REST middleware
// and the MCP idempotency hook both call it; a nil metrics or logger skips
// that half.
//
// spec: §11.5 (Idempotency)
func AttributeReplay(metrics Metrics, logger *log.Logger, key idempotency.Key, cred, stored idempotency.Credential) {
	if !cred.Differs(stored) {
		return
	}
	if metrics != nil {
		metrics.IncIdempotencyReplayOtherCredential(key.TenantID, key.Source)
	}
	if logger != nil {
		logger.Printf("idempotency: INFO replay by another credential tenant=%q source=%q route=%q stored_by_jti=%q stored_by_client=%q jti=%q client=%q",
			key.TenantID, key.Source, key.Route, stored.JTI, stored.Client, cred.JTI, cred.Client)
	}
}

// admitReplay runs the replay admission hook of the request's route and
// reports whether the replay may proceed. A refused replay leaves the record
// in place and is itself never stored.
//
// spec: §11.5 (Idempotency)
func (m *middleware) admitReplay(w http.ResponseWriter, r *http.Request, key idempotency.Key) bool {
	hook := m.opts.Admit[key.Route]
	if hook == nil {
		return true
	}
	return hook(w, r)
}

// maybePersist decides whether to write the captured response to the
// durable cache, applying the §11.5 success-only-replay policy
// and surfacing Put errors via the configured logger + metrics. When
// the response is not replayable (5xx or streamed), the pending row
// inserted by Claim is released so a retry can re-execute against a
// healthy backend instead of seeing IDEMPOTENCY_KEY_IN_FLIGHT.
// spec: §11.5; F-11.5.2, F-11.5.3, F-11.5.4, F-11.5.10, F-11.5.12.
func (m *middleware) maybePersist(ctx context.Context, idemKey idempotency.Key, hash string, cred idempotency.Credential, captured *captureWriter) {
	if credentialNotStored(ctx) {
		m.skipAndRelease(ctx, idemKey, SkipReasonCredential)
		return
	}
	if NotStored(ctx) {
		// spec: §11.5 — a TARGET_NOT_READY refusal that §29.3 Forwarding
		// rule 6 or rule 7 produces is not stored, so a retry with the same
		// key runs the operation again. The pending claim is released as it
		// is for a 5xx.
		m.skipAndRelease(ctx, idemKey, SkipReasonForwardRefused)
		return
	}
	if digestInUseRefusal(captured.status, captured.body.Bytes()) {
		// §11.5 (Idempotency) Mechanism — the digest_in_use refusal is
		// released like a 5xx: a later retry under the key runs again once
		// the session holding the digest has moved on.
		m.skipAndRelease(ctx, idemKey, SkipReasonDigestInUse)
		return
	}
	status := captured.status
	if status == 0 {
		// spec: §11.5 — captured.status==0 means the inner
		// handler returned without calling WriteHeader; the flush path
		// emits 200 OK to the client, so we persist 200 too. Without
		// this normalisation the cache row stores a 0 that gets
		// rewritten to 200 on replay only by accident of replayResponse's
		// fallback. Closes F-11.5.12.
		status = http.StatusOK
	}
	if refusalCanClear(status, captured.body.Bytes()) || jsonRPCToolError(captured.body.Bytes()) {
		// A refusal whose condition can clear is not
		// stored, so a retry after it clears runs the operation.
		m.skipAndRelease(ctx, idemKey, SkipReasonRefusal)
		return
	}
	if captured.streamed {
		// spec: §11.5 — a streamed response (SSE, chunked) is
		// "what the writer happened to flush" at handler exit; replaying
		// a frozen snapshot is wrong for a live stream. Release the
		// pending claim so a retry re-executes, and emit a structured
		// signal for operators who may be wondering why their streaming
		// endpoint never produced a cache row. Closes F-11.5.10.
		if m.opts.Metrics != nil {
			m.opts.Metrics.IncIdempotencyCacheSkipped(idemKey.TenantID, "streamed")
		}
		m.logger().Printf("idempotency: skipping cache write for streamed response tenant=%q key=%q", idemKey.TenantID, idemKey.Value)
		if err := m.store.Release(ctx, idemKey); err != nil {
			m.logger().Printf("idempotency: failed to release pending row after streamed response tenant=%q key=%q err=%q", idemKey.TenantID, idemKey.Value, err.Error())
		}
		return
	}
	if status >= 500 {
		// spec: §11.5 — a transient 5xx must not be replayed
		// for the entire 24-hour TTL; that would block a legitimate
		// retry against a now-healthy backend. The middleware does not
		// cache it, so the next request with the same key re-executes
		// the operation (and, if it succeeds, the cache row is written
		// then). The pending row inserted by Claim is released here so
		// the retry can re-execute instead of seeing
		// IDEMPOTENCY_KEY_IN_FLIGHT. Closes F-11.5.3, F-11.5.2.
		if m.opts.Metrics != nil {
			m.opts.Metrics.IncIdempotencyCacheSkipped(idemKey.TenantID, "server_error")
		}
		m.logger().Printf("idempotency: skipping cache write for 5xx response tenant=%q key=%q status=%d", idemKey.TenantID, idemKey.Value, status)
		if err := m.store.Release(ctx, idemKey); err != nil {
			m.logger().Printf("idempotency: failed to release pending row after 5xx response tenant=%q key=%q err=%q", idemKey.TenantID, idemKey.Value, err.Error())
		}
		return
	}
	fresh := idempotency.Record{
		Key:      idemKey,
		BodyHash: hash,
		StoredBy: cred,
		Response: idempotency.Response{
			StatusCode: status,
			Headers:    cloneHeader(captured.header),
			Body:       captured.body.Bytes(),
		},
		StoredAt: time.Now().UTC(),
	}
	if err := m.store.Put(ctx, fresh); err != nil {
		// spec: §11.5 — the inner handler already executed and
		// the client already got the response, so we cannot fail the
		// HTTP exchange retroactively. A retry with the same key would
		// re-execute the operation (creating a duplicate session /
		// child), so surface the silent-failure case via metric + log
		// for the operator. The pending row inserted by Claim is left
		// in place — a retry within the §11.5 TTL still sees a record
		// (pending), which produces IDEMPOTENCY_KEY_IN_FLIGHT until GC
		// reclaims the row. That is preferable to silently allowing the
		// retry to re-execute. Closes F-11.5.4.
		if m.opts.Metrics != nil {
			m.opts.Metrics.IncIdempotencyCacheWriteFailure(idemKey.TenantID)
		}
		m.logger().Printf("idempotency: cache write failed (operation already executed; retry with same key WILL re-execute) tenant=%q key=%q err=%q", idemKey.TenantID, idemKey.Value, err.Error())
	}
}

// skipAndRelease records a policy skip under reason and releases the
// pending claim so a retry with the same key runs the operation again.
func (m *middleware) skipAndRelease(ctx context.Context, idemKey idempotency.Key, reason string) {
	if m.opts.Metrics != nil {
		m.opts.Metrics.IncIdempotencyCacheSkipped(idemKey.TenantID, reason)
	}
	m.logger().Printf("idempotency: skipping cache write (%s) tenant=%q key=%q", reason, idemKey.TenantID, idemKey.Value)
	if err := m.store.Release(ctx, idemKey); err != nil {
		m.logger().Printf("idempotency: failed to release pending row (%s) tenant=%q key=%q err=%q", reason, idemKey.TenantID, idemKey.Value, err.Error())
	}
}

// asReuseError narrows err to *idempotency.ReuseError without
// importing errors at the package-level.
func asReuseError(err error, out **idempotency.ReuseError) bool {
	if e, ok := err.(*idempotency.ReuseError); ok {
		*out = e
		return true
	}
	type unwrapper interface{ Unwrap() error }
	if u, ok := err.(unwrapper); ok {
		return asReuseError(u.Unwrap(), out)
	}
	return false
}

// captureWriter is an http.ResponseWriter that buffers the response
// so the middleware can both forward to the client and stash a copy
// in the idempotency store. It implements http.Flusher so a handler
// that calls Flush (SSE / chunked transport) signals "this is a
// streaming response" — captureWriter forwards the bytes accumulated so
// far to the live writer and sets `streamed` so maybePersist skips the
// cache write (a frozen snapshot of a live stream is wrong to replay).
// spec: §11.5; F-11.5.10.
type captureWriter struct {
	header   http.Header
	body     bytes.Buffer
	status   int
	wrote    bool
	streamed bool
	// w is the live ResponseWriter the middleware's ServeHTTP holds.
	// captureWriter forwards through it the first time Flush() fires so
	// the streaming handler reaches the client with the bytes it has
	// already produced; the rest of the stream is written by the inner
	// handler directly to the client (subsequent Write/Flush passes are
	// forwarded through w too, never re-buffered).
	w http.ResponseWriter
}

func (c *captureWriter) Header() http.Header { return c.header }

func (c *captureWriter) WriteHeader(status int) {
	if c.wrote {
		return
	}
	c.status = status
	c.wrote = true
}

func (c *captureWriter) Write(p []byte) (int, error) {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	if c.streamed {
		// Once we've switched to streaming, every write goes through to
		// the live writer instead of into the buffer.
		return c.w.Write(p)
	}
	return c.body.Write(p)
}

// Flush forwards everything captured so far to the live writer and
// switches into streaming mode. The first Flush() call is the marker
// that the handler is producing a live stream (SSE, chunked JSON); the
// middleware's maybePersist then skips the cache write because a frozen
// snapshot of a live stream is the wrong thing to replay. spec: §11.5; F-11.5.10.
func (c *captureWriter) Flush() {
	if c.w == nil {
		// No live writer attached (test wiring); silently no-op so the
		// inner handler's Flush() does not panic.
		return
	}
	if !c.streamed {
		// First flush: drain the accumulated buffer to the live writer.
		// Headers + status must land before bytes; flushBuffered handles
		// that idempotently.
		c.flushBuffered(c.w)
		c.streamed = true
		c.body.Reset()
	}
	if f, ok := c.w.(http.Flusher); ok {
		f.Flush()
	}
}

// flushBuffered drains the captured headers + status + body to w
// exactly once. After this call captureWriter's body is empty (the
// caller must Reset if it intends to keep accumulating). spec: §11.5.
func (c *captureWriter) flushBuffered(w http.ResponseWriter) {
	for k, vs := range c.header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	if c.body.Len() > 0 {
		_, _ = w.Write(c.body.Bytes())
	}
}

func (c *captureWriter) flush(w http.ResponseWriter) {
	if c.streamed {
		// Streaming handler already wrote through to w on every Flush;
		// nothing more to forward. The remaining buffer is empty.
		return
	}
	c.flushBuffered(w)
}

// replayResponse mirrors the captured response onto the live writer.
// Multi-valued headers (Set-Cookie, Vary, WWW-Authenticate, …) are
// emitted once per value so the replayed response is byte-for-byte
// equivalent to the original wire response — anything less would
// quietly drop cookies on the second-of-two retries, which §11.5
// explicitly designates as the "same HTTP status and body" surface.
// spec: §11.5; F-11.5.9.
func replayResponse(w http.ResponseWriter, resp idempotency.Response) {
	for k, vs := range resp.Headers {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	if resp.StatusCode == 0 {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(resp.StatusCode)
	}
	_, _ = w.Write(resp.Body)
}

func readBodyLimited(r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	// Content-Length pre-check.
	if r.ContentLength > limit {
		return nil, &bodyTooLargeError{size: r.ContentLength, limit: limit}
	}
	buf := bytes.Buffer{}
	if _, err := io.Copy(&buf, io.LimitReader(r.Body, limit+1)); err != nil {
		return nil, err
	}
	if int64(buf.Len()) > limit {
		return nil, &bodyTooLargeError{size: int64(buf.Len()), limit: limit}
	}
	return buf.Bytes(), nil
}

type bodyTooLargeError struct {
	size  int64
	limit int64
}

func (e *bodyTooLargeError) Error() string {
	return "idempotency middleware: body size " + strconv.FormatInt(e.size, 10) + " exceeds limit " + strconv.FormatInt(e.limit, 10)
}

// cloneHeader copies http.Header into the typed map[string][]string the
// idempotency Record persists. Every value of a multi-valued header is
// preserved so the cached row replays the original wire response. The
// returned value-slice is a fresh slice — mutating the captured writer's
// header after the call cannot retroactively change the stored record.
// spec: §11.5; F-11.5.9.
func cloneHeader(h http.Header) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, vs := range h {
		if len(vs) == 0 {
			continue
		}
		dup := make([]string, len(vs))
		copy(dup, vs)
		out[k] = dup
	}
	return out
}

// writeError emits the §15.1 canonical error envelope. Category and
// retryable are populated through the shared §15.2.1 classifier so
// the middleware's REST surface reports the same values for the same
// code as the rest of the gateway (sessionserver, MCP, etc.).
// spec: §15.1.
func writeError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	cat, retryable := errorclassify.Classify(code)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	body := map[string]any{
		"code":      code,
		"category":  string(cat),
		"message":   message,
		"retryable": retryable,
	}
	if details != nil {
		body["details"] = details
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"error": body})
}

// resolveKey files the request's key under its record scope: the
// principal's tenant, subject, source, and session dimension, the request's
// method, its route and path parameters, and the key. It writes the refusal
// and returns false when the principal is incomplete: a request with no
// tenant reached the middleware outside the auth chain, which is a wiring
// defect (500, reason tenant_required); a request with no subject has no
// owner to file the record under (401 UNAUTHORIZED, reason
// principal_subject_required, the envelope the session surfaces write for a
// create with no subject); and a request whose principal has no source came
// through a verifier path that reports none, which is a wiring defect (500,
// reason principal_source_required). No refusal claims the key, so no record
// is ever filed under an empty tenant, subject, or source.
//
// spec: §11.5 (Idempotency)
func (m *middleware) resolveKey(w http.ResponseWriter, r *http.Request, key string) (idempotency.Key, bool) {
	var scope idempotency.Key
	if m.opts.PrincipalFromRequest != nil {
		scope = m.opts.PrincipalFromRequest(r)
	}
	if scope.TenantID == "" {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
			"idempotency middleware: tenant could not be resolved from request — auth chain must precede idempotency",
			map[string]any{"reason": "tenant_required"})
		return idempotency.Key{}, false
	}
	if scope.Subject == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED",
			"request requires an authenticated principal with a subject",
			map[string]any{"reason": "principal_subject_required"})
		return idempotency.Key{}, false
	}
	if scope.Source == "" {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR",
			"idempotency middleware: the principal carries no source; the verifier that admitted it must report one",
			map[string]any{"reason": "principal_source_required"})
		return idempotency.Key{}, false
	}
	scope.Method = r.Method
	if m.opts.Route != nil {
		scope.Route, scope.PathParams = m.opts.Route(r)
	} else {
		scope.Route = r.URL.Path
	}
	scope.Value = key
	return scope, true
}
