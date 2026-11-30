//go:build component

// SPDX-License-Identifier: MIT

package auditstore_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/lennylabs/lenny/pkg/audit"
	"github.com/lennylabs/lenny/pkg/audit/auditstore"
	"github.com/lennylabs/lenny/pkg/audit/integrity"
	"github.com/lennylabs/lenny/pkg/common/seqname"
	"github.com/lennylabs/lenny/pkg/schemamigrate"
	"github.com/lennylabs/lenny/pkg/storage/pgtenant"
	"github.com/lennylabs/lenny/tests/testinfra/containers"
)

// rawInsert writes one audit_log row with the given prev_hash, row_hash,
// sequence number, and created_at in its own transaction, bypassing the
// append path, as a role that holds INSERT on audit_log can. erasureMode
// sets lenny.erasure_mode first, which the role holding the lenny_erasure
// grant can do itself.
func rawInsert(ctx context.Context, pg *containers.Postgres, tenant string, seq int64, prev, rowHash []byte, createdAt time.Time, erasureMode bool) error {
	return pgtenant.InTx(ctx, pg.Pool, tenant, func(tx pgx.Tx) error {
		if erasureMode {
			if _, err := tx.Exec(ctx, "SET LOCAL lenny.erasure_mode = 'true'"); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO audit_log (
			tenant_id, sequence_number, prev_hash, event_type, payload,
			payload_canonical_json, created_at, row_hash
		) VALUES ($1, $2, $3, 'gdpr.erasure_completed', '{}'::jsonb, '{}'::jsonb, $4, $5)`,
			tenant, seq, prev, createdAt, rowHash)
		return err
	})
}

// drawSeq draws nextval on the tenant's audit sequence, as a writer does
// before its INSERT, and returns it.
func drawSeq(t *testing.T, ctx context.Context, pg *containers.Postgres, tenant string) int64 {
	t.Helper()
	var v int64
	if err := pg.Pool.QueryRow(ctx, `SELECT nextval(lenny_audit_sequence_name($1))`, tenant).Scan(&v); err != nil {
		t.Fatalf("nextval of %q: %v", tenant, err)
	}
	return v
}

// tailHash returns the sequence number and the stored row_hash of the
// tenant's newest row.
func tailHash(t *testing.T, ctx context.Context, pg *containers.Postgres, tenant string) (int64, []byte) {
	t.Helper()
	var (
		seq int64
		h   []byte
	)
	if err := pg.Pool.QueryRow(ctx,
		`SELECT sequence_number, row_hash FROM audit_log WHERE tenant_id = $1
		 ORDER BY sequence_number DESC LIMIT 1`, tenant).Scan(&seq, &h); err != nil {
		t.Fatalf("read the tail of %q: %v", tenant, err)
	}
	return seq, h
}

// wantRefused fails the test unless err is a refusal by the
// lenny_audit_immutability trigger that names want.
func wantRefused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "lenny_audit_immutability: INSERT rejected") || !strings.Contains(err.Error(), want) {
		t.Fatalf("INSERT = %v, want the trigger's refusal naming %q", err, want)
	}
}

// TestTheStoredHashIsTheHashTheAppendWrote pins the row_hash column: the
// append stores the row's own hash, the next row's prev_hash is that
// row_hash, and the store reads it back as the row's Hash.
//
// spec: §11.7 (Audit Logging)
// diagnosis: sealAndInsert did not write row_hash, wrote a value other than
// the row's hash, or linked the next row to something other than the tail's
// row_hash.
func TestTheStoredHashIsTheHashTheAppendWrote(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	mustAppend(t, ctx, store, "acme", "session.created", at)
	mustAppend(t, ctx, store, "acme", "session.created", at)
	rows, err := store.Rows(ctx, "acme")
	if err != nil || len(rows) != 2 {
		t.Fatalf("Rows = %d rows, %v; want 2", len(rows), err)
	}
	for _, r := range rows {
		if r.Hash != audit.ComputeHash(r) {
			t.Errorf("row %d stored hash %s, want its hash %s", r.Seq, r.Hash, audit.ComputeHash(r))
		}
	}
	if rows[1].PrevHash != rows[0].Hash {
		t.Errorf("row 2 prev_hash %s, want row 1's row_hash %s", rows[1].PrevHash, rows[0].Hash)
	}
}

// TestAnUnmarkedRewriteOfTheNewestRowReadsBroken pins decision 7 of change
// 0180 (AUDIT-I9): the role holding the lenny_erasure grant rewrites the
// payload of the tenant's newest row, which no successor pins, without the
// redaction marker. Its content no longer matches its stored row_hash, so
// the chain verifier and the window check read it broken, and the next
// append, which links to the stored hash, does not hide it.
//
// spec: §11.7 (Audit Logging), §12.3 (Postgres HA Requirements)
// diagnosis: a verifier compared a row only with its successor's prev_hash
// rather than with the row's stored row_hash, so a rewrite of the newest
// row read intact.
func TestAnUnmarkedRewriteOfTheNewestRowReadsBroken(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	mustAppend(t, ctx, store, "acme", "session.created", at)
	mustAppend(t, ctx, store, "acme", "session.created", at)
	tamperRow(t, ctx, pg, "acme", 2)

	assertBrokenAt := func(stage string) {
		t.Helper()
		if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainBroken || res.BreakSeq != 2 {
			t.Errorf("%s: Verify = %+v, %v; want broken at 2", stage, res, err)
		}
		results, err := integrity.CheckChainContinuityRecent(ctx, pg.Pool, pg.Pool, 1000)
		if err != nil {
			t.Fatalf("%s: CheckChainContinuityRecent: %v", stage, err)
		}
		if r := resultFor(results, "acme"); r == nil || !r.Broken() || r.Result.BreakSeq != 2 {
			t.Errorf("%s: window check = %+v, want broken at 2", stage, r)
		}
	}
	assertBrokenAt("after the rewrite")
	mustAppend(t, ctx, store, "acme", "session.created", at)
	assertBrokenAt("after the next append")
}

// TestAKeptGDPRRowIsolatedByASweepReadsBrokenAfterARewrite pins decisions 7
// and 13 of change 0180 (AUDIT-I23): the retention sweep keeps a gdpr.* row
// whose neighbours it deletes, so the row lies before the start of the link
// checks and no successor pins it. A rewrite of its payload still reads
// broken, because its content no longer matches its stored row_hash.
//
// spec: §11.7 (Audit Logging), §16.4 (Logging)
// diagnosis: a verifier skipped the content check of a row before the start
// of the link checks, or compared it with a recomputed hash rather than
// with its stored row_hash.
func TestAKeptGDPRRowIsolatedByASweepReadsBrokenAfterARewrite(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	mustAppend(t, ctx, store, "acme", "session.created", sweepOld)
	mustAppend(t, ctx, store, "acme", "gdpr.erasure_deadletter_redacted", sweepOld)
	mustAppend(t, ctx, store, "acme", "session.created", sweepOld)
	mustAppend(t, ctx, store, "acme", "session.created", sweepRecent)
	mustAppend(t, ctx, store, "acme", "session.created", sweepRecent)
	if n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: sweepCutoff}); err != nil || n != 2 {
		t.Fatalf("PruneRetention deleted %d rows, %v; want 2", n, err)
	}
	if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainVerified {
		t.Fatalf("Verify after the sweep = %+v, %v; want verified", res, err)
	}
	tamperRow(t, ctx, pg, "acme", 2)
	if res, err := store.Verify(ctx, "acme"); err != nil || res.Integrity != audit.ChainBroken || res.BreakSeq != 2 {
		t.Errorf("Verify after the rewrite = %+v, %v; want broken at 2", res, err)
	}
	results, err := integrity.CheckChainContinuityRecent(ctx, pg.Pool, pg.Pool, 1000)
	if err != nil {
		t.Fatalf("CheckChainContinuityRecent: %v", err)
	}
	if r := resultFor(results, "acme"); r == nil || !r.Broken() || r.Result.BreakSeq != 2 {
		t.Errorf("window check after the rewrite = %+v, want broken at 2", r)
	}
}

// TestTheTriggerRefusesAnInsertThatDoesNotFollowTheTail pins decisions 7 and
// 9 of change 0180 (AUDIT-I8, AUDIT-I18): the lenny_audit_immutability
// trigger refuses an INSERT whose prev_hash is not the tail's row_hash, or
// the genesis sentinel on an empty chain, and one whose sequence number is
// not above the tail's, also under lenny.erasure_mode, and admits an INSERT
// that links to the tail's row_hash at a higher sequence number.
//
// spec: §11.7 (Audit Logging)
// diagnosis: the trigger does not fire on INSERT, compares prev_hash with
// something other than the tail's row_hash, skips the sequence check, or
// returns before its checks in erasure mode.
func TestTheTriggerRefusesAnInsertThatDoesNotFollowTheTail(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	seedTenant(t, ctx, pg, "globex")
	now := time.Now().UTC()
	h := make([]byte, 32)
	h[0] = 0x5a

	wantRefused(t, rawInsert(ctx, pg, "globex", 1, h, h, now, false), "genesis sentinel")
	drawSeq(t, ctx, pg, "globex")
	if err := rawInsert(ctx, pg, "globex", 1, make([]byte, 32), h, now, false); err != nil {
		t.Fatalf("a first row carrying the genesis sentinel was refused: %v", err)
	}

	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		mustAppend(t, ctx, store, "acme", "session.created", at)
	}
	tailSeq, tail := tailHash(t, ctx, pg, "acme")
	deleteAuditRowAt(t, ctx, pg, "acme", 1)
	for _, erasure := range []bool{false, true} {
		wantRefused(t, rawInsert(ctx, pg, "acme", tailSeq+1, h, h, now, erasure), "does not link")
		wantRefused(t, rawInsert(ctx, pg, "acme", 1, tail, h, now, erasure), "is not above tail row")
		wantRefused(t, rawInsert(ctx, pg, "acme", tailSeq, tail, h, now, erasure), "is not above tail row")
	}
	for i := 0; i < 5; i++ {
		drawSeq(t, ctx, pg, "acme")
	}
	if err := rawInsert(ctx, pg, "acme", tailSeq+5, tail, h, now, true); err != nil {
		t.Fatalf("an INSERT linked to the tail's row_hash above the tail was refused: %v", err)
	}
}

// TestTheTriggerBoundsCreatedAtAheadOfTheDatabaseClock pins decisions 12 (a)
// and 15 of change 0180 (AUDIT-I22): the trigger refuses an INSERT whose
// created_at is more than audit.maxCreatedAtSkewSeconds ahead of the
// database clock and admits one within it, a created_at in the past
// included, it reads the bound that lenny-migrate writes, and the bound lies
// between 1 and 86,400 seconds.
//
// spec: §11.7 (Audit Logging), §16.4 (Logging)
// diagnosis: the trigger does not check created_at, compares it with the
// transaction start rather than the database clock, or does not read the
// bound from audit_integrity_settings.
func TestTheTriggerBoundsCreatedAtAheadOfTheDatabaseClock(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	now := time.Now().UTC()

	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), now.Add(10*time.Minute)); err == nil ||
		!strings.Contains(err.Error(), "seconds ahead of the database clock") {
		t.Fatalf("an append 10 minutes ahead = %v, want the trigger's refusal", err)
	}
	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), now.Add(4*time.Minute)); err != nil {
		t.Fatalf("an append 4 minutes ahead, within the default 300 seconds, was refused: %v", err)
	}
	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), now.Add(-30*24*time.Hour)); err != nil {
		t.Fatalf("an append with a created_at in the past was refused: %v", err)
	}

	db, err := sql.Open("pgx", pg.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := schemamigrate.SetAuditMaxCreatedAtSkew(ctx, db, 30); err != nil {
		t.Fatalf("SetAuditMaxCreatedAtSkew: %v", err)
	}
	if err := schemamigrate.SetAuditMaxCreatedAtSkew(ctx, db, 0); err == nil {
		t.Error("SetAuditMaxCreatedAtSkew accepted a bound of 0")
	}
	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), time.Now().UTC().Add(2*time.Minute)); err == nil {
		t.Fatal("an append 2 minutes ahead under a 30-second bound was admitted")
	}
	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), time.Now().UTC().Add(10*time.Second)); err != nil {
		t.Fatalf("an append 10 seconds ahead under a 30-second bound was refused: %v", err)
	}

	// The bound lies between 1 and 86,400 seconds (change 0180, decision
	// 15): the write accepts 86,400, refuses 86,401 before it reaches the
	// database, and the table's CHECK refuses 86,401 written directly.
	if err := schemamigrate.SetAuditMaxCreatedAtSkew(ctx, db, 86400); err != nil {
		t.Errorf("SetAuditMaxCreatedAtSkew(86400): %v", err)
	}
	if err := schemamigrate.SetAuditMaxCreatedAtSkew(ctx, db, 86401); err == nil {
		t.Error("SetAuditMaxCreatedAtSkew accepted 86401")
	}
	if _, err := db.ExecContext(ctx, `UPDATE audit_integrity_settings SET value = 86401 WHERE name = 'max_created_at_skew_seconds'`); err == nil ||
		!strings.Contains(err.Error(), "audit_integrity_settings_skew_range") {
		t.Errorf("a direct UPDATE to 86401 = %v, want the CHECK violation", err)
	}

	// Without the settings row the trigger fails closed, and the write of
	// the bound reports that the row is missing.
	if _, err := db.ExecContext(ctx, `DELETE FROM audit_integrity_settings`); err != nil {
		t.Fatal(err)
	}
	if err := schemamigrate.SetAuditMaxCreatedAtSkew(ctx, db, 300); err == nil || !strings.Contains(err.Error(), "holds no max_created_at_skew_seconds row") {
		t.Errorf("SetAuditMaxCreatedAtSkew without the row = %v, want the missing-row error", err)
	}
	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), time.Now().UTC()); err == nil ||
		!strings.Contains(err.Error(), "holds no max_created_at_skew_seconds") {
		t.Errorf("an append without the settings row = %v, want the trigger's refusal", err)
	}
}

// TestTheSweepKeepsTheNewestRowSoARacingAppendIsNotRefused pins decision 10
// of change 0180 (AUDIT-I19): every row of the tenant is older than the
// cutoff, and an append holds the advisory lock and has read the tail when
// the sweep runs. The sweep keeps the newest row, so the INSERT that links
// to the tail it read is admitted, and the chain verifies.
//
// spec: §16.4 (Logging), §11.7 (Audit Logging)
// diagnosis: the retention sweep deleted the tenant's newest row, so the
// trigger refused an append that read that row as its tail.
func TestTheSweepKeepsTheNewestRowSoARacingAppendIsNotRefused(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	for i := 0; i < 3; i++ {
		mustAppend(t, ctx, store, "acme", "session.created", sweepOld)
	}

	tx, err := pg.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := pgtenant.SetLocal(ctx, tx, "acme"); err != nil {
		t.Fatal(err)
	}
	if err := auditstore.AcquireLockInTx(ctx, tx, "acme"); err != nil {
		t.Fatal(err)
	}
	var (
		tailSeq int64
		tail    []byte
	)
	if err := tx.QueryRow(ctx, `SELECT sequence_number, row_hash FROM audit_log WHERE tenant_id = $1
		ORDER BY sequence_number DESC LIMIT 1`, "acme").Scan(&tailSeq, &tail); err != nil {
		t.Fatal(err)
	}

	if n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: sweepCutoff}); err != nil || n != 2 {
		t.Fatalf("PruneRetention deleted %d rows, %v; want 2, every row but the newest", n, err)
	}
	var next int64
	if err := tx.QueryRow(ctx, `SELECT nextval(lenny_audit_sequence_name($1))`, "acme").Scan(&next); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log (
		tenant_id, sequence_number, prev_hash, event_type, payload, payload_canonical_json, created_at, row_hash
	) VALUES ($1, $2, $3, 'session.created', '{}'::jsonb, '{}'::jsonb, now(), $4)`,
		"acme", next, tail, make([]byte, 32)); err != nil {
		t.Fatalf("the append that read the tail before the sweep was refused: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if seqs := remainingSeqs(t, ctx, store, "acme"); !equalSeqs(seqs, []uint64{uint64(tailSeq), uint64(next)}) {
		t.Fatalf("remaining seqs = %v, want [%d %d]", seqs, tailSeq, next)
	}
}

// TestTheRetentionHeldCountCountsTheRowsTheSweepKeeps pins the count behind
// the lenny_audit_retention_held_rows gauge (decision 12 (b) of change
// 0180): after a sweep it counts the rows that are not gdpr.* and are older
// than the cutoff that remain, other than the newest row, whether the prefix
// rule holds them after a row whose created_at lies ahead of the clock
// within the skew or the SIEM delivery guard holds them; a tenant with no
// row counts zero.
//
// spec: §16.4 (Logging), §16.1 (Metrics)
// diagnosis: RetentionHeldCount counted the newest row, a gdpr.* row, or a
// row younger than the cutoff, or missed a row the prefix rule or the SIEM
// delivery guard held.
func TestTheRetentionHeldCountCountsTheRowsTheSweepKeeps(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	seedTenant(t, ctx, pg, "globex")
	seedTenant(t, ctx, pg, "initech")
	cutoff := time.Now().UTC().Add(-24 * time.Hour)
	old := cutoff.Add(-24 * time.Hour)

	// acme: row 2 carries a created_at 200 seconds ahead of the clock, so
	// the prefix rule holds rows 3 and 5 after it (row 4 is a gdpr.* row);
	// row 6 is the newest row.
	mustAppend(t, ctx, store, "acme", "session.created", old)
	mustAppend(t, ctx, store, "acme", "session.created", time.Now().UTC().Add(200*time.Second))
	mustAppend(t, ctx, store, "acme", "session.created", old)
	mustAppend(t, ctx, store, "acme", "gdpr.erasure_completed", old)
	mustAppend(t, ctx, store, "acme", "session.created", old)
	mustAppend(t, ctx, store, "acme", "session.created", old)
	if n, err := store.PruneRetention(ctx, "acme", auditstore.PruneOptions{GeneralCutoff: cutoff}); err != nil || n != 1 {
		t.Fatalf("acme sweep deleted %d rows, %v; want 1", n, err)
	}
	if n, err := store.RetentionHeldCount(ctx, "acme", cutoff); err != nil || n != 2 {
		t.Errorf("acme held count = %d, %v; want 2 (rows 3 and 5; the gdpr.* row 4 and the newest row 6 are not counted)", n, err)
	}

	// globex: the SIEM delivery guard holds every row the forwarder has
	// not acknowledged.
	for i := 0; i < 3; i++ {
		mustAppend(t, ctx, store, "globex", "session.created", old)
	}
	if n, err := store.PruneRetention(ctx, "globex", auditstore.PruneOptions{GeneralCutoff: cutoff, SIEMConfigured: true}); err != nil || n != 0 {
		t.Fatalf("globex sweep deleted %d rows, %v; want 0", n, err)
	}
	if n, err := store.RetentionHeldCount(ctx, "globex", cutoff); err != nil || n != 2 {
		t.Errorf("globex held count = %d, %v; want 2", n, err)
	}

	if n, err := store.RetentionHeldCount(ctx, "initech", cutoff); err != nil || n != 0 {
		t.Errorf("initech held count = %d, %v; want 0", n, err)
	}
	if _, err := store.RetentionHeldCount(ctx, "", cutoff); err == nil {
		t.Error("RetentionHeldCount accepted an empty tenant")
	}
	if _, err := store.RetentionHeldCount(ctx, "acme", time.Time{}); err == nil {
		t.Error("RetentionHeldCount accepted a zero cutoff")
	}
}

// TestTheTriggerRefusesAnUpdateOfTheStoredHash pins that no role changes a
// row's row_hash, in erasure mode either, so a payload rewrite cannot carry
// a matching stored hash.
//
// spec: §11.7 (Audit Logging)
// diagnosis: the lenny_audit_immutability trigger admits an UPDATE of
// row_hash, in erasure mode or outside it.
func TestTheTriggerRefusesAnUpdateOfTheStoredHash(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	mustAppend(t, ctx, store, "acme", "session.created", time.Now().UTC())
	for _, erasure := range []bool{false, true} {
		err := pgtenant.InTx(ctx, pg.Pool, "acme", func(tx pgx.Tx) error {
			if erasure {
				if _, err := tx.Exec(ctx, "SET LOCAL lenny.erasure_mode = 'true'"); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, `UPDATE audit_log SET row_hash = $2 WHERE tenant_id = $1`, "acme", make([]byte, 32))
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "UPDATE of row_hash rejected") {
			t.Errorf("erasure mode %v: UPDATE of row_hash = %v, want the trigger's refusal", erasure, err)
		}
	}
}

// TestATemporaryTableCannotStandInForTheTailTheTriggerReads pins that the
// lenny_audit_immutability trigger reads public.audit_log and the bound
// through schema-qualified names with pg_temp searched last: lenny_app
// creates temporary audit_log and audit_integrity_settings tables holding a
// fake tail and a bound of a century, and an INSERT linked to the fake tail
// with a created_at a year ahead is still refused.
//
// spec: §11.7 (Audit Logging)
// diagnosis: the trigger function or the settings function resolves an
// unqualified name through a search_path that searches pg_temp first, so a
// session's temporary table replaces the tail or the bound the checks read.
func TestATemporaryTableCannotStandInForTheTailTheTriggerReads(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	mustAppend(t, ctx, store, "acme", "session.created", time.Now().UTC())
	realSeq, realHash := tailHash(t, ctx, pg, "acme")
	fake := make([]byte, 32)
	fake[0] = 0x77

	for _, c := range []struct {
		name      string
		seq       int64
		prev      []byte
		createdAt time.Time
		want      string
	}{
		{"a prev_hash linked to the fake tail", 101, fake, time.Now().UTC(), "does not link"},
		{"a created_at a year ahead under the fake bound", realSeq + 1, realHash, time.Now().UTC().Add(365 * 24 * time.Hour), "seconds ahead of the database clock"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tx, err := pg.Pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			for _, stmt := range []string{
				"SET LOCAL ROLE lenny_app",
				"SELECT set_config('app.current_tenant', 'acme', true)",
				"CREATE TEMP TABLE audit_log (tenant_id text, sequence_number bigint, row_hash bytea) ON COMMIT DROP",
				"CREATE TEMP TABLE audit_integrity_settings (name text, value bigint) ON COMMIT DROP",
				"INSERT INTO pg_temp.audit_integrity_settings VALUES ('max_created_at_skew_seconds', 3000000000)",
				"GRANT SELECT ON pg_temp.audit_integrity_settings TO PUBLIC",
			} {
				if _, err := tx.Exec(ctx, stmt); err != nil {
					t.Fatalf("%s: %v", stmt, err)
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO pg_temp.audit_log VALUES ('acme', 100, $1)`, fake); err != nil {
				t.Fatal(err)
			}
			_, err = tx.Exec(ctx, `INSERT INTO public.audit_log (
				tenant_id, sequence_number, prev_hash, event_type, payload, payload_canonical_json, created_at, row_hash
			) VALUES ('acme', $1, $2, 'session.created', '{}'::jsonb, '{}'::jsonb, $3, $2)`, c.seq, c.prev, c.createdAt)
			wantRefused(t, err, c.want)
		})
	}
}

// TestTheTriggerRefusesAnInsertOutsideReadCommittedOrWithAnInfiniteCreatedAt
// pins the two remaining INSERT checks: a transaction that is not READ
// COMMITTED is refused, because its snapshot would hide rows committed while
// it waited for the lock, and so is a created_at of -infinity, which the
// gateway could not read back as its tail.
//
// spec: §11.7 (Audit Logging)
// diagnosis: the trigger read the tail through a snapshot older than the
// lock, or admitted a created_at that is not finite.
func TestTheTriggerRefusesAnInsertOutsideReadCommittedOrWithAnInfiniteCreatedAt(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	mustAppend(t, ctx, store, "acme", "session.created", time.Now().UTC())
	tailSeq, tail := tailHash(t, ctx, pg, "acme")

	for _, iso := range []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable} {
		tx, err := pg.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
		if err != nil {
			t.Fatal(err)
		}
		if err := pgtenant.SetLocal(ctx, tx, "acme"); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_log (
			tenant_id, sequence_number, prev_hash, event_type, payload, payload_canonical_json, created_at, row_hash
		) VALUES ('acme', $1, $2, 'session.created', '{}'::jsonb, '{}'::jsonb, now(), $2)`, tailSeq+1, tail)
		_ = tx.Rollback(ctx)
		wantRefused(t, err, "not READ COMMITTED")
	}

	err := pgtenant.InTx(ctx, pg.Pool, "acme", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO audit_log (
			tenant_id, sequence_number, prev_hash, event_type, payload, payload_canonical_json, created_at, row_hash
		) VALUES ('acme', $1, $2, 'session.created', '{}'::jsonb, '{}'::jsonb, '-infinity', $2)`, tailSeq+1, tail)
		return err
	})
	wantRefused(t, err, "is not finite")
}

// TestTheIntegrityCheckPassesOnTheMigratedTrigger pins that the startup and
// periodic integrity check accepts the lenny_audit_immutability trigger and
// function that migration 0211 installs, and fails once the trigger no
// longer fires on INSERT.
//
// spec: §11.7 (Audit Logging)
// diagnosis: VerifyAuditInsertChecks reads pg_trigger or pg_proc in a form
// that does not match the migrated trigger, so the gateway would refuse to
// start, or it does not see a trigger re-created without INSERT.
func TestTheIntegrityCheckPassesOnTheMigratedTrigger(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	ctx := context.Background()
	if err := integrity.VerifyAuditInsertChecks(ctx, pg.Pool); err != nil {
		t.Fatalf("VerifyAuditInsertChecks on the migrated schema: %v", err)
	}
	for _, stmt := range []string{
		"DROP TRIGGER lenny_audit_immutability ON audit_log",
		"CREATE TRIGGER lenny_audit_immutability BEFORE UPDATE OR DELETE ON audit_log FOR EACH ROW EXECUTE FUNCTION lenny_audit_immutability()",
	} {
		if _, err := pg.Pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := integrity.VerifyAuditInsertChecks(ctx, pg.Pool); err == nil || !strings.Contains(err.Error(), "does not fire on INSERT") {
		t.Fatalf("VerifyAuditInsertChecks after dropping INSERT = %v, want the INSERT error", err)
	}
}

// TestTheTriggerRefusesASequenceNumberAheadOfTheTenantSequence pins decision
// 18 of change 0180: the trigger refuses an INSERT linked to the tail whose
// sequence_number is above the last value of the tenant's audit sequence, at
// one above it and at the largest bigint, and admits one at exactly that
// value after an extra nextval; the gateway's next append still succeeds,
// because no row lies ahead of the sequence.
//
// spec: §11.7 (Audit Logging)
// diagnosis: the trigger does not read the tenant's sequence, compares with
// the wrong sequence, or admits a row ahead of it, so one INSERT can stop the
// tenant's audit appends.
func TestTheTriggerRefusesASequenceNumberAheadOfTheTenantSequence(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	mustAppend(t, ctx, store, "acme", "session.created", time.Now().UTC())
	tailSeq, tail := tailHash(t, ctx, pg, "acme")
	h := make([]byte, 32)
	now := time.Now().UTC()

	wantRefused(t, rawInsert(ctx, pg, "acme", tailSeq+1, tail, h, now, false), "is above the last value")
	wantRefused(t, rawInsert(ctx, pg, "acme", 9223372036854775807, tail, h, now, true), "is above the last value")
	last := drawSeq(t, ctx, pg, "acme")
	if err := rawInsert(ctx, pg, "acme", last, tail, h, now, false); err != nil {
		t.Fatalf("an INSERT at the sequence's last value %d was refused: %v", last, err)
	}
	// The row above carries a row_hash of zeros, so the next row links to it.
	if _, err := store.Append(ctx, "acme", "session.created", []byte(`{}`), time.Now().UTC()); err != nil {
		t.Fatalf("the gateway's next append was refused: %v", err)
	}
}

// TestTheTriggerRefusesAnInsertWithoutAUsableTenantSequence pins the
// fail-closed ends of decision 18: a tenant with no audit sequence, and one
// whose sequence has handed out no value, cannot have a row inserted.
//
// spec: §11.7 (Audit Logging)
// diagnosis: the trigger skips the sequence check when the sequence is
// missing or unused, so a row can be inserted ahead of a sequence that does
// not yet exist.
func TestTheTriggerRefusesAnInsertWithoutAUsableTenantSequence(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	ctx := context.Background()
	seedTenant(t, ctx, pg, "fresh")
	genesis := make([]byte, 32)
	now := time.Now().UTC()
	wantRefused(t, rawInsert(ctx, pg, "nosequence", 1, genesis, genesis, now, false), "does not exist")
	wantRefused(t, rawInsert(ctx, pg, "fresh", 1, genesis, genesis, now, false), "has handed out no value")
}

// TestTheTriggerDerivesTheSequenceNameAsTheGatewayDoes pins that the SQL
// derivation the trigger reads the sequence through,
// lenny_audit_sequence_name, names the sequence seqname.AuditSequenceName
// names, for an ordinary tenant and for the platform tenant.
//
// spec: §11.7 (Audit Logging), §10.2 (Authentication)
// diagnosis: the trigger derives another name than the gateway provisions,
// so it reads no sequence and refuses every append, or another tenant's.
func TestTheTriggerDerivesTheSequenceNameAsTheGatewayDoes(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	ctx := context.Background()
	for _, tenant := range []string{"acme", "platform"} {
		var got string
		if err := pg.Pool.QueryRow(ctx, `SELECT lenny_audit_sequence_name($1)`, tenant).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := seqname.AuditSequenceName(tenant); got != want {
			t.Errorf("SQL name of %q = %q, want %q", tenant, got, want)
		}
	}
}

// TestTheErasureRoleReadsAndDrawsTheTenantSequence pins the grant decision
// 18 needs: a sequence lenny_ddl creates, as tenant provisioning does, gives
// lenny_erasure USAGE, so the erasure role draws a sequence number, the
// trigger reads the sequence's last value under that role, and the erasure
// role's gdpr.* INSERT is admitted.
//
// spec: §11.7 (Audit Logging), §12.8 (Compliance Interfaces)
// diagnosis: lenny_erasure holds no USAGE on the sequences lenny_ddl
// creates, so the trigger's read of the last value is refused and every
// INSERT by the erasure role fails.
func TestTheErasureRoleReadsAndDrawsTheTenantSequence(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	ctx := context.Background()
	const tenant = "erasure-acme"
	if _, err := pg.Pool.Exec(ctx, `INSERT INTO tenants (id, genesis_nonce) VALUES ($1, '\x00')`, tenant); err != nil {
		t.Fatal(err)
	}
	err := pgtenant.InTx(ctx, pg.Pool, tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE lenny_ddl"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "CREATE SEQUENCE "+seqname.AuditSequenceName(tenant))
		return err
	})
	if err != nil {
		t.Fatalf("create the sequence as lenny_ddl: %v", err)
	}
	err = pgtenant.InTx(ctx, pg.Pool, tenant, func(tx pgx.Tx) error {
		for _, stmt := range []string{"SET LOCAL ROLE lenny_erasure", "SET LOCAL lenny.erasure_mode = 'true'"} {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				return err
			}
		}
		var seq int64
		if err := tx.QueryRow(ctx, `SELECT nextval(lenny_audit_sequence_name($1))`, tenant).Scan(&seq); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO audit_log (
			tenant_id, sequence_number, prev_hash, event_type, payload, payload_canonical_json, created_at, row_hash
		) VALUES ($1, $2, $3, 'gdpr.erasure_completed', '{}'::jsonb, '{}'::jsonb, now(), $3)`, tenant, seq, make([]byte, 32))
		return err
	})
	if err != nil {
		t.Fatalf("the erasure role's gdpr.* INSERT: %v", err)
	}
}

// TestTheRetentionHeldCountLeavesOutTheLockWaitMargin pins decision 19 of
// change 0180: a row older than the cutoff by less than the margin, the
// trigger's skew plus the store's lock acquire budget, is not counted, and
// one older by more is.
//
// spec: §16.4 (Logging)
// diagnosis: RetentionHeldCount counts every row older than the cutoff, so
// the inversions concurrent writers produce keep AuditRetentionHeld firing,
// or it leaves out a margin other than the skew and the lock budget.
func TestTheRetentionHeldCountLeavesOutTheLockWaitMargin(t *testing.T) {
	t.Parallel()
	pg := startPG(t)
	store := auditstore.New(pg.Router(t))
	ctx := context.Background()
	seedTenant(t, ctx, pg, "acme")
	now := time.Now().UTC()
	cutoff := now.Add(-time.Hour)
	margin := 300*time.Second + auditstore.DefaultLockConfig().AcquireBudget()
	mustAppend(t, ctx, store, "acme", "session.created", now)
	mustAppend(t, ctx, store, "acme", "session.created", cutoff.Add(-margin+5*time.Second))
	mustAppend(t, ctx, store, "acme", "session.created", cutoff.Add(-margin-5*time.Second))
	mustAppend(t, ctx, store, "acme", "session.created", now)
	if n, err := store.RetentionHeldCount(ctx, "acme", cutoff); err != nil || n != 1 {
		t.Errorf("held count = %d, %v; want 1, the row older than the cutoff by more than the margin", n, err)
	}
}
