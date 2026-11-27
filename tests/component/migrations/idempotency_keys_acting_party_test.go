//go:build component

// SPDX-License-Identifier: MIT

package migrations_test

import (
	"context"
	"slices"
	"testing"

	"github.com/lennylabs/lenny/tests/testinfra/containers"
)

// idempotencyActingPartyVersion is the migration that adds the acting
// party of the bearer's act claim to the scope of idempotency_keys.
const idempotencyActingPartyVersion = 207

// spec: §11.5 (Idempotency)
// diagnosis: migration 0207 did not discard the rows of idempotency_keys,
// did not insert act_sub and act_session_id into the primary key after
// session_id and before idempotency_key, or did not give the actor
// columns the empty-string default the store writes for a bearer with no
// act claim; or the down migration did not discard the rows and restore
// the key of migration 0206. The Postgres idempotency store names these columns in string
// literals, so a schema drift surfaces only as a failed claim at runtime.
func TestTheActingPartyMigrationEmptiesTheTableAndKeysItByTheActor(t *testing.T) {
	t.Parallel()
	dir := prodMigrations(t)
	pg := containers.StartPostgres(t, containers.PostgresOptions{MigrationsDir: dir})
	ctx := context.Background()
	prior := migrationVersionBelow(t, dir, idempotencyActingPartyVersion)

	// At the prior schema, seed a tenant and one record under the key of
	// migration 0206.
	pg.MigrateTo(t, dir, prior)
	if _, err := pg.Pool.Exec(ctx,
		`INSERT INTO tenants (id, genesis_nonce) VALUES ('acme', '\x00') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, idempotency_key, body_hash, response_status) VALUES ('acme', 'alice', 'k1', 'h', 201)`); err != nil {
		t.Fatalf("seed record at the prior schema: %v", err)
	}

	pg.MigrateTo(t, dir, idempotencyActingPartyVersion)
	var rows int
	if err := pg.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM idempotency_keys`).Scan(&rows); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 0 {
		t.Errorf("idempotency_keys holds %d rows after migration 0207, want 0", rows)
	}
	want := []string{"tenant_id", "subject", "session_id", "act_sub", "act_session_id", "idempotency_key"}
	if got := primaryKeyColumns(t, ctx, pg, "idempotency_keys"); !slices.Equal(got, want) {
		t.Errorf("primary key = %v, want %v", got, want)
	}

	// A row written without an actor takes the empty-string defaults, and
	// a row of the same subject and key with an actor is a second row.
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, idempotency_key, body_hash, response_status) VALUES ('acme', 'alice', 'k1', 'h', 201)`); err != nil {
		t.Fatalf("insert without an actor: %v", err)
	}
	var actSub, actSession string
	if err := pg.Pool.QueryRow(ctx,
		`SELECT act_sub, act_session_id FROM idempotency_keys WHERE subject = 'alice'`).Scan(&actSub, &actSession); err != nil {
		t.Fatalf("read actor columns: %v", err)
	}
	if actSub != "" || actSession != "" {
		t.Errorf("actor defaults = (%q, %q), want empty strings", actSub, actSession)
	}
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, act_sub, act_session_id, idempotency_key, body_hash, response_status)
		 VALUES ('acme', 'alice', 'agent-7', 'sess-parent', 'k1', 'h', 201)`); err != nil {
		t.Fatalf("insert the same subject and key under an actor: %v", err)
	}
	if err := execTenant(ctx, pg, "acme",
		`INSERT INTO idempotency_keys (tenant_id, subject, act_sub, act_session_id, idempotency_key, body_hash, response_status)
		 VALUES ('acme', 'alice', NULL, '', 'k2', 'h', 201)`); err == nil {
		t.Error("a record with a NULL act_sub was accepted, want a NOT NULL violation")
	}

	// The rollback discards the rows, because two rows that differ only in
	// the actor would collide under the narrower key.
	pg.MigrateTo(t, dir, prior)
	if err := pg.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM idempotency_keys`).Scan(&rows); err != nil {
		t.Fatalf("count rows after rollback: %v", err)
	}
	if rows != 0 {
		t.Errorf("idempotency_keys holds %d rows after rolling back migration 0207, want 0", rows)
	}
	if got, want := primaryKeyColumns(t, ctx, pg, "idempotency_keys"), []string{"tenant_id", "subject", "session_id", "idempotency_key"}; !slices.Equal(got, want) {
		t.Errorf("primary key after rollback = %v, want %v", got, want)
	}
	mustNotHaveColumn(t, ctx, pg, "idempotency_keys", "act_sub")
	mustNotHaveColumn(t, ctx, pg, "idempotency_keys", "act_session_id")
}
