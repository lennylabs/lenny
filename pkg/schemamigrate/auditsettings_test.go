// SPDX-License-Identifier: MIT

package schemamigrate

import (
	"context"
	"strings"
	"testing"
)

// TestSetAuditMaxCreatedAtSkewRefusesANonPositiveBound pins that a bound of
// zero or below is refused before the database is touched, so the
// lenny_audit_immutability trigger never reads a bound that admits no row or
// any row.
//
// spec: §11.7 (Audit Logging)
func TestSetAuditMaxCreatedAtSkewRefusesANonPositiveBound(t *testing.T) {
	for _, v := range []int64{0, -1} {
		err := SetAuditMaxCreatedAtSkew(context.Background(), nil, v)
		if err == nil || !strings.Contains(err.Error(), "must be positive") {
			t.Errorf("bound %d: err = %v, want a positive-value error", v, err)
		}
	}
}

// TestSetAuditMaxCreatedAtSkewFailsWithoutTheSettingsTable pins that a
// database without the audit_integrity_settings row, here one that has only
// migration 0134 applied, fails the write rather than reporting success.
//
// spec: §11.7 (Audit Logging)
func TestSetAuditMaxCreatedAtSkewFailsWithoutTheSettingsTable(t *testing.T) {
	db, _, ctx := setupPhaseDB(t)
	if err := SetAuditMaxCreatedAtSkew(ctx, db, 300); err == nil {
		t.Fatal("SetAuditMaxCreatedAtSkew succeeded on a database without audit_integrity_settings")
	}
}
