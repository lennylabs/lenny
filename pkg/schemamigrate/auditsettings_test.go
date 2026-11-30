// SPDX-License-Identifier: MIT

package schemamigrate

import (
	"context"
	"strings"
	"testing"
)

// TestSetAuditMaxCreatedAtSkewRefusesABoundOutsideItsRange pins that a bound
// of zero, below zero, or above 86,400 is refused before the database is
// touched, so the lenny_audit_immutability trigger never reads a bound that
// admits no row, turns the check off, or overflows its comparison, and that
// 1 and 86,400 pass the check (change 0180, decision 15).
//
// spec: §11.7 (Audit Logging)
func TestSetAuditMaxCreatedAtSkewRefusesABoundOutsideItsRange(t *testing.T) {
	for _, v := range []int64{0, -1, 86401, 9200000000000} {
		err := SetAuditMaxCreatedAtSkew(context.Background(), nil, v)
		if err == nil || !strings.Contains(err.Error(), "must lie between 1 and 86400") {
			t.Errorf("bound %d: err = %v, want the range error", v, err)
		}
	}
	for _, v := range []int64{1, 86400} {
		if err := ValidateAuditMaxCreatedAtSkew(v); err != nil {
			t.Errorf("bound %d: %v, want nil", v, err)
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
