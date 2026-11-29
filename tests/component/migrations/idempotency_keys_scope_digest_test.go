//go:build component

// SPDX-License-Identifier: MIT

package migrations_test

import (
	"context"
	"slices"
	"testing"

	"github.com/lennylabs/lenny/tests/testinfra/containers"
)

// idempotencyScopeDigestVersion is the migration that keys idempotency_keys
// by the tenant, the subject, and the scope digest.
const idempotencyScopeDigestVersion = 209

// spec: §11.5 (Idempotency)
// diagnosis: migration 0209 did not discard the rows of idempotency_keys,
// did not drop session_id, did not key the table by (tenant_id, subject,
// scope_digest), left scope_digest nullable, or did not add the attribution
// columns stored_by_jti and stored_by_client as NOT NULL with an empty
// default; or the down migration did not discard the rows, drop the
// attribution columns, and restore the key of migration 0206. The Postgres
// idempotency store names these columns in string literals, so a schema
// drift surfaces only as a failed claim at runtime.
func TestTheScopeDigestMigrationEmptiesTheTableAndKeysItByTheDigest(t *testing.T) {
	t.Parallel()
	dir := prodMigrations(t)
	pg := containers.StartPostgres(t, containers.PostgresOptions{MigrationsDir: dir})
	ctx := context.Background()
	prior := migrationVersionBelow(t, dir, idempotencyScopeDigestVersion)

	// At the prior schema, seed a tenant and one record under the key of
	// migration 0206.
	pg.MigrateTo(t, dir, prior)
	if _, err := pg.Pool.Exec(ctx,
		`INSERT INTO tenants (id, genesis_nonce) VALUES ('acme', '\x00') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, session_id, idempotency_key, body_hash, response_status) VALUES ('acme', 'alice', 's1', 'k1', 'h', 201)`); err != nil {
		t.Fatalf("seed record at the prior schema: %v", err)
	}

	pg.MigrateTo(t, dir, idempotencyScopeDigestVersion)
	var rows int
	if err := pg.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM idempotency_keys`).Scan(&rows); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 0 {
		t.Errorf("idempotency_keys holds %d rows after migration 0209, want 0", rows)
	}
	want := []string{"tenant_id", "subject", "scope_digest"}
	if got := primaryKeyColumns(t, ctx, pg, "idempotency_keys"); !slices.Equal(got, want) {
		t.Errorf("primary key = %v, want %v", got, want)
	}
	mustNotHaveColumn(t, ctx, pg, "idempotency_keys", "session_id")
	for _, col := range []string{"stored_by_jti", "stored_by_client"} {
		if got := columnNullable(t, ctx, pg, "idempotency_keys", col); got != "NO" {
			t.Errorf("%s is_nullable = %q, want NO", col, got)
		}
		if got := columnDefault(t, ctx, pg, "idempotency_keys", col); got != "''::text" {
			t.Errorf("%s default = %q, want ''::text", col, got)
		}
	}

	// One key string under two digests is two rows; the same digest twice
	// is refused; a NULL digest is refused.
	for _, digest := range []string{`'\x01'`, `'\x02'`} {
		if err := execTenant(ctx, pg, "acme",
			`INSERT INTO idempotency_keys (tenant_id, subject, scope_digest, idempotency_key, body_hash, response_status) VALUES ('acme', 'alice', `+digest+`, 'k1', 'h', 201)`); err != nil {
			t.Fatalf("insert digest %s: %v", digest, err)
		}
	}
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, scope_digest, idempotency_key, body_hash, response_status) VALUES ('acme', 'alice', '\x01', 'k2', 'h', 201)`); err == nil {
		t.Error("a second row under one digest was accepted, want a primary-key violation")
	}
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, scope_digest, idempotency_key, body_hash, response_status) VALUES ('acme', 'alice', NULL, 'k3', 'h', 201)`); err == nil {
		t.Error("a record with a NULL scope_digest was accepted, want a NOT NULL violation")
	}

	// The rollback discards the rows, because rows of different scopes
	// may share the narrower key.
	pg.MigrateTo(t, dir, prior)
	if err := pg.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM idempotency_keys`).Scan(&rows); err != nil {
		t.Fatalf("count rows after rollback: %v", err)
	}
	if rows != 0 {
		t.Errorf("idempotency_keys holds %d rows after rolling back migration 0209, want 0", rows)
	}
	if got, want := primaryKeyColumns(t, ctx, pg, "idempotency_keys"), []string{"tenant_id", "subject", "session_id", "idempotency_key"}; !slices.Equal(got, want) {
		t.Errorf("primary key after rollback = %v, want %v", got, want)
	}
	mustNotHaveColumn(t, ctx, pg, "idempotency_keys", "scope_digest")
	mustNotHaveColumn(t, ctx, pg, "idempotency_keys", "stored_by_jti")
	mustNotHaveColumn(t, ctx, pg, "idempotency_keys", "stored_by_client")
}
