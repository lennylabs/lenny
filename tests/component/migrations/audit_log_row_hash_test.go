//go:build component

// SPDX-License-Identifier: MIT

package migrations_test

import (
	"context"
	"testing"

	"github.com/lennylabs/lenny/tests/testinfra/containers"
)

// auditRowHashVersion is migration 0211, which adds audit_log.row_hash, the
// audit_integrity_settings table, and the INSERT checks of the
// lenny_audit_immutability trigger.
const auditRowHashVersion = 211

// auditTriggerOnInsert reports whether lenny_audit_immutability fires on
// INSERT into audit_log, and the search_path its function runs with.
func auditTriggerOnInsert(t *testing.T, ctx context.Context, pg *containers.Postgres) (bool, string) {
	t.Helper()
	var (
		onInsert bool
		cfg      string
	)
	if err := pg.Pool.QueryRow(ctx, `
		SELECT (t.tgtype & 4) <> 0,
		       COALESCE((SELECT array_to_string(p.proconfig, ';') FROM pg_proc p WHERE p.oid = t.tgfoid), '')
		FROM pg_trigger t
		WHERE t.tgname = 'lenny_audit_immutability' AND t.tgrelid = 'public.audit_log'::regclass`).Scan(&onInsert, &cfg); err != nil {
		t.Fatalf("read lenny_audit_immutability: %v", err)
	}
	return onInsert, cfg
}

// spec: §11.7 (Audit Logging)
// diagnosis: migration 0211 did not add audit_log.row_hash as NOT NULL, did
// not create audit_integrity_settings with the default bound of 300 seconds
// and the function that reads it, did not make lenny_audit_immutability
// fire on INSERT with a search_path that puts pg_temp last, or its down
// migration did not restore the trigger of migration 0041 and drop what the
// up migration added.
func TestTheRowHashMigrationAddsTheStoredHashAndTheInsertChecks(t *testing.T) {
	t.Parallel()
	dir := prodMigrations(t)
	pg := containers.StartPostgres(t, containers.PostgresOptions{MigrationsDir: dir})
	ctx := context.Background()
	prior := migrationVersionBelow(t, dir, auditRowHashVersion)

	pg.MigrateTo(t, dir, auditRowHashVersion)
	if got := columnNullable(t, ctx, pg, "audit_log", "row_hash"); got != "NO" {
		t.Errorf("row_hash is_nullable = %q, want NO", got)
	}
	var skew int64
	if err := pg.Pool.QueryRow(ctx, `SELECT lenny_audit_max_created_at_skew_seconds()`).Scan(&skew); err != nil || skew != 300 {
		t.Errorf("the bound = %d, %v; want 300", skew, err)
	}
	onInsert, cfg := auditTriggerOnInsert(t, ctx, pg)
	if !onInsert || cfg != "search_path=pg_catalog, public, pg_temp" {
		t.Errorf("trigger on INSERT %v with %q, want true with search_path=pg_catalog, public, pg_temp", onInsert, cfg)
	}

	pg.MigrateTo(t, dir, prior)
	mustNotHaveColumn(t, ctx, pg, "audit_log", "row_hash")
	var settings bool
	if err := pg.Pool.QueryRow(ctx, `SELECT to_regclass('public.audit_integrity_settings') IS NOT NULL`).Scan(&settings); err != nil || settings {
		t.Errorf("audit_integrity_settings present after the rollback = %v, %v; want false", settings, err)
	}
	if onInsert, _ := auditTriggerOnInsert(t, ctx, pg); onInsert {
		t.Error("lenny_audit_immutability still fires on INSERT after the rollback")
	}
}
