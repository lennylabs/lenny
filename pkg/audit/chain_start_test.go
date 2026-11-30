// SPDX-License-Identifier: MIT

package audit

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// startFixture builds a valid contiguous chain of n rows (sequence 1..n)
// for tenant acme in which the listed sequence numbers are gdpr.* rows.
func startFixture(n int, gdpr ...uint64) []Row {
	isGDPR := map[uint64]bool{}
	for _, s := range gdpr {
		isGDPR[s] = true
	}
	rows := make([]Row, n)
	for i := range rows {
		seq := uint64(i + 1)
		eventType := "admin.tenant.updated"
		if isGDPR[seq] {
			eventType = "gdpr.erasure_deadletter_redacted"
		}
		r := Row{
			ID:                 fmt.Sprintf("00000000-0000-4000-8000-%012d", seq),
			Seq:                seq,
			TenantID:           "acme",
			EventType:          eventType,
			EventSchemaVersion: DefaultEventSchemaVersion,
			Payload:            json.RawMessage(fmt.Sprintf(`{"step":%d}`, seq)),
			Timestamp:          ts().Add(time.Duration(i) * time.Minute),
		}
		if i == 0 {
			r.PrevHash = GenesisPrevHash
		} else {
			r.PrevHash = LinkHash(rows[i-1])
		}
		r.Hash = ComputeHash(r)
		rows[i] = r
	}
	return rows
}

// reseal recomputes the content hash of the row at index i after a test
// changed one of its hashed columns.
func reseal(rows []Row, i int) []Row {
	rows[i].Hash = ComputeHash(rows[i])
	return rows
}

// TestLinkCheckStartIsTheFirstRowThatIsNotGDPR pins where the verifiers
// start their link checks: the index of the first row whose event type is
// not gdpr.*, or the length of the rows when every row is a gdpr.* row.
//
// spec: §11.7 (Audit Logging), §16.4 (Logging)
func TestLinkCheckStartIsTheFirstRowThatIsNotGDPR(t *testing.T) {
	for name, c := range map[string]struct {
		rows []Row
		want int
	}{
		"empty chain":               {nil, 0},
		"first row is ordinary":     {startFixture(3), 0},
		"kept gdpr rows before it":  {startFixture(4, 1, 2), 2},
		"gdpr rows after it":        {startFixture(4, 2, 4), 0},
		"every row is a gdpr.* row": {startFixture(3, 1, 2, 3), 3},
		"a lone gdpr.* row remnant": {startFixture(1, 1), 1},
	} {
		if got := LinkCheckStart(c.rows); got != c.want {
			t.Errorf("%s: LinkCheckStart = %d, want %d", name, got, c.want)
		}
	}
	if !IsGDPREvent("gdpr.erasure_deadletter_redacted") || IsGDPREvent("admin.gdpr.note") || IsGDPREvent("gdpr") {
		t.Errorf("IsGDPREvent classifies by the gdpr. prefix alone")
	}
}

// TestVerifiersStartTheLinkChecksAtTheFirstOrdinaryRow pins decisions 3
// and 8 of change 0180 on Chain.Verify and Chain.VerifyRows. After a
// retention sweep kept a gdpr.* row among deleted rows, the kept row is
// checked alone and the first ordinary row is the start, whose link is not
// checked unless it is sequence number 1; every row after the start must
// link, a gdpr.* row after it included.
//
// spec: §11.7 (Audit Logging), §16.4 (Logging), §12.8 (Compliance Interfaces)
func TestVerifiersStartTheLinkChecksAtTheFirstOrdinaryRow(t *testing.T) {
	type want map[uint64]ChainIntegrity
	cases := []struct {
		name   string
		rows   []Row
		want   want
		broken bool
	}{
		{
			name: "a kept gdpr row among swept rows is checked alone",
			// Rows 1 and 3 are swept; row 2 is a kept gdpr.* row whose
			// predecessor is gone, and row 4 links to the deleted row 3.
			rows: deleteSeqs(startFixture(5, 2), 1, 3),
			want: want{2: ChainVerified, 4: ChainVerified, 5: ChainVerified},
		},
		{
			name: "the first row left by a sweep is the start",
			rows: deleteSeqs(startFixture(5), 1, 2, 3),
			want: want{4: ChainVerified, 5: ChainVerified},
		},
		{
			name: "a start at sequence number 1 must carry the sentinel",
			rows: func() []Row {
				rows := startFixture(3)
				rows[0].PrevHash = rows[1].PrevHash
				return reseal(rows, 0)
			}(),
			want:   want{1: ChainBroken},
			broken: true,
		},
		{
			// Row 2 is the start and is not sequence number 1, so its link
			// to row 1 is not checked, and a change of the gdpr.* row 1
			// before it reads as a row the sweep kept. The stored hash of
			// decision 7 (step 0180.S3) checks such a row's content.
			name: "a gdpr row before the start is checked alone",
			rows: func() []Row {
				rows := startFixture(3, 1)
				rows[0].PrevHash = rows[2].PrevHash
				return reseal(rows, 0)
			}(),
			want: want{1: ChainVerified, 2: ChainVerified, 3: ChainVerified},
		},
		{
			name: "a row after the start that does not link is broken",
			// Row 3 is deleted after the start: row 4 links to it.
			rows:   deleteSeqs(startFixture(5, 1), 3),
			want:   want{1: ChainVerified, 2: ChainVerified, 4: ChainBroken, 5: ChainVerified},
			broken: true,
		},
		{
			name:   "a gdpr row after the start is link-checked",
			rows:   deleteSeqs(startFixture(5, 4), 3),
			want:   want{1: ChainVerified, 2: ChainVerified, 4: ChainBroken, 5: ChainVerified},
			broken: true,
		},
		{
			name: "a chain of gdpr rows alone is checked row by row",
			rows: deleteSeqs(startFixture(5, 2, 4), 1, 3, 5),
			want: want{2: ChainVerified, 4: ChainVerified},
		},
		{
			name: "a redaction-marked row before the start without a receipt is broken",
			rows: func() []Row {
				rows := deleteSeqs(startFixture(4, 2), 1, 3)
				rows[0].Payload = json.RawMessage(`{"redacted":true}`)
				rows[0].Redacted = true
				return rows
			}(),
			want:   want{2: ChainBroken, 4: ChainVerified},
			broken: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			chain := ChainFromRows("acme", c.rows, nil)
			got := chain.VerifyRows()
			for seq, w := range c.want {
				if got[seq] != w {
					t.Errorf("row %d = %q, want %q", seq, got[seq], w)
				}
			}
			if res := chain.Verify(); (res.Integrity == ChainBroken) != c.broken {
				t.Errorf("Verify = %q (%s), want broken=%v", res.Integrity, res.Detail, c.broken)
			}
		})
	}
}
