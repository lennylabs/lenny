// SPDX-License-Identifier: MIT

// Package auditstore is the Postgres-backed §11.7 audit hash chain
// over the audit_log table. It makes the per-tenant tamper-evident
// audit trail durable: an in-memory chain is lost on a gateway
// restart, which §11.7 forbids for the audit ledger.
//
// Each Append seals a row with the same hash construction as the
// in-memory pkg/audit chain (ComputeHash / LinkHash) and is
// serialized per tenant by a transaction advisory lock, so two
// concurrent writers cannot fork a tenant's chain (§11.7 item 3).
// Verify loads the persisted rows and walks them with the shared
// pkg/audit verification logic.
//
// The row hash is computed over the §11.7 item 3 canonical
// tuple (id, prev_hash, tenant_id, sequence_number, event_type,
// event_schema_version, payload_canonical_json, created_at). The row id
// is generated at seal time so it can enter the hash, and
// payload_canonical_json holds the RFC 8785 JCS canonical form of the
// payload (audit.CanonicalPayload). On verify the chain is reconstructed
// from the persisted columns and re-canonicalized, so the hash is stable
// across the jsonb normalization the payload column undergoes.
package auditstore

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/audit/auditstore/auditbatch"
	"github.com/lennylabs/lenny/pkg/common/seqname"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
	"github.com/lennylabs/lenny/pkg/storerouter"
)

// ErrNotFound — no audit row at the requested sequence number.
var ErrNotFound = errors.New("auditstore: audit row not found")

// ErrEmptyScope — an erasure primitive was called with an empty tenant
// id (or user id). Empty arguments must never be treated as "delete
// everything" (§12.8).
var ErrEmptyScope = errors.New("auditstore: erasure requires a non-empty tenant_id (and user_id)")

// EventStore is the §12.2 EventStore (audit) role interface. *Store
// satisfies it. Alongside the append/verify primitives it exposes the
// §12.1 mandatory erasure pair so a substitute backend that omits
// either method cannot compile into the gateway binary.
//
// spec: §12.1 — every store role interface MUST expose
// DeleteByUser and DeleteByTenant, enforced at compile time by Go
// interface satisfaction.
type EventStore interface {
	Append(ctx context.Context, tenantID, eventType string, payload json.RawMessage, at time.Time) (audit.Row, error)
	Rows(ctx context.Context, tenantID string) ([]audit.Row, error)
	Verify(ctx context.Context, tenantID string) (audit.VerifyResult, error)
	Get(ctx context.Context, tenantID string, seq uint64) (audit.Row, error)
	DeleteByUser(ctx context.Context, tenantID, userID string) (int, error)
	DeleteByTenant(ctx context.Context, tenantID string) (int, error)
}

// Router is the §12.3 R-03 routing surface this chain depends on: it
// resolves the Postgres pool for a tenant's audit-log writes.
// *storerouter.SingleShardRouter satisfies it. The store never holds a
// raw *pgxpool.Pool, so a future audit-shard split rotates only the
// router implementation and no audit-write call site changes.
//
// spec: §12.3 R-03 — all audit log inserts MUST be routed
// through the StoreRouter interface rather than accessing a Postgres
// pool directly. AllAuditShards is the §25.9 scatter-gather surface the
// OCSF translation and EventBus retranscribe workers iterate so a
// cross-tenant drain visits every audit shard.
type Router interface {
	AuditShard(ctx context.Context, tenantID storerouter.TenantID) (*pgxpool.Pool, error)
	AuditReadShard(ctx context.Context, tenantID storerouter.TenantID) (*pgxpool.Pool, error)
	AllAuditShards(ctx context.Context) ([]storerouter.ShardHandle, error)
}

// Store is the Postgres-backed audit chain. Construct with New.
type Store struct {
	router  Router
	lockCfg LockConfig
	metrics *LockMetrics
	// syncWritePool is the §12.3 dedicated audit sync write pool
	// (audit.syncWritePoolSize, default 4). When set, the synchronous
	// Append / AppendBatch write path uses it instead of the shared
	// request pool so audit writes do not contend with request-serving
	// connections. Reads stay on the router pool. Nil keeps the v1
	// behavior of writing through the router's audit shard. F-12.3.14.
	syncWritePool *pgxpool.Pool
	// batchBuffer is the §12.3 opt-in T2 batching buffer. When
	// set (audit.batchingEnabled: true), non-PII T2 operational audit
	// events ride the batched-insert path instead of a synchronous
	// write. Nil keeps every audit write synchronous. F-12.3.14.
	batchBuffer batchEnqueuer
	// opsEmitter, when set, receives the §16.7 subset of audit events
	// that escalate onto the §25.5 operational event stream as
	// audit-bearing CloudEvents (datacontenttype application/ocsf+json).
	// Nil disables the escalation path entirely. opsPublisherID is the
	// gateway-replica id stamped onto the CloudEvents source. F-25.5.18.
	opsEmitter     opsStreamEmitter
	opsPublisherID string
	// platformResidency, when wired via WithPlatformAuditResidency,
	// activates the §11.7 CMP-058 platform-tenant audit residency gate:
	// a platform-tenant audit write carrying a non-platform
	// target_tenant_id is routed to that tenant's regional
	// platform-Postgres. Nil keeps every write on the §12.3 R-03 router
	// shard (the single-region default). F-11.7.9.
	platformResidency *platformResidencyRouter
	// scatterCfg bounds the §25.9 cross-tenant scatter-gather
	// fan-out (max concurrency, per-shard timeout). The zero value
	// resolves to the storerouter defaults. F-25.9.11.
	scatterCfg storerouter.ScatterConfig
	// receiptVerifier checks the signature of each §12.8
	// RedactionReceipt Verify reads. Nil trusts no receipt, so every
	// redacted row reads broken (fail closed).
	receiptVerifier audit.ReceiptVerifier
}

// batchEnqueuer is the seam the §12.3 batch buffer satisfies. It is an
// interface (not a direct *auditbatch.Buffer) so the auditbatch flush
// callback can close over this Store's AppendBatch without an import
// cycle.
type batchEnqueuer interface {
	Enqueue(it auditbatch.Item)
}

var _ EventStore = (*Store)(nil)

// Option configures a Store at construction time.
type Option func(*Store)

// WithLockConfig overrides the §11.7 lock acquisition SLO / retry
// tunables. An unset Store uses DefaultLockConfig.
func WithLockConfig(cfg LockConfig) Option { return func(s *Store) { s.lockCfg = cfg } }

// WithLockMetrics wires the §11.7 lock-acquisition Prometheus metrics.
// Without it the Store still enforces the timeout and retries but emits
// no samples.
func WithLockMetrics(m *LockMetrics) Option { return func(s *Store) { s.metrics = m } }

// WithSyncWritePool wires the §12.3 dedicated audit sync write
// pool (audit.syncWritePoolSize). The synchronous Append / AppendBatch
// write path uses it so audit writes do not consume request-serving
// connections from the shared pool. F-12.3.14.
func WithSyncWritePool(pool *pgxpool.Pool) Option {
	return func(s *Store) { s.syncWritePool = pool }
}

// WithBatchBuffer wires the §12.3 opt-in T2 batching buffer.
// When set, non-PII T2 operational audit events (the cross_tenant_read
// worker receipts) are enqueued onto the buffer instead of written
// synchronously. F-12.3.14.
func WithBatchBuffer(b batchEnqueuer) Option {
	return func(s *Store) { s.batchBuffer = b }
}

// WithReceiptVerifier wires the verifier of RedactionReceipt signatures
// that Verify applies.
func WithReceiptVerifier(v audit.ReceiptVerifier) Option {
	return func(s *Store) { s.receiptVerifier = v }
}

// SetReceiptVerifier wires the verifier of RedactionReceipt signatures
// after construction, for a composition root that loads the receipt keys
// after it builds the store.
func (s *Store) SetReceiptVerifier(v audit.ReceiptVerifier) { s.receiptVerifier = v }

// SetBatchBuffer wires the §12.3 T2 batch buffer after construction.
// The buffer's flush callback closes over this Store's AppendBatch, so
// it must be created after the Store; this setter completes the cycle.
// F-12.3.14.
func (s *Store) SetBatchBuffer(b batchEnqueuer) { s.batchBuffer = b }

// New returns a Store that routes every audit write through router
// (§12.3 R-03). The router must resolve to a database that has the
// migrations/ schema applied. Lock acquisition uses the §11.7 spec
// defaults unless WithLockConfig overrides them.
func New(router Router, opts ...Option) *Store {
	s := &Store{router: router, lockCfg: DefaultLockConfig()}
	for _, o := range opts {
		o(s)
	}
	return s
}

// shard resolves the audit Postgres pool for tenantID through the
// §12.3 R-03 router. The §12.3 outbox scatter reads and the writeShard
// fallback use it; it always resolves to the audit write pool.
func (s *Store) shard(ctx context.Context, tenantID string) (*pgxpool.Pool, error) {
	return s.router.AuditShard(ctx, storerouter.TenantID(tenantID))
}

// readShard resolves the audit pool for read-heavy queries (Rows, Get,
// Verify). When a read replica is configured it returns the replica so
// the §12.3 audit-read class lands off the primary; otherwise
// it resolves to the same pool as shard. spec: §12.3.
func (s *Store) readShard(ctx context.Context, tenantID string) (*pgxpool.Pool, error) {
	return s.router.AuditReadShard(ctx, storerouter.TenantID(tenantID))
}

// writeShard resolves the pool for the synchronous audit write path.
// It prefers the §12.3 dedicated audit sync write pool when one
// is wired (audit.syncWritePoolSize) so audit writes do not contend
// with request-serving connections, falling back to the router's audit
// shard otherwise. F-12.3.14.
func (s *Store) writeShard(ctx context.Context, tenantID string) (*pgxpool.Pool, error) {
	if s.syncWritePool != nil {
		return s.syncWritePool, nil
	}
	return s.shard(ctx, tenantID)
}

// allShards returns every audit Postgres shard for the §25.9
// cross-tenant scatter-gather worker drains (OCSF translation and
// EventBus retranscribe). v1 returns one shard.
func (s *Store) allShards(ctx context.Context) ([]storerouter.ShardHandle, error) {
	return s.router.AllAuditShards(ctx)
}

const selectList = `sequence_number, event_type, payload, created_at, prev_hash, id::text, event_schema_version, row_hash`

// Append commits an audit event to the tenant's chain and returns the
// sealed row. The append runs under a per-tenant transaction advisory
// lock so the tail read, the prev_hash computation, and the insert
// are atomic with respect to other writers (§11.7 item 3).
//
// Lock acquisition is bounded by the configured statement_timeout. A
// timeout returns AUDIT_CONCURRENCY_TIMEOUT internally and the append is
// retried on the same replica up to MaxRetries with jittered
// exponential backoff; exhausting the budget returns an
// *AuditUnavailableError (HTTP 503 audit_unavailable). A non-lock
// failure is returned immediately without consuming a retry.
// spec: §11.7 item 3.
func (s *Store) Append(ctx context.Context, tenantID, eventType string, payload json.RawMessage, at time.Time) (audit.Row, error) {
	// spec: §11.7 (CMP-058) — a platform-tenant audit write
	// that references a non-platform target tenant via target_tenant_id is
	// residency-routed to the target tenant's regional platform-Postgres,
	// falling back to global when no region is set and failing closed with
	// PLATFORM_AUDIT_REGION_UNRESOLVABLE when the region is unresolvable.
	// Keyed on the payload's target_tenant_id so every current and future
	// platform-tenant event that carries it is routed without per-emit-site
	// changes. The gate is inert unless WithPlatformAuditResidency wired it.
	if s.platformResidency != nil && tenantID == s.platformResidency.platformTenantID {
		if target := targetTenantID(payload); target != "" && target != tenantID {
			return s.appendPlatformTargeted(ctx, eventType, payload, target, at)
		}
	}
	pool, err := s.writeShard(ctx, tenantID)
	if err != nil {
		return audit.Row{}, err
	}
	return s.appendOnPool(ctx, pool, tenantID, eventType, payload, at)
}

// appendOnPool runs the §11.7 item 3 per-tenant lock + seal + insert
// retry loop against an explicit pool. The Append fast path and the
// CMP-058 residency-routed path both call it; only the resolved pool
// differs. spec: §11.7 item 3.
func (s *Store) appendOnPool(ctx context.Context, pool *pgxpool.Pool, tenantID, eventType string, payload json.RawMessage, at time.Time) (audit.Row, error) {
	cfg := s.lockCfg.withDefaults()
	var lastErr error
	for attempt := 0; attempt <= cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			if err := sleepBackoff(ctx, cfg, attempt); err != nil {
				return audit.Row{}, err
			}
		}
		var committed audit.Row
		err := pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
			if err := acquireAuditLock(ctx, tx, tenantID, cfg, s.metrics); err != nil {
				return err
			}
			row, err := sealAndInsert(ctx, tx, tenantID, eventType, payload, at)
			if err != nil {
				return err
			}
			committed = row
			return nil
		})
		if err == nil {
			s.escalateToOpsStream(ctx, committed)
			return committed, nil
		}
		var cte *ConcurrencyTimeoutError
		if !errors.As(err, &cte) {
			return audit.Row{}, err
		}
		lastErr = err
	}
	return audit.Row{}, &AuditUnavailableError{TenantID: tenantID, Attempts: cfg.MaxRetries + 1, Err: lastErr}
}

// Rows returns the tenant's audit rows in sequence order. Each row's Hash
// is its stored row_hash, and a row rewritten in place by a §12.8 step-14
// dead-letter redaction is flagged Redacted, so the verifier compares the
// recomputed hash with the stored one and classifies a receipted
// redaction as a lawful redacted_gdpr discontinuity. The rows and the
// receipts come from one snapshot (Snapshot).
func (s *Store) Rows(ctx context.Context, tenantID string) ([]audit.Row, error) {
	rows, _, err := s.Snapshot(ctx, tenantID)
	return rows, err
}

// Snapshot returns the tenant's audit rows in sequence order, flagged as
// Rows flags them, and the tenant's RedactionReceipts
// keyed by sequence number, both read in one read-only REPEATABLE READ
// transaction. The erasure job commits a row's payload rewrite and its
// receipt together, so a verifier that read them in two transactions could
// see the row before the redaction beside the receipt written after it and
// report a lawful redaction broken. Store.Verify and the audit query API
// verify what one Snapshot returns.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
func (s *Store) Snapshot(ctx context.Context, tenantID string) ([]audit.Row, map[uint64]audit.RedactionReceipt, error) {
	pool, err := s.readShard(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	var (
		out      []audit.Row
		receipts map[uint64]audit.RedactionReceipt
	)
	err = inSnapshot(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var err error
		if out, err = queryRows(ctx, tx, tenantID); err != nil {
			return err
		}
		receipts, err = queryReceipts(ctx, tx, tenantID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	markRedactedRows(out)
	return out, receipts, nil
}

// inSnapshot runs fn in a read-only REPEATABLE READ transaction scoped to
// tenantID, so every statement fn runs reads the same snapshot.
func inSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID string, fn func(pgx.Tx) error) error {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("auditstore: begin snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := pgtenant.SetLocal(ctx, tx, tenantID); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("auditstore: commit snapshot: %w", err)
	}
	return nil
}

// queryRows reads the tenant's audit rows in sequence order inside tx.
func queryRows(ctx context.Context, tx pgx.Tx, tenantID string) ([]audit.Row, error) {
	rows, err := tx.Query(ctx,
		`SELECT `+selectList+` FROM audit_log WHERE tenant_id = $1
		 ORDER BY sequence_number`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []audit.Row
	for rows.Next() {
		r, err := scanRow(rows, tenantID)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Verify walks the tenant's persisted chain and reports its §11.7
// integrity state, using the same verification as the in-memory
// pkg/audit chain. The rows and the §12.8 RedactionReceipts come from one
// Snapshot, so a lawfully redacted row is classified redacted_gdpr rather
// than broken, also while an erasure commits.
func (s *Store) Verify(ctx context.Context, tenantID string) (audit.VerifyResult, error) {
	rows, receipts, err := s.Snapshot(ctx, tenantID)
	if err != nil {
		return audit.VerifyResult{}, err
	}
	return audit.ChainFromRows(tenantID, rows, receipts).WithReceiptVerifier(s.receiptVerifier).Verify(), nil
}

// Get returns the row at seq for the tenant, or ErrNotFound.
func (s *Store) Get(ctx context.Context, tenantID string, seq uint64) (audit.Row, error) {
	pool, err := s.readShard(ctx, tenantID)
	if err != nil {
		return audit.Row{}, err
	}
	var out audit.Row
	err = pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx,
			`SELECT `+selectList+` FROM audit_log
			 WHERE tenant_id = $1 AND sequence_number = $2`, tenantID, int64(seq))
		r, err := scanRow(row, tenantID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		out = r
		return nil
	})
	if err != nil {
		return audit.Row{}, err
	}
	return out, nil
}

// AppendInTx commits an audit event into the tenant's chain on tx and
// returns the sealed row. The caller already owns the transaction —
// pgtenant.InTx must have set app.current_tenant for tenantID. The
// helper acquires the §11.7 per-tenant audit advisory lock, reads the
// chain tail, seals the row with prev_hash + content hash, and INSERTs
// the audit_log row. Callers that need to bind an external write to the
// audit row in one transaction (the §13.3 write-before-issue Token
// Service path that pairs an issued_tokens INSERT with the
// token.exchanged audit INSERT) call AppendInTx from inside their own
// pgtenant.InTx so the audit row and the bound write share one COMMIT.
// spec: §11.7 (per-tenant advisory lock) and §13.3.
func AppendInTx(ctx context.Context, tx pgx.Tx, tenantID, eventType string, payload json.RawMessage, at time.Time) (audit.Row, error) {
	if err := AcquireLockInTx(ctx, tx, tenantID); err != nil {
		return audit.Row{}, err
	}
	return sealAndInsert(ctx, tx, tenantID, eventType, payload, at)
}

// AcquireLockInTx takes the §11.7 per-tenant audit advisory lock on tx,
// the lock half of AppendInTx. The caller owns the transaction, and
// pgtenant.InTx must have set app.current_tenant for tenantID. The lock
// is transaction-scoped (pg_advisory_xact_lock) and releases at COMMIT
// or ROLLBACK.
//
// A caller that must read state under the lock before it appends calls
// AcquireLockInTx first, runs its reads, and then calls AppendInTx. The
// §13.3 write-before-issue path does this: it re-reads the source
// tokens' issued_tokens.revoked_at under the lock (step 1a) before any
// issuance statement runs. Postgres advisory locks are re-entrant within
// one session, so the second acquisition inside AppendInTx returns at
// once. A lock wait that exceeds the §11.7 acquire budget returns a
// *ConcurrencyTimeoutError.
//
// spec: §11.7 item 3, §13.3.
func AcquireLockInTx(ctx context.Context, tx pgx.Tx, tenantID string) error {
	return acquireAuditLock(ctx, tx, tenantID, DefaultLockConfig(), nil)
}

// sealAndInsert reads the chain tail, seals the new row with its
// prev_hash + content hash, and INSERTs the audit_log row. The caller
// must already hold the §11.7 per-tenant advisory lock (acquireAuditLock)
// so the tail read and the prev_hash chaining are serialized against
// other writers.
//
// The sequence_number is drawn by nextval on the dedicated §11.7
// per-tenant Postgres sequence (the §10.2 length-bounded safe-derived
// audit_seq_<40hex> name), not from the dense tail ordinal. The
// sequence's counter is independent of the table rows, so it retains
// per-tenant monotonicity across the §16.4 retention sweep
// (PruneRetention) and §12.8 teardown deletes (DeleteByTenant) that a
// MAX(sequence_number)+1 read cannot survive. Drawing nextval at both
// the empty-table genesis branch and the non-empty tail branch is
// required: assigning the literal 1 at genesis while letting the tail
// branch draw nextval would collide the genesis 1 with a fresh
// sequence's first nextval on the tenant's second event, and would leave
// a post-sweep first write at 1 below the SIEM high-water mark. The
// prev_hash linkage stays the tamper authority (GenesisPrevHash at
// genesis, LinkHash(tail), the tail's stored row_hash, otherwise); a nextval gap with an intact
// prev_hash link is a benign gap, not a broken chain. nextval runs on
// whichever connection the caller's transaction (tx) holds: the
// StoreRouter.AuditShard fast path, the §13.3 write-before-issue
// primary-pool AppendInTx path, and the CMP-058 region-scoped
// PlatformPostgresForRegion pool the platform chain draws
// audit_seq_<platform-40hex> from.
//
// spec: §11.7, §10.2, §13.3.
func sealAndInsert(ctx context.Context, tx pgx.Tx, tenantID, eventType string, payload json.RawMessage, at time.Time) (audit.Row, error) {
	if at.IsZero() {
		at = time.Now()
	}
	// Postgres TIMESTAMPTZ has microsecond resolution; truncate before
	// hashing so the created_at fed into the hash equals the value read
	// back, otherwise the §11.7 verify walk would report a false break on
	// a sub-microsecond timestamp.
	at = at.UTC().Truncate(time.Microsecond)
	tail, hasTail, err := scanTail(ctx, tx, tenantID)
	if err != nil {
		return audit.Row{}, err
	}
	// §11.7 / §10.2: draw the authoritative sequence_number from the
	// dedicated per-tenant Postgres sequence at both the genesis and tail
	// branches. The name is a seqname-derived identifier (literal prefix
	// plus 40-hex digest), injection-safe by construction and bound as a
	// value here because nextval takes a regclass argument.
	var seq int64
	if err := tx.QueryRow(ctx,
		`SELECT nextval($1)`, seqname.AuditSequenceName(tenantID)).Scan(&seq); err != nil {
		return audit.Row{}, fmt.Errorf("auditstore: nextval audit sequence for tenant %s: %w", tenantID, err)
	}
	row := audit.Row{
		ID:                 uuid.NewString(),
		Seq:                uint64(seq),
		TenantID:           tenantID,
		EventType:          eventType,
		EventSchemaVersion: audit.DefaultEventSchemaVersion,
		Payload:            payload,
		Timestamp:          at,
		PrevHash:           audit.GenesisPrevHash,
	}
	if hasTail {
		row.PrevHash = audit.LinkHash(tail)
	}
	row.Hash = audit.ComputeHash(row)
	prevHashBytes, err := hex.DecodeString(row.PrevHash)
	if err != nil {
		return audit.Row{}, fmt.Errorf("auditstore: encode prev_hash: %w", err)
	}
	rowHashBytes, err := hex.DecodeString(row.Hash)
	if err != nil {
		return audit.Row{}, fmt.Errorf("auditstore: encode row_hash: %w", err)
	}
	storedPayload := string(payload)
	if storedPayload == "" {
		storedPayload = "null"
	}
	// payload_canonical_json holds the RFC 8785 JCS canonical form the
	// §11.7 hash input is computed over (audit.CanonicalPayload), so an
	// external verifier reads the exact bytes that were hashed.
	canonical := string(audit.CanonicalPayload(payload))
	// row_hash stores the row's own hash, which no role can UPDATE, so
	// the successor links to it and every verifier compares the recomputed
	// hash with it. The lenny_audit_immutability trigger refuses the INSERT
	// when prev_hash is not the tail's row_hash, when the sequence number is
	// not above the tail's, or when created_at runs more than
	// audit.maxCreatedAtSkewSeconds ahead of the database clock.
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log (
		id, tenant_id, sequence_number, prev_hash, event_type,
		event_schema_version, payload, payload_canonical_json, created_at, row_hash
	) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10)`,
		row.ID, tenantID, int64(row.Seq), prevHashBytes, eventType,
		row.EventSchemaVersion, storedPayload, canonical, at, rowHashBytes); err != nil {
		return audit.Row{}, err
	}
	return row, nil
}

// DeleteByUser satisfies the §12.1 mandatory-erasure primitive. The
// audit ledger performs no user-scoped row deletion, which §12.8
// step 13 sanctions as a no-op: audit_log is an append-only §11.7
// per-tenant hash chain with no authorized mid-chain deletion state,
// and it is keyed only by (tenant_id, sequence_number) with no user_id
// or session_id column, so there is nothing this store can delete keyed
// by user without breaking the chain. gdpr.* rows (erasure receipts)
// are exempt and kept for the full audit period, dead-lettered rows are
// PII-redacted in place by the §12.8 step-14 redaction service rather
// than deleted, and ordinary rows retain their structured actor/subject
// identifiers under the §11.7 tamper-evidence basis and age out under
// audit.retentionDays. This method returns (0, nil) after rejecting an
// empty scope (§12.8).
//
// spec: §12.1; §12.8 step 13 (no
// user-scoped audit deletion); §12.8.
func (s *Store) DeleteByUser(_ context.Context, tenantID, userID string) (int, error) {
	if tenantID == "" || userID == "" {
		return 0, ErrEmptyScope
	}
	return 0, nil
}

// DeleteByTenant satisfies the §12.1 mandatory-erasure primitive. It
// deletes every non-gdpr.% row of the tenant's audit chain for the
// §12.8 Phase-4 tenant teardown and retains the gdpr.* erasure-receipt
// remnant that must outlive the tenant (§12.8); the returned
// count is the rows deleted and excludes the retained receipts.
// audit_log is append-only:
// the lenny_audit_immutability trigger rejects DELETE unless the
// transaction sets lenny.erasure_mode = 'true', and the table-level
// DELETE privilege is held only by the lenny_erasure role, so this
// method must run on a connection that runs as lenny_erasure (the same
// requirement billingstore.DeleteByTenant carries; wiring the
// erasure-role connection into the orchestrator is F-12.2.16). Empty
// tenant id is rejected.
//
// The delete covers PII-redacted dead-lettered rows too. Their
// audit_redaction_receipts rows survive it: the receipt table carries no
// foreign key onto audit_log.id, holds no personal data, and is exempt
// from DeleteByTenant, so the delete neither touches the receipts nor
// fails on them (§12.8 RedactionReceipt schema).
//
// spec: §12.1; §11.7 item 7 (erasure_mode
// escape on the append-only ledger); §12.8 Phase 4 (tenant deletion);
// §12.8 (RedactionReceipt schema).
func (s *Store) DeleteByTenant(ctx context.Context, tenantID string) (int, error) {
	if tenantID == "" {
		return 0, ErrEmptyScope
	}
	pool, err := s.shard(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var deleted int64
	err = pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lenny.erasure_mode = 'true'"); err != nil {
			return err
		}
		// spec: §12.8 / Phase 4 — skip gdpr.* erasure-receipt rows
		// so the tenant teardown retains the compliance receipts that must
		// outlive the tenant (audit_redaction_receipts are separately
		// exempt and reference no audit_log row by key, §12.8). The retained gdpr.*-only remnant is a
		// standalone compliance set exempt from §11.7 chain verification;
		// the continuity check skips any tenant in state='deleting' or
		// state='deleted' (the states the tenant carries from this Phase-4
		// delete through the Phase-6 tombstone) so the teardown raises no
		// false AuditChainGap alert. Reuses the PruneRetention gdpr.%
		// predicate.
		tag, err := tx.Exec(ctx,
			`DELETE FROM audit_log WHERE tenant_id = $1 AND event_type NOT LIKE 'gdpr.%'`,
			tenantID)
		if err != nil {
			return err
		}
		deleted = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return int(deleted), nil
}

// PruneOptions parameterizes a §16.4 audit-retention sweep.
type PruneOptions struct {
	// GeneralCutoff is the §16.4 retention boundary: rows
	// whose event_type does not match the gdpr.* erasure-receipt
	// prefix and whose created_at predates this instant are eligible
	// for deletion. Derived from audit.retentionDays.
	GeneralCutoff time.Time

	// GDPRCutoff is the separate §16.4 / §12.8
	// retention boundary for gdpr.* erasure-receipt rows, which are
	// exempt from the general window and held under the longer
	// audit.gdprRetentionDays floor (>= 2190 days for regulated
	// profiles). A zero value holds every gdpr.* row indefinitely.
	GDPRCutoff time.Time

	// SIEMConfigured reports whether audit.siem.endpoint is set. When
	// true and Force is false, the §16.4 SIEM delivery guard
	// holds any row whose sequence_number exceeds the SIEM forwarder's
	// last acknowledged high-water mark (siem_delivery_state), so a
	// stalled forwarder cannot lose undelivered events to retention.
	SIEMConfigured bool

	// Force bypasses the SIEM delivery guard. The §16.4 operator override path
	// (POST /v1/admin/audit-partitions/{partition}/drop) sets it after
	// an explicit data-loss acknowledgement.
	Force bool
}

// PruneRetention deletes the tenant's audit rows that have aged past
// the §16.4 retention window, below the first row that is not gdpr.* and
// that the sweep keeps, other than the tenant's newest row, which it never
// deletes, and returns the count deleted. created_at is not
// monotonic in sequence_number (a writer stamps it before it waits for the
// advisory lock, and deferred writes keep their original timestamps), so a
// row older than the cutoff that follows a younger row the sweep keeps
// stays until that row ages out: the chain verifiers start their link
// checks at the first row that is not gdpr.* and need every row after it. gdpr.*
// erasure-receipt rows are held under the separate opts.GDPRCutoff
// window (§16.4); every other row is eligible once it predates
// opts.GeneralCutoff. When opts.SIEMConfigured is true and opts.Force is
// false, the SIEM delivery guard withholds any row whose
// sequence_number is above the forwarder's last acknowledged high-water
// mark in siem_delivery_state, so a stalled SIEM forwarder never loses
// an undelivered event to retention (§16.4).
//
// The DELETE runs under SET LOCAL lenny.erasure_mode = 'true' so the
// lenny_audit_immutability trigger admits it, exactly as DeleteByTenant
// does; the connection must run as the lenny_erasure role. An empty
// tenant id is rejected so a misconfigured sweep cannot drop another
// tenant's chain.
//
// A PII-redacted dead-lettered row ages out like any other row. Its
// RedactionReceipt is retained under audit.gdprRetentionDays and outlives
// the row: audit_redaction_receipts carries no foreign key onto
// audit_log.id, so the delete leaves the receipt and its signature intact
// and never fails with a foreign-key violation (§12.8 RedactionReceipt
// schema).
//
// spec: §16.4 (Logging), §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
func (s *Store) PruneRetention(ctx context.Context, tenantID string, opts PruneOptions) (int, error) {
	if tenantID == "" {
		return 0, ErrEmptyScope
	}
	if opts.GeneralCutoff.IsZero() {
		return 0, fmt.Errorf("auditstore: PruneRetention requires a non-zero GeneralCutoff")
	}
	pool, err := s.shard(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var deleted int64
	err = pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lenny.erasure_mode = 'true'"); err != nil {
			return err
		}
		// gdpr.* rows are exempt from the general window and only drop
		// once they clear the longer GDPRCutoff. A zero GDPRCutoff means
		// "hold all gdpr.* rows", so the gdpr branch matches nothing.
		// The SIEM guard, when active, caps the highest deletable
		// sequence at the forwarder's acknowledged high-water mark
		// (0 when the forwarder has acked nothing, holding everything).
		// The prefix clause deletes only below the first row that is not
		// gdpr.* and that this sweep keeps, so the sweep never removes a
		// row between two rows it keeps. The last clause never removes
		// the row with the highest sequence number, of any age, so the
		// tail an append read under the advisory lock is still there at
		// its INSERT, and the lenny_audit_immutability trigger, which
		// compares the append's prev_hash with the tail's row_hash,
		// refuses no legitimate append.
		tag, err := tx.Exec(
			ctx, `
			DELETE FROM audit_log
			WHERE tenant_id = $1
			  AND (
			        (event_type NOT LIKE 'gdpr.%' AND created_at < $2)
			     OR (event_type LIKE 'gdpr.%' AND $3::timestamptz IS NOT NULL AND created_at < $3)
			      )
			  AND (
			        $4
			     OR sequence_number <= COALESCE(
			          (SELECT last_acked_sequence FROM siem_delivery_state WHERE tenant_id = $1), 0)
			      )
			  AND sequence_number < COALESCE((
			        SELECT min(k.sequence_number) FROM audit_log k
			        WHERE k.tenant_id = $1 AND k.event_type NOT LIKE 'gdpr.%'
			          AND NOT (k.created_at < $2 AND (
			                $4
			             OR k.sequence_number <= COALESCE(
			                  (SELECT last_acked_sequence FROM siem_delivery_state WHERE tenant_id = $1), 0)))
			      ), 9223372036854775807)
			  AND sequence_number < (
			        SELECT max(t.sequence_number) FROM audit_log t WHERE t.tenant_id = $1)`,
			tenantID,
			opts.GeneralCutoff.UTC(),
			nullableTime(opts.GDPRCutoff),
			opts.Force || !opts.SIEMConfigured,
		)
		if err != nil {
			return err
		}
		deleted = tag.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return int(deleted), nil
}

// nullableTime renders a zero time as a SQL NULL so the gdpr.* branch
// of PruneRetention matches no rows when no GDPR cutoff is supplied.
func nullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// RetentionWindow summarizes the non-gdpr.* audit rows a §16.4
// force-drop would delete for a tenant up to cutoff. It populates the
// §16.7 audit.partition_drop_forced event payload (oldest/newest event
// timestamps, the lost-row count, and the SIEM high-water mark at drop
// time).
type RetentionWindow struct {
	OldestEvent     time.Time
	NewestEvent     time.Time
	Count           int
	SIEMHighWater   uint64
	SIEMStateExists bool
}

// RetentionWindowStats summarizes the tenant rows older than cutoff that a
// forced drop deletes (excluding gdpr.* erasure receipts, which are held
// under the separate gdprRetentionDays floor, and the rows at or after the
// first row that is not gdpr.* and is younger than cutoff, and the
// tenant's newest row, which PruneRetention keeps) and reads the tenant's SIEM delivery
// high-water mark, so the §16.4 force-drop override can record the
// §16.7 audit.partition_drop_forced payload before it deletes the rows.
//
// spec: §16.4; §16.7
// (audit.partition_drop_forced payload).
func (s *Store) RetentionWindowStats(ctx context.Context, tenantID string, cutoff time.Time) (RetentionWindow, error) {
	if tenantID == "" {
		return RetentionWindow{}, ErrEmptyScope
	}
	pool, err := s.shard(ctx, tenantID)
	if err != nil {
		return RetentionWindow{}, err
	}
	var (
		win    RetentionWindow
		oldest *time.Time
		newest *time.Time
		count  int64
	)
	err = pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT MIN(created_at), MAX(created_at), COUNT(*)
			FROM audit_log
			WHERE tenant_id = $1 AND event_type NOT LIKE 'gdpr.%' AND created_at < $2
			  AND sequence_number < COALESCE((
			        SELECT min(k.sequence_number) FROM audit_log k
			        WHERE k.tenant_id = $1 AND k.event_type NOT LIKE 'gdpr.%' AND k.created_at >= $2
			      ), 9223372036854775807)
			  AND sequence_number < (
			        SELECT max(t.sequence_number) FROM audit_log t WHERE t.tenant_id = $1)`,
			tenantID, cutoff.UTC()).Scan(&oldest, &newest, &count); err != nil {
			return err
		}
		var hw int64
		err := tx.QueryRow(ctx,
			`SELECT last_acked_sequence FROM siem_delivery_state WHERE tenant_id = $1`,
			tenantID).Scan(&hw)
		switch {
		case err == nil:
			win.SIEMHighWater = uint64(hw)
			win.SIEMStateExists = true
		case errors.Is(err, pgx.ErrNoRows):
			// No SIEM checkpoint row: the forwarder has acked nothing.
		default:
			return err
		}
		return nil
	})
	if err != nil {
		return RetentionWindow{}, err
	}
	if oldest != nil {
		win.OldestEvent = oldest.UTC()
	}
	if newest != nil {
		win.NewestEvent = newest.UTC()
	}
	win.Count = int(count)
	return win, nil
}

// SIEMHeldCount reports how many of a tenant's non-gdpr.* audit rows
// have aged past cutoff yet are withheld from the §16.4 retention drop
// by the SIEM delivery guard, because their sequence_number is above the
// forwarder's last acknowledged high-water mark in siem_delivery_state.
// A non-zero result is the "partition drop blocked by SIEM lag"
// condition the §16.4 / §16.5 AuditPartitionDropBlocked alert
// describes: events past their retention TTL that the GC must hold
// because the forwarder has not consumed them. gdpr.* rows are excluded
// (they are held under the separate gdprRetentionDays floor, not the
// SIEM guard), and a tenant with no siem_delivery_state row has an
// implicit high-water mark of 0, so every past-TTL row is held. A row at
// or after the first non-gdpr.* row younger than cutoff is held by the
// prefix rule of PruneRetention rather than by the guard, even when the
// guard is bypassed, and is not counted.
//
// spec: §16.4; §16.5 (AuditPartitionDropBlocked).
func (s *Store) SIEMHeldCount(ctx context.Context, tenantID string, cutoff time.Time) (int, error) {
	if tenantID == "" {
		return 0, ErrEmptyScope
	}
	if cutoff.IsZero() {
		return 0, fmt.Errorf("auditstore: SIEMHeldCount requires a non-zero cutoff")
	}
	pool, err := s.shard(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var held int64
	err = pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM audit_log
			WHERE tenant_id = $1
			  AND event_type NOT LIKE 'gdpr.%'
			  AND created_at < $2
			  AND sequence_number > COALESCE(
			        (SELECT last_acked_sequence FROM siem_delivery_state WHERE tenant_id = $1), 0)
			  AND sequence_number < COALESCE((
			        SELECT min(k.sequence_number) FROM audit_log k
			        WHERE k.tenant_id = $1 AND k.event_type NOT LIKE 'gdpr.%' AND k.created_at >= $2
			      ), 9223372036854775807)`,
			tenantID, cutoff.UTC()).Scan(&held)
	})
	if err != nil {
		return 0, err
	}
	return int(held), nil
}

// RetentionHeldCount reports how many of a tenant's audit rows that are
// not gdpr.* and are older than cutoff by more than a margin remain, other
// than the tenant's newest row, which PruneRetention keeps whatever its age.
// The margin is the skew the lenny_audit_immutability trigger allows, read
// from the database, plus the store's advisory lock acquire budget
// (LockConfig.AcquireBudget): a created_at out of order by less, as
// concurrent writers that stamp created_at before the lock wait produce, is
// not a hold the alert exists for, and a larger skew widens the margin. Called after a
// sweep at cutoff, it counts the rows the sweep held: rows the prefix rule
// keeps after a younger row that is not gdpr.*, which a created_at within
// audit.maxCreatedAtSkewSeconds ahead of the clock or a created_at out of
// order can be, and rows the SIEM delivery guard keeps. Its value is the
// lenny_audit_retention_held_rows gauge, which the AuditRetentionHeld alert
// reads.
//
// spec: §16.4 (Logging), §16.1 (Metrics)
func (s *Store) RetentionHeldCount(ctx context.Context, tenantID string, cutoff time.Time) (int, error) {
	if tenantID == "" {
		return 0, ErrEmptyScope
	}
	if cutoff.IsZero() {
		return 0, fmt.Errorf("auditstore: RetentionHeldCount requires a non-zero cutoff")
	}
	pool, err := s.shard(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	var held int64
	err = pgtenant.InTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM audit_log
			WHERE tenant_id = $1
			  AND event_type NOT LIKE 'gdpr.%'
			  AND created_at < $2::timestamptz
			        - COALESCE(public.lenny_audit_max_created_at_skew_seconds(), 0) * interval '1 second'
			        - $3::bigint * interval '1 millisecond'
			  AND sequence_number < (
			        SELECT max(t.sequence_number) FROM audit_log t WHERE t.tenant_id = $1)`,
			tenantID, cutoff.UTC(), s.lockCfg.AcquireBudget().Milliseconds()).Scan(&held)
	})
	if err != nil {
		return 0, err
	}
	return int(held), nil
}

// scanTail reads the highest-sequence row for the tenant. hasTail is
// false when the chain is empty. The tail's Hash is its stored row_hash,
// which a redaction leaves unchanged, so the row appended after it links to
// the tail's pre-redaction hash without reading the tail's receipt, and the
// lenny_audit_immutability trigger, which compares prev_hash with the same
// row_hash, admits it.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
func scanTail(ctx context.Context, tx pgx.Tx, tenantID string) (audit.Row, bool, error) {
	row := tx.QueryRow(ctx,
		`SELECT `+selectList+` FROM audit_log WHERE tenant_id = $1
		 ORDER BY sequence_number DESC LIMIT 1`, tenantID)
	r, err := scanRow(row, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return audit.Row{}, false, nil
	}
	if err != nil {
		return audit.Row{}, false, err
	}
	return r, true, nil
}

// scanRow reads one row in selectList order. Its Hash is the stored
// row_hash, the hash the INSERT wrote, rather than a hash recomputed from
// the columns: the verifiers recompute the content hash themselves and
// compare it with Hash, and a successor links to Hash.
func scanRow(row pgx.Row, tenantID string) (audit.Row, error) {
	var (
		r        audit.Row
		seq      int64
		payload  []byte
		prevHash []byte
		rowHash  []byte
	)
	if err := row.Scan(&seq, &r.EventType, &payload, &r.Timestamp, &prevHash, &r.ID, &r.EventSchemaVersion, &rowHash); err != nil {
		return audit.Row{}, err
	}
	r.Seq = uint64(seq)
	r.TenantID = tenantID
	r.Payload = json.RawMessage(payload)
	r.Timestamp = r.Timestamp.UTC()
	r.PrevHash = hex.EncodeToString(prevHash)
	r.Hash = hex.EncodeToString(rowHash)
	return r, nil
}
