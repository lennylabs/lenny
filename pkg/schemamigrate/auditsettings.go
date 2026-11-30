// SPDX-License-Identifier: MIT

package schemamigrate

import (
	"context"
	"database/sql"
	"fmt"
)

// DefaultAuditMaxCreatedAtSkewSeconds is the default of the deployment
// setting audit.maxCreatedAtSkewSeconds: how far, in seconds, an audit row's
// created_at may lie ahead of the database's clock at its INSERT before the
// lenny_audit_immutability trigger refuses it. It covers the clock
// difference between a gateway replica and the database.
//
// spec: §11.7 (Audit Logging)
const DefaultAuditMaxCreatedAtSkewSeconds = 300

// MaxAuditMaxCreatedAtSkewSeconds is the largest value of
// audit.maxCreatedAtSkewSeconds, one day (change 0180, decision 15). A
// larger value would hold the retention sweep for longer than a day, or,
// near 9.2e12, overflow the trigger's comparison so that every audit INSERT
// fails.
//
// spec: §11.7 (Audit Logging)
const MaxAuditMaxCreatedAtSkewSeconds = 86400

// SetAuditMaxCreatedAtSkew writes the bound the lenny_audit_immutability
// trigger reads into the audit_integrity_settings row that migration 0211
// creates. Only the migration role writes that table, so no role the trigger
// guards can change the bound; lenny-migrate up calls this after the
// migrations with the deployment's audit.maxCreatedAtSkewSeconds. A value
// outside 1 to MaxAuditMaxCreatedAtSkewSeconds is refused before the
// database is touched, and so is a database without the row.
//
// spec: §11.7 (Audit Logging)
func SetAuditMaxCreatedAtSkew(ctx context.Context, db *sql.DB, seconds int64) error {
	if err := ValidateAuditMaxCreatedAtSkew(seconds); err != nil {
		return err
	}
	res, err := db.ExecContext(ctx,
		`UPDATE audit_integrity_settings SET value = $1 WHERE name = 'max_created_at_skew_seconds'`, seconds)
	if err != nil {
		return fmt.Errorf("schemamigrate: set audit.maxCreatedAtSkewSeconds: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("schemamigrate: set audit.maxCreatedAtSkewSeconds: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("schemamigrate: set audit.maxCreatedAtSkewSeconds: audit_integrity_settings holds no max_created_at_skew_seconds row")
	}
	return nil
}

// ValidateAuditMaxCreatedAtSkew reports an error when seconds lies outside 1
// to MaxAuditMaxCreatedAtSkewSeconds.
//
// spec: §11.7 (Audit Logging)
func ValidateAuditMaxCreatedAtSkew(seconds int64) error {
	if seconds <= 0 || seconds > MaxAuditMaxCreatedAtSkewSeconds {
		return fmt.Errorf("schemamigrate: audit.maxCreatedAtSkewSeconds must lie between 1 and %d, got %d",
			MaxAuditMaxCreatedAtSkewSeconds, seconds)
	}
	return nil
}
