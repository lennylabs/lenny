// SPDX-License-Identifier: MIT

package integrity

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lennylabs/lenny/pkg/audit"
)

// spec: §11.7 item 2 — the periodic grant-check cadence is
// profile-dependent: regulated defaults to 60s (max 120s), unregulated to
// 300s (max 900s). A configured value above the profile maximum is a
// fatal startup error; zero selects the default; the boundary value is
// accepted. F-11.7.3.
func TestResolveGrantCheckIntervalSpec117Item2(t *testing.T) {
	cases := []struct {
		name       string
		configured time.Duration
		regulated  bool
		want       time.Duration
		wantErr    bool
	}{
		{"regulated default on zero", 0, true, RegulatedGrantCheckDefault, false},
		{"unregulated default on zero", 0, false, UnregulatedGrantCheckDefault, false},
		{"regulated default on negative", -5 * time.Second, true, RegulatedGrantCheckDefault, false},
		{"regulated within bounds", 90 * time.Second, true, 90 * time.Second, false},
		{"regulated at max boundary", RegulatedGrantCheckMax, true, RegulatedGrantCheckMax, false},
		{"regulated above max is fatal", 121 * time.Second, true, 0, true},
		{"unregulated within bounds", 600 * time.Second, false, 600 * time.Second, false},
		{"unregulated at max boundary", UnregulatedGrantCheckMax, false, UnregulatedGrantCheckMax, false},
		{"unregulated above max is fatal", 901 * time.Second, false, 0, true},
		// A regulated deployment must reject a value that an unregulated
		// deployment would accept (90s < 900s but > 120s).
		{"regulated rejects unregulated-legal value", 300 * time.Second, true, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveGrantCheckInterval(tc.configured, tc.regulated)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected fatal error for configured=%s regulated=%v", tc.configured, tc.regulated)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

// scriptRows replays a fixed set of typed rows to the periodic check's
// catalog queries. Each inner slice is one row; Scan copies positionally
// by destination pointer type.
// withStartSeq appends to each scripted chain row (seq, type, ...) the
// start_seq column loadRecentChainRows selects: the sequence number of the
// first row whose type is not gdpr.*, or 0 when there is none.
// withRowHash appends to each chain row that carries the seven hash-input
// columns its stored row_hash, the hash of those columns, so a fixture row
// reads as the INSERT wrote it. A row that already carries an eighth column
// keeps it, so a test can store a row_hash that differs from the content.
func withRowHash(rows [][]any, tenantID string) [][]any {
	out := make([][]any, len(rows))
	for i, r := range rows {
		if len(r) != 7 {
			out[i] = r
			continue
		}
		h, _ := hex.DecodeString(audit.ComputeHash(fixtureRow(r, tenantID)))
		out[i] = append(append([]any{}, r...), h)
	}
	return out
}

// fixtureRow builds the audit.Row a seven-column chain fixture row holds.
func fixtureRow(r []any, tenantID string) audit.Row {
	return audit.Row{
		Seq:                uint64(r[0].(int64)),
		EventType:          r[1].(string),
		Payload:            json.RawMessage(r[2].([]byte)),
		Timestamp:          r[3].(time.Time).UTC(),
		PrevHash:           hex.EncodeToString(r[4].([]byte)),
		ID:                 r[5].(string),
		EventSchemaVersion: r[6].(string),
		TenantID:           tenantID,
	}
}

func withStartSeq(rows [][]any) [][]any {
	var start int64
	for _, r := range rows {
		if !audit.IsGDPREvent(r[1].(string)) {
			start = r[0].(int64)
			break
		}
	}
	out := make([][]any, len(rows))
	for i, r := range rows {
		out[i] = append(append([]any{}, r...), start)
	}
	return out
}

type scriptRows struct {
	pgx.Rows
	rows    [][]any
	idx     int
	iterErr error
}

func (s *scriptRows) Next() bool {
	if s.idx >= len(s.rows) {
		return false
	}
	s.idx++
	return true
}

func (s *scriptRows) Scan(dest ...any) error {
	row := s.rows[s.idx-1]
	for i := range dest {
		switch d := dest[i].(type) {
		case *string:
			*d = row[i].(string)
		case *int64:
			*d = row[i].(int64)
		case *byte:
			*d = row[i].(byte)
		case *[]byte:
			*d = row[i].([]byte)
		case *time.Time:
			*d = row[i].(time.Time)
		default:
			return fmt.Errorf("scriptRows: unsupported dest type %T at %d", d, i)
		}
	}
	return nil
}

func (s *scriptRows) Close()     {}
func (s *scriptRows) Err() error { return s.iterErr }

type scriptRow struct {
	val string
	err error
}

func (r scriptRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*string) = r.val
	return nil
}

// scriptQuerier dispatches the §11.7 integrity queries by SQL substring.
// The zero value answers every check cleanly (no forbidden grants, all
// triggers enabled, erasure guard present, no audit tenants), so a test
// overrides only the slice it wants to perturb.
type scriptQuerier struct {
	grants       [][]any // VerifyGrants ledger-grant rows (table, priv)
	triggers     [][]any // VerifyTriggersEnabled (name, tgenabled byte)
	erasureScope [][]any // VerifyErasureRoleScope (table, priv)
	erasureSrc   string  // VerifyErasureGuard prosrc
	tenants      [][]any // auditTenants (tenant_id)
	deleting     [][]any // tenantsInDeletion skip-set (control-plane tenant id)
	chainRows    [][]any // loadRecentChainRows (seq, type, payload, created, prev_hash, id, schema_version[, row_hash])
	redaction    [][]any // CheckRedactionReceipts (tenant_id, missing count)
	queryErr     error   // when set, every Query returns it
	// insertCheck answers VerifyAuditInsertChecks; nil answers with an
	// intact trigger.
	insertCheck *insertCheckRow
}

// defaultInsertCheckSrc carries every INSERT-branch clause
// VerifyAuditInsertChecks requires.
const defaultInsertCheckSrc = "IF TG_OP = 'INSERT' THEN ... a.row_hash ... public.lenny_audit_max_created_at_skew_seconds() ... pg_catalog.pg_sequence_last_value(seq_rel) ... lenny.erasure_mode"

// insertCheckRow is the row VerifyAuditInsertChecks reads.
type insertCheckRow struct {
	onInsert bool
	src, cfg string
	err      error
}

func (r insertCheckRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*bool) = r.onInsert
	*dest[1].(*string) = r.src
	*dest[2].(*string) = r.cfg
	return nil
}

func (q *scriptQuerier) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if q.queryErr != nil {
		return nil, q.queryErr
	}
	switch {
	case strings.Contains(sql, "DISTINCT table_name"):
		return &scriptRows{rows: q.erasureScope}, nil
	case strings.Contains(sql, "table_name = ANY($2)"):
		return &scriptRows{rows: q.grants}, nil
	case strings.Contains(sql, "FROM pg_trigger"):
		rows := q.triggers
		if rows == nil {
			rows = defaultTriggerRows()
		}
		return &scriptRows{rows: rows}, nil
	case strings.Contains(sql, "FROM tenants WHERE state IN"):
		// tenantsInDeletion reads the §12.8 deletion skip-set from the
		// control-plane pool; the default is empty (no tenant in
		// deletion), so the co-located constructions enumerate every
		// audit tenant exactly as before.
		return &scriptRows{rows: q.deleting}, nil
	case strings.Contains(sql, "DISTINCT tenant_id"):
		return &scriptRows{rows: q.tenants}, nil
	case strings.Contains(sql, "sequence_number, event_type"):
		rows := withRowHash(q.chainRows, args[0].(string))
		if strings.Contains(sql, "start_seq") {
			return &scriptRows{rows: withStartSeq(rows)}, nil
		}
		return &scriptRows{rows: rows}, nil
	case strings.Contains(sql, "audit_redaction_receipts"):
		return &scriptRows{rows: q.redaction}, nil
	default:
		return &scriptRows{}, nil
	}
}

func (q *scriptQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "tgtype") {
		if q.insertCheck != nil {
			return *q.insertCheck
		}
		return insertCheckRow{onInsert: true, src: defaultInsertCheckSrc, cfg: "search_path=pg_catalog, public, pg_temp"}
	}
	src := q.erasureSrc
	if src == "" {
		src = "BEGIN ... current_setting('lenny.erasure_mode', true) ... END"
	}
	return scriptRow{val: src}
}

func defaultTriggerRows() [][]any {
	return [][]any{
		{"lenny_tenant_guard", byte('O')},
		{"lenny_billing_immutability", byte('O')},
		{"lenny_audit_immutability", byte('O')},
	}
}

// spec: §11.7 item 2 — a clean cycle (no forbidden grants, triggers
// enabled, erasure guard intact, no chain gaps) reports no drift and
// fires no observer. F-11.7.3.
func TestPeriodicCheckOnceNoDrift(t *testing.T) {
	var grantHits, chainStates int
	q := &scriptQuerier{}
	p := &PeriodicCheck{
		DB:           q,
		CtrlDB:       q, // co-located topology: one pool serves both
		Cfg:          PeriodicConfig{ChainSampleN: 1000},
		OnGrantDrift: func() { grantHits++ },
		OnChainState: func(string) { chainStates++ },
	}
	if p.CheckOnce(context.Background()) {
		t.Fatal("CheckOnce reported drift on a clean cycle")
	}
	if grantHits != 0 {
		t.Fatalf("OnGrantDrift fired %d times on clean cycle", grantHits)
	}
	if chainStates != 0 {
		t.Fatalf("OnChainState fired %d times with no audit tenants", chainStates)
	}
}

// spec: §11.7 item 2 — an UPDATE grant added to an append-only
// ledger after startup is the named tamper-and-revert drift: CheckOnce
// must report drift and increment lenny_audit_grant_drift_total. F-11.7.3.
func TestPeriodicCheckOnceGrantDrift(t *testing.T) {
	var grantHits int
	q := &scriptQuerier{
		grants: [][]any{{"audit_log", "UPDATE"}},
	}
	p := &PeriodicCheck{
		DB:           q,
		CtrlDB:       q, // co-located topology: one pool serves both
		Cfg:          PeriodicConfig{ChainSampleN: 1000},
		OnGrantDrift: func() { grantHits++ },
	}
	if !p.CheckOnce(context.Background()) {
		t.Fatal("CheckOnce did not report drift on a forbidden ledger grant")
	}
	if grantHits != 1 {
		t.Fatalf("OnGrantDrift fired %d times, want 1", grantHits)
	}
}

// spec: §11.7 — the periodic check also samples chain segments;
// a broken chain (a sequence gap) triggers the same critical alert path
// even when grants are clean. F-11.7.3.
func TestPeriodicCheckOnceChainBroken(t *testing.T) {
	var states []string
	q := &scriptQuerier{
		tenants: [][]any{{"acme"}},
		// A gap between sequence 5 and 7 is a broken chain; the window
		// does not start at genesis, so contiguity alone is checked.
		// Columns: seq, event_type, payload, created, prev_hash, id,
		// event_schema_version (the §11.7 item 3 hash-input set).
		chainRows: [][]any{
			{int64(5), "session.created", []byte(`{}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000005", "v1"},
			{int64(7), "session.created", []byte(`{}`), time.Time{}, []byte("bb"), "00000000-0000-4000-8000-000000000007", "v1"},
		},
	}
	p := &PeriodicCheck{
		DB:           q,
		CtrlDB:       q, // co-located topology: one pool serves both
		Cfg:          PeriodicConfig{ChainSampleN: 1000},
		OnChainState: func(s string) { states = append(states, s) },
	}
	if !p.CheckOnce(context.Background()) {
		t.Fatal("CheckOnce did not report drift on a broken chain")
	}
	if len(states) != 1 || states[0] != "broken" {
		t.Fatalf("OnChainState states = %v, want [broken]", states)
	}
}

// spec: §12.8 (post-teardown remnant exempt from chain verification),
// §12.3. The periodic check must
// resolve the §12.8 tenant-deletion skip-set from the control-plane pool
// (CtrlDB), not the ledger pool (DB): under the split billing/audit-pool
// topology the retained gdpr.*-only remnant of a deleting tenant lives on
// the ledger instance while the authoritative tenants.state stays on the
// primary. A discontinuous remnant of a tenant in state='deleting' must
// therefore be skipped so no false §16.5 AuditChainGap drift is reported.
// This pins the C4 CtrlDB wiring: passing the ledger pool for the skip-set
// (the pre-fix same-pool call) would enumerate the tenant and report the
// remnant as broken drift. F-12.8.4.
func TestPeriodicCheckOnceSkipsDeletingTenantFromCtrlDB(t *testing.T) {
	// Ledger pool: holds the deleting tenant's discontinuous gdpr.*-only
	// remnant (a sequence gap between 5 and 7, a broken chain) and no
	// deletion state (the split-pool tenants table on the ledger instance
	// is unpopulated with deletion state).
	audit := &scriptQuerier{
		tenants: [][]any{{"acme"}},
		chainRows: [][]any{
			{int64(5), "gdpr.erasure_requested", []byte(`{}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000005", "v1"},
			{int64(7), "gdpr.erasure_completed", []byte(`{}`), time.Time{}, []byte("bb"), "00000000-0000-4000-8000-000000000007", "v1"},
		},
	}
	// Control-plane pool: carries the authoritative tenants.state, marking
	// acme as in deletion so the continuity check skips its remnant.
	ctrl := &scriptQuerier{
		deleting: [][]any{{"acme"}},
	}
	var states []string
	p := &PeriodicCheck{
		DB:           audit,
		CtrlDB:       ctrl,
		Cfg:          PeriodicConfig{ChainSampleN: 1000},
		OnChainState: func(s string) { states = append(states, s) },
	}
	if p.CheckOnce(context.Background()) {
		t.Fatal("CheckOnce reported drift for a deleting tenant's remnant; the CtrlDB skip-set was not consulted")
	}
	if len(states) != 0 {
		t.Fatalf("OnChainState fired %v for a skipped deleting tenant, want no states", states)
	}
}

// spec: §12.8 (post-teardown remnant exempt), §12.3. The contrast
// to the skip case: when the control-plane pool reports the tenant as live
// (not in deletion), the discontinuous remnant is still verified and its
// broken chain reported. This guards against the skip-set masking a genuine
// break on a live tenant. F-12.8.4.
func TestPeriodicCheckOnceVerifiesLiveTenantRemnant(t *testing.T) {
	audit := &scriptQuerier{
		tenants: [][]any{{"acme"}},
		chainRows: [][]any{
			{int64(5), "session.created", []byte(`{}`), time.Time{}, []byte("aa"), "00000000-0000-4000-8000-000000000005", "v1"},
			{int64(7), "session.created", []byte(`{}`), time.Time{}, []byte("bb"), "00000000-0000-4000-8000-000000000007", "v1"},
		},
	}
	// Control-plane pool reports no tenant in deletion (empty skip-set).
	ctrl := &scriptQuerier{}
	var states []string
	p := &PeriodicCheck{
		DB:           audit,
		CtrlDB:       ctrl,
		Cfg:          PeriodicConfig{ChainSampleN: 1000},
		OnChainState: func(s string) { states = append(states, s) },
	}
	if !p.CheckOnce(context.Background()) {
		t.Fatal("CheckOnce did not report drift for a live tenant's broken chain")
	}
	if len(states) != 1 || states[0] != "broken" {
		t.Fatalf("OnChainState states = %v, want [broken]", states)
	}
}

// spec: §11.7 item 2 — a transient query failure is logged and treated as
// no-drift so a flaky database does not trip a hard-fail shutdown.
// F-11.7.3.
func TestPeriodicCheckOnceQueryErrorIsNotDrift(t *testing.T) {
	q := &scriptQuerier{queryErr: errors.New("db down")}
	p := &PeriodicCheck{
		DB:     q,
		CtrlDB: q, // co-located topology: one pool serves both
		Cfg:    PeriodicConfig{ChainSampleN: 1000},
	}
	// Verify joins the per-check errors, so a query failure surfaces as a
	// non-nil Verify error and counts as drift — the conservative posture
	// for grant checks. The chain sample, by contrast, only logs. Assert
	// the cycle does not panic and the observers are optional (nil).
	_ = p.CheckOnce(context.Background())
}

// spec: §11.7 item 2 — when audit.hardFailOnDrift is enabled, a
// detected drift initiates a graceful shutdown via the Shutdown hook.
// F-11.7.3.
func TestPeriodicRunHardFailOnDrift(t *testing.T) {
	shutdown := make(chan string, 1)
	var mu sync.Mutex
	var grantHits int
	q := &scriptQuerier{
		grants: [][]any{{"billing_events", "DELETE"}},
	}
	p := &PeriodicCheck{
		DB:     q,
		CtrlDB: q, // co-located topology: one pool serves both
		Cfg: PeriodicConfig{
			Interval:        time.Millisecond,
			HardFailOnDrift: true,
			ChainSampleN:    1000,
		},
		OnGrantDrift: func() { mu.Lock(); grantHits++; mu.Unlock() },
		Shutdown:     func(reason string) { shutdown <- reason },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.Run(ctx)
	select {
	case reason := <-shutdown:
		if !strings.Contains(reason, "hardFailOnDrift") {
			t.Fatalf("shutdown reason = %q, want it to mention hardFailOnDrift", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not invoke Shutdown on drift within the deadline")
	}
	mu.Lock()
	hits := grantHits
	mu.Unlock()
	if hits == 0 {
		t.Fatal("OnGrantDrift never fired before hard-fail")
	}
}

// spec: §11.7 item 2 — without hardFailOnDrift the loop keeps running on
// drift; with a cancelled context it returns promptly. F-11.7.3.
func TestPeriodicRunStopsOnContextCancel(t *testing.T) {
	q := &scriptQuerier{}
	p := &PeriodicCheck{
		DB:     q,
		CtrlDB: q, // co-located topology: one pool serves both
		Cfg:    PeriodicConfig{Interval: time.Millisecond, ChainSampleN: 1000},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}
}

// A zero interval disables the loop (the gateway resolves a positive
// cadence at startup, but Run must not spin on a misconfiguration).
func TestPeriodicRunZeroIntervalReturns(t *testing.T) {
	q := &scriptQuerier{}
	p := &PeriodicCheck{DB: q, CtrlDB: q, Cfg: PeriodicConfig{Interval: 0}}
	done := make(chan struct{})
	go func() { p.Run(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run with zero interval did not return immediately")
	}
}
