// SPDX-License-Identifier: MIT

package integrity

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lennylabs/lenny/pkg/audit"
)

// ChainContinuityResult is the §11.7 startup chain-continuity check
// outcome for one tenant. The gateway runs CheckChainContinuity at
// startup and the periodic background integrity check reuses it; a
// broken chain triggers the §16.5 critical alert path.
type ChainContinuityResult struct {
	// TenantID is the tenant whose chain was walked.
	TenantID string

	// Rows is the number of audit rows in the tenant chain.
	Rows int

	// Result is the verifier's §11.7 chain state.
	Result audit.VerifyResult

	// gap boundary fields populated by the windowed startup check when
	// Result is ChainBroken (§12.3 WARN message inputs).
	gapLowSeq  uint64
	gapHighSeq uint64
	gapStart   time.Time
	gapEnd     time.Time
}

// Broken reports whether the tenant's chain verified as broken — the
// §11.7 ChainBroken state that fires the §16.5 AuditChainGap alert.
func (r ChainContinuityResult) Broken() bool {
	return r.Result.Integrity == audit.ChainBroken
}

// GapLowSeq and GapHighSeq bound the detected gap (the last intact
// sequence number and the first sequence number past the break); the
// timestamps bracket the approximate range of the missing entries.
// They are populated only on a broken windowed check and feed the
// §12.3 WARN message. spec: §12.3. F-12.3.9.
func (r ChainContinuityResult) GapLowSeq() uint64   { return r.gapLowSeq }
func (r ChainContinuityResult) GapHighSeq() uint64  { return r.gapHighSeq }
func (r ChainContinuityResult) GapStart() time.Time { return r.gapStart }
func (r ChainContinuityResult) GapEnd() time.Time   { return r.gapEnd }

// CheckChainContinuity walks every tenant's audit hash chain on a live
// Postgres connection and reports each chain's §11.7 integrity state.
// It is the startup chain-continuity check: a gateway runs it before
// accepting traffic, and the periodic background integrity check runs
// the same walk on a timer.
//
// The walk reconstructs each tenant chain by reading rows ordered by
// sequence_number — the §11.7 authoritative total order — and recomputes
// the hash links with the shared pkg/audit verification logic. A
// broken chain does not abort the check; every tenant is walked so the
// caller sees the full picture.
//
// auditDB is the ledger instance holding audit_log (the separate §12.3
// billing/audit Postgres when configured, otherwise the primary); ctrlDB
// is the control-plane Postgres where the tenants.state column is
// authoritative. When no separate billing/audit instance is configured
// auditDB and ctrlDB are the same pool. spec: §12.3.
func CheckChainContinuity(ctx context.Context, auditDB, ctrlDB Querier) ([]ChainContinuityResult, error) {
	tenants, err := auditTenants(ctx, auditDB, ctrlDB)
	if err != nil {
		return nil, err
	}
	out := make([]ChainContinuityResult, 0, len(tenants))
	for _, tenantID := range tenants {
		rows, err := loadChainRows(ctx, auditDB, tenantID)
		if err != nil {
			return nil, err
		}
		res := audit.ChainFromRows(tenantID, rows, nil).Verify()
		out = append(out, ChainContinuityResult{
			TenantID: tenantID,
			Rows:     len(rows),
			Result:   res,
		})
	}
	return out, nil
}

// CheckChainContinuityRecent runs the §12.3 startup chain-
// continuity check over the most recent lastN entries of every tenant's
// audit chain. lastN is the audit.startupChainCheckEntries bound
// (default 1000 at the call site); lastN <= 0 walks each chain in full
// and is equivalent to CheckChainContinuity.
//
// The genesis sentinel is asserted only when the window reaches the
// chain head (sequence_number 1); a partial window is verified by its
// prev_hash links alone. The durable store allocates sequence_number by
// nextval (§11.7), so a rolled-back transaction consumes a value without
// committing a row and leaves a benign interior sequence-number gap. The
// prev_hash linkage is therefore the authoritative tamper signal: an
// intact-link sequence-number gap is detected but not broken, and only a
// non-linking prev_hash (a committed-row tamper or removal) is reported
// as a broken chain with the boundary sequence numbers and timestamp
// range the §12.3 WARN message needs.
//
// auditDB is the ledger instance holding audit_log; ctrlDB is the
// control-plane Postgres where the tenants.state deletion skip-set is
// authoritative (see auditTenants). When no separate billing/audit
// instance is configured auditDB and ctrlDB are the same pool. spec:
// §12.3.
func CheckChainContinuityRecent(ctx context.Context, auditDB, ctrlDB Querier, lastN int) ([]ChainContinuityResult, error) {
	tenants, err := auditTenants(ctx, auditDB, ctrlDB)
	if err != nil {
		return nil, err
	}
	out := make([]ChainContinuityResult, 0, len(tenants))
	for _, tenantID := range tenants {
		rows, start, err := loadRecentChainRows(ctx, auditDB, tenantID, lastN)
		if err != nil {
			return nil, err
		}
		receipts, err := windowReceipts(ctx, auditDB, tenantID, rows)
		if err != nil {
			return nil, err
		}
		res, gap := verifyChainWindow(tenantID, rows, start, receipts)
		out = append(out, ChainContinuityResult{
			TenantID:   tenantID,
			Rows:       len(rows),
			Result:     res,
			gapLowSeq:  gap.lowSeq,
			gapHighSeq: gap.highSeq,
			gapStart:   gap.start,
			gapEnd:     gap.end,
		})
	}
	return out, nil
}

// chainGap brackets a detected break for the §12.3 WARN message.
type chainGap struct {
	lowSeq  uint64
	highSeq uint64
	start   time.Time
	end     time.Time
}

// verifyChainWindow walks a sequence-ordered window of a tenant's chain
// and reports its §11.7 integrity state. Each row's content is checked
// against its stored row_hash first (rowContentBroken), with receipts
// the tenant's RedactionReceipts. start is the sequence number of
// the tenant's first row that is not a gdpr.* row, read with the window,
// or 0 when the tenant has none: the link checks start there. A row of the
// window before start is a gdpr.* row, one the retention sweep kept or one
// that leads the chain, and is not link-checked; the start row carries the genesis sentinel only when it
// is sequence number 1; every later row of the window must link to the
// row before it in the window. A window that begins after start is
// verified by its prev_hash links alone. The returned chainGap is
// populated on a break.
//
// A nextval rollback leaves a sequence gap whose successor still links to
// the committed tail, and so does a crash-dropped buffered T2 batch; the
// walk records neither as a break, and only a non-linking prev_hash returns
// ChainBroken. The retention sweep deletes only below start, so a row after
// start that does not link marks a removed or rewritten row.
//
// spec: §11.7 (Audit Logging), §12.3 (Postgres HA Requirements), §16.4 (Logging)
func verifyChainWindow(tenantID string, rows []audit.Row, start uint64, receipts map[uint64]audit.RedactionReceipt) (audit.VerifyResult, chainGap) {
	for i, cur := range rows {
		if rowContentBroken(cur, receipts) {
			return audit.VerifyResult{
				Integrity: audit.ChainBroken,
				BreakSeq:  cur.Seq,
				Detail:    fmt.Sprintf("row %d content does not match its stored row_hash and no receipt explains it", cur.Seq),
			}, chainGap{}
		}
		switch {
		case start == 0 || cur.Seq < start:
			// A kept gdpr.* row before the start is checked alone.
		case cur.Seq == start:
			if cur.Seq == 1 && cur.PrevHash != audit.GenesisPrevHash {
				return audit.VerifyResult{
					Integrity: audit.ChainBroken,
					BreakSeq:  cur.Seq,
					Detail:    fmt.Sprintf("genesis row %d prev_hash is not the sentinel", cur.Seq),
				}, chainGap{}
			}
		case i == 0:
			// The window begins after the start; the row before it is
			// outside the window.
		default:
			prev := rows[i-1]
			// The prev_hash link is the authoritative tamper signal, so
			// it is evaluated before a sequence-number gap is considered.
			// A non-linking prev_hash is a broken chain whether or not the
			// sequence numbers are contiguous; a linking one across a gap
			// is a benign nextval rollback, detected but not broken.
			if cur.PrevHash != audit.LinkHash(prev) {
				detail := fmt.Sprintf("row %d prev_hash does not link to row %d", cur.Seq, prev.Seq)
				if cur.Seq != prev.Seq+1 {
					detail = fmt.Sprintf("prev_hash does not link across sequence gap between %d and %d", prev.Seq, cur.Seq)
				}
				return audit.VerifyResult{
					Integrity: audit.ChainBroken,
					BreakSeq:  cur.Seq,
					Detail:    detail,
				}, chainGap{lowSeq: prev.Seq, highSeq: cur.Seq, start: prev.Timestamp, end: cur.Timestamp}
			}
		}
	}
	return audit.VerifyResult{Integrity: audit.ChainVerified}, chainGap{}
}

// linkCheckStartSeq returns the sequence number of the first row of a
// whole, sequence-ordered chain that is not a gdpr.* row, or 0 when every
// row is a gdpr.* row.
func linkCheckStartSeq(rows []audit.Row) uint64 {
	if i := audit.LinkCheckStart(rows); i < len(rows) {
		return rows[i].Seq
	}
	return 0
}

// FirstBroken returns the first broken-chain result, or nil when every
// chain verified. The gateway startup path uses it to decide whether
// to fire the §16.5 AuditChainGap alert.
func FirstBroken(results []ChainContinuityResult) *ChainContinuityResult {
	for i := range results {
		if results[i].Broken() {
			return &results[i]
		}
	}
	return nil
}

// auditTenants returns the distinct tenant ids with at least one
// audit_log row, sorted, excluding any tenant undergoing or past §12.8
// deletion. auditDB is the ledger instance (the separate §12.3
// billing/audit Postgres when configured, otherwise the primary);
// ctrlDB is the control-plane Postgres where the tenants.state column
// is authoritative. §12.3 routes audit_log to the separate instance
// while tenants state stays on the primary, so the deletion skip-set
// MUST be read from ctrlDB. A join on the ledger connection would read
// an unpopulated tenants table and exclude nothing. When no separate
// instance is configured auditDB and ctrlDB are the same pool.
// spec: §12.3, §12.8 (post-teardown
// remnant exempt from chain verification).
func auditTenants(ctx context.Context, auditDB, ctrlDB Querier) ([]string, error) {
	// Skip-set: tenants in state='deleting' (Phases 4, 4a, and 5 per
	// stateForPhase) or state='deleted' (the Phase-6 tombstone). After
	// Phase-4 DeleteByTenant skips the gdpr.* rows (§12.8), such a tenant
	// carries a gdpr.*-only remnant whose chain is deliberately
	// discontinuous; verifying it would report ChainBroken and fire a
	// false §16.5 AuditChainGap alert. Excluding both states covers the
	// whole Phase-4-through-Phase-6 teardown window and a deletion that
	// stalls mid-teardown. A tenant_id with no tenants row (the 'platform'
	// pseudo-tenant chain) is never in the skip-set, so live chains are
	// still walked.
	skip, err := tenantsInDeletion(ctx, ctrlDB)
	if err != nil {
		return nil, err
	}
	rows, err := auditDB.Query(ctx, `SELECT DISTINCT tenant_id FROM audit_log`)
	if err != nil {
		return nil, fmt.Errorf("integrity: query audit tenants: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("integrity: scan audit tenant: %w", err)
		}
		if _, deleting := skip[t]; deleting {
			continue
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("integrity: iterate audit tenants: %w", err)
	}
	sort.Strings(out)
	return out, nil
}

// tenantsInDeletion reads the §12.8 deletion skip-set from the
// control-plane pool: tenants in state='deleting' or state='deleted'.
// Their audit chains carry a deliberately discontinuous gdpr.*-only
// remnant after Phase-4 DeleteByTenant and are excluded from continuity
// verification so the teardown raises no false §16.5 AuditChainGap alert.
// spec: §12.8 (post-teardown remnant exempt), §11.7 (chain integrity).
func tenantsInDeletion(ctx context.Context, ctrlDB Querier) (map[string]struct{}, error) {
	rows, err := ctrlDB.Query(ctx, `SELECT id FROM tenants WHERE state IN ('deleting', 'deleted')`)
	if err != nil {
		return nil, fmt.Errorf("integrity: query tenants in deletion: %w", err)
	}
	defer rows.Close()
	skip := map[string]struct{}{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("integrity: scan tenant in deletion: %w", err)
		}
		skip[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("integrity: iterate tenants in deletion: %w", err)
	}
	return skip, nil
}

// loadChainRows reads a tenant's audit rows in sequence order, each with
// its stored row_hash as its Hash.
func loadChainRows(ctx context.Context, db Querier, tenantID string) ([]audit.Row, error) {
	rows, err := db.Query(ctx, `
		SELECT sequence_number, event_type, payload, created_at, prev_hash, id::text, event_schema_version, row_hash
		FROM audit_log
		WHERE tenant_id = $1
		ORDER BY sequence_number`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("integrity: query chain rows for %q: %w", tenantID, err)
	}
	out, err := scanChainRows(rows, tenantID)
	if err != nil {
		return nil, err
	}
	markRedactedRows(out)
	return out, nil
}

// loadRecentChainRows reads the most recent lastN rows of a tenant's
// chain (the §12.3 audit.startupChainCheckEntries window) in ascending
// sequence order, and the sequence number of the tenant's first row that
// is not a gdpr.* row, where the link checks start, or 0 when there is
// none. The start is read in the statement that reads the window, so a
// retention sweep between two reads cannot move it past rows the window
// still holds. lastN <= 0 loads the chain in full.
//
// spec: §12.3 (Postgres HA Requirements), §11.7 (Audit Logging)
func loadRecentChainRows(ctx context.Context, db Querier, tenantID string, lastN int) ([]audit.Row, uint64, error) {
	if lastN <= 0 {
		rows, err := loadChainRows(ctx, db, tenantID)
		if err != nil {
			return nil, 0, err
		}
		return rows, linkCheckStartSeq(rows), nil
	}
	rows, err := db.Query(ctx, `
		SELECT sequence_number, event_type, payload, created_at, prev_hash, id::text, event_schema_version, row_hash,
		       COALESCE((SELECT min(s.sequence_number) FROM audit_log s
		                 WHERE s.tenant_id = $1 AND s.event_type NOT LIKE 'gdpr.%'), 0) AS start_seq
		FROM (
			SELECT sequence_number, event_type, payload, created_at, prev_hash, id, event_schema_version, row_hash
			FROM audit_log
			WHERE tenant_id = $1
			ORDER BY sequence_number DESC
			LIMIT $2
		) recent
		ORDER BY sequence_number ASC`, tenantID, lastN)
	if err != nil {
		return nil, 0, fmt.Errorf("integrity: query recent chain rows for %q: %w", tenantID, err)
	}
	out, start, err := scanChainRowsWithStart(rows, tenantID)
	if err != nil {
		return nil, 0, err
	}
	markRedactedRows(out)
	return out, start, nil
}

// markRedactedRows flags each row whose payload carries the redaction
// marker as Redacted. A row's Hash is its stored row_hash, which a redaction
// leaves unchanged, so the link walk follows a receipted redaction, including
// one of a tenant's newest row, without reading the receipts.
func markRedactedRows(rows []audit.Row) {
	for i := range rows {
		if audit.IsRedactedPayload(rows[i].Payload) {
			rows[i].Redacted = true
		}
	}
}

// windowReceipts reads the original_hash and new_hash of the tenant's
// RedactionReceipts, keyed by sequence number, when a row of the window
// needs one: a row that carries the redaction marker, or whose content hash
// recomputed from its columns differs from its stored row_hash. A window
// with no such row costs no receipt read.
func windowReceipts(ctx context.Context, db Querier, tenantID string, rows []audit.Row) (map[uint64]audit.RedactionReceipt, error) {
	needed := false
	for _, r := range rows {
		if r.Redacted || audit.ComputeHash(r) != r.Hash {
			needed = true
			break
		}
	}
	if !needed {
		return nil, nil
	}
	res, err := db.Query(ctx, `
		SELECT sequence_number, original_hash, new_hash FROM audit_redaction_receipts
		WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("integrity: query redaction receipts for %q: %w", tenantID, err)
	}
	defer res.Close()
	out := map[uint64]audit.RedactionReceipt{}
	for res.Next() {
		var (
			seq       int64
			orig, nwh []byte
		)
		if err := res.Scan(&seq, &orig, &nwh); err != nil {
			return nil, fmt.Errorf("integrity: scan redaction receipt: %w", err)
		}
		out[uint64(seq)] = audit.RedactionReceipt{
			RedactedSeq:  uint64(seq),
			OriginalHash: hex.EncodeToString(orig),
			NewHash:      hex.EncodeToString(nwh),
		}
	}
	if err := res.Err(); err != nil {
		return nil, fmt.Errorf("integrity: iterate redaction receipts for %q: %w", tenantID, err)
	}
	return out, nil
}

// rowContentBroken reports whether a row's content does not match its
// stored row_hash and no redaction explains it: a row whose recomputed hash
// differs from row_hash, or that carries the redaction marker, must carry
// the marker and a receipt whose original_hash is the row_hash and whose
// new_hash is the recomputed hash. verifyChainWindow applies it to every row
// of the window, a gdpr.* row before the start of the link checks included.
// The receipt's signature, and a receipt of an unmarked row whose content
// matches its row_hash, are the receipt scan's checks
// (CheckRedactionReceipts).
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
func rowContentBroken(r audit.Row, receipts map[uint64]audit.RedactionReceipt) bool {
	content := audit.ComputeHash(r)
	if content == r.Hash && !r.Redacted {
		return false
	}
	rcpt, ok := receipts[r.Seq]
	explained := r.Redacted && ok && rcpt.OriginalHash == r.Hash && rcpt.NewHash == content
	return !explained
}

// scanChainRows scans a sequence-ordered audit_log result set into
// audit.Row values, each with its stored row_hash as its Hash. It closes
// rows before returning.
func scanChainRows(rows pgx.Rows, tenantID string) ([]audit.Row, error) {
	out, _, err := scanRows(rows, tenantID, false)
	return out, err
}

// scanChainRowsWithStart scans a result set whose rows carry, after the
// chain columns, the start_seq column of loadRecentChainRows, and returns
// the rows and that start.
func scanChainRowsWithStart(rows pgx.Rows, tenantID string) ([]audit.Row, uint64, error) {
	return scanRows(rows, tenantID, true)
}

func scanRows(rows pgx.Rows, tenantID string, withStart bool) ([]audit.Row, uint64, error) {
	defer rows.Close()
	var (
		out   []audit.Row
		start int64
	)
	for rows.Next() {
		var (
			seq      int64
			r        audit.Row
			payload  []byte
			prevHash []byte
			rowHash  []byte
			created  time.Time
		)
		dest := []any{&seq, &r.EventType, &payload, &created, &prevHash, &r.ID, &r.EventSchemaVersion, &rowHash}
		if withStart {
			dest = append(dest, &start)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, 0, fmt.Errorf("integrity: scan chain row: %w", err)
		}
		r.Seq = uint64(seq)
		r.TenantID = tenantID
		r.Payload = json.RawMessage(payload)
		r.Timestamp = created.UTC()
		r.PrevHash = hex.EncodeToString(prevHash)
		r.Hash = hex.EncodeToString(rowHash)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("integrity: iterate chain rows: %w", err)
	}
	return out, uint64(start), nil
}
