// SPDX-License-Identifier: MIT

package idempotency

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMaxKeyLengthMatchesSpec(t *testing.T) {
	// §11.5 caps the key at 128 characters.
	if MaxKeyLength != 128 {
		t.Errorf("MaxKeyLength: want 128 per §11.5, got %d", MaxKeyLength)
	}
}

func TestTTLMatchesSpec(t *testing.T) {
	// §11.5 retains records for 24 hours.
	if TTL != 24*time.Hour {
		t.Errorf("TTL: want 24h per §11.5, got %v", TTL)
	}
}

// TestKeyValidateAcceptsCanonical checks that a key with a tenant, a
// subject, a source, and a value within the cap is admissible, with and
// without the session and route dimensions.
//
// spec: §11.5 (Idempotency)
func TestKeyValidateAcceptsCanonical(t *testing.T) {
	cases := []Key{
		{TenantID: "acme", Subject: "alice", Source: "lenny", Value: "abc-123"},
		{TenantID: "acme", Subject: "alice", Source: "lenny", SessionID: "s1", Method: "POST", Route: "POST /v1/sessions/{id}/finalize", PathParams: map[string]string{"id": "s1"}, Value: "abc-123"},
		{TenantID: "acme", Subject: "alice", Source: "lenny", Value: strings.Repeat("a", MaxKeyLength)},
		{TenantID: "globex", Subject: "bob", Source: "lenny", Value: "550e8400-e29b-41d4-a716-446655440000"},
	}
	for _, k := range cases {
		if err := k.Validate(); err != nil {
			t.Errorf("Key(%+v).Validate() = %v, want nil", k, err)
		}
	}
}

func TestKeyValidateRejectsOverLengthValue(t *testing.T) {
	k := Key{TenantID: "acme", Subject: "alice", Source: "lenny", Value: strings.Repeat("a", MaxKeyLength+1)}
	err := k.Validate()
	var tle *KeyTooLongError
	if !errors.As(err, &tle) {
		t.Fatalf("expected *KeyTooLongError, got %v", err)
	}
	if tle.Length != MaxKeyLength+1 || tle.Max != MaxKeyLength {
		t.Errorf("error fields: %+v", tle)
	}
}

func TestKeyValidateRejectsMissingFields(t *testing.T) {
	for _, k := range []Key{{}, {TenantID: "acme", Subject: "alice", Source: "lenny"}, {Subject: "alice", Source: "lenny", Value: "x"}} {
		if err := k.Validate(); err == nil {
			t.Errorf("Key(%+v) should reject", k)
		}
	}
}

// TestKeyValidateRefusesAnEmptySubject checks that a key with no subject is
// refused with ErrSubjectRequired, with or without a session dimension, so
// no record is filed under an empty subject.
//
// spec: §11.5 (Idempotency)
func TestKeyValidateRefusesAnEmptySubject(t *testing.T) {
	for _, k := range []Key{
		{TenantID: "acme", Value: "k1"},
		{TenantID: "acme", Source: "lenny", SessionID: "s1", Value: "k1"},
	} {
		if err := k.Validate(); !errors.Is(err, ErrSubjectRequired) {
			t.Errorf("Key(%+v).Validate() = %v, want ErrSubjectRequired", k, err)
		}
	}
}

// TestKeyValidateRefusesAnEmptySource checks that a key whose principal has
// no source is refused with ErrSourceRequired, with or without a session
// dimension, so no record is filed under an empty source.
//
// spec: §11.5 (Idempotency)
func TestKeyValidateRefusesAnEmptySource(t *testing.T) {
	for _, k := range []Key{
		{TenantID: "acme", Subject: "alice", Value: "k1"},
		{TenantID: "acme", Subject: "alice", SessionID: "s1", Value: "k1"},
	} {
		if err := k.Validate(); !errors.Is(err, ErrSourceRequired) {
			t.Errorf("Key(%+v).Validate() = %v, want ErrSourceRequired", k, err)
		}
	}
}

// TestKeyDigestSeparatesEveryScopeDimension checks that changing any one
// field the digest covers changes the digest, that the path parameters are
// encoded independently of map order, and that adjacent fields cannot trade
// bytes, which a plain concatenation would allow.
//
// spec: §11.5 (Idempotency)
func TestKeyDigestSeparatesEveryScopeDimension(t *testing.T) {
	base := Key{
		TenantID: "acme", Subject: "alice", Source: "lenny", SessionID: "c1",
		Method: "POST", Route: "POST /v1/sessions/{id}/finalize",
		PathParams: map[string]string{"id": "s1", "x": "y"}, Audience: "", Value: "k1",
	}
	mutations := map[string]func(*Key){
		"source":    func(k *Key) { k.Source = "idp" },
		"session":   func(k *Key) { k.SessionID = "c2" },
		"method":    func(k *Key) { k.Method = "PUT" },
		"route":     func(k *Key) { k.Route = "POST /v1/sessions/{id}/start" },
		"param":     func(k *Key) { k.PathParams = map[string]string{"id": "s2", "x": "y"} },
		"param-key": func(k *Key) { k.PathParams = map[string]string{"sid": "s1", "x": "y"} },
		"no-params": func(k *Key) { k.PathParams = nil },
		"audience":  func(k *Key) { k.Audience = "lenny-ops" },
		"value":     func(k *Key) { k.Value = "k2" },
		"shift":     func(k *Key) { k.Source, k.SessionID = "lennyc", "1" },
	}
	want := string(base.Digest())
	for name, mutate := range mutations {
		k := base
		mutate(&k)
		if string(k.Digest()) == want {
			t.Errorf("%s: digest unchanged", name)
		}
	}
	reordered := base
	reordered.PathParams = map[string]string{"x": "y", "id": "s1"}
	if string(reordered.Digest()) != want {
		t.Error("digest depends on the map order of the path parameters")
	}
	if len(base.Digest()) != 32 {
		t.Errorf("digest length = %d, want 32", len(base.Digest()))
	}
	other := base
	other.Subject = "bob"
	if base.MapKey() == other.MapKey() {
		t.Error("MapKey does not separate subjects")
	}
}

// spec: §11.5 — the 128-character cap is measured in runes,
// so a 128-rune multi-byte key is admissible even though its byte
// length exceeds 128. Closes F-11.5.11.
func TestKeyValidateRuneLengthAcceptsMultibyteUpToCap(t *testing.T) {
	// 128 Cyrillic letters; each is 2 UTF-8 bytes, so the byte length
	// is 256 — well over the byte-count cap the prior implementation
	// applied. Validate must accept it.
	value := strings.Repeat("я", MaxKeyLength)
	if got := utf8RuneCount(value); got != MaxKeyLength {
		t.Fatalf("test fixture: want %d runes, got %d", MaxKeyLength, got)
	}
	k := Key{TenantID: "acme", Subject: "alice", Source: "lenny", Value: value}
	if err := k.Validate(); err != nil {
		t.Errorf("128-rune multibyte key: Validate = %v, want nil", err)
	}
}

// spec: §11.5 — 129 runes (one over the cap) must be rejected
// regardless of how many UTF-8 bytes they encode to. Closes F-11.5.11.
func TestKeyValidateRuneLengthRejectsOverCapMultibyte(t *testing.T) {
	value := strings.Repeat("я", MaxKeyLength+1)
	k := Key{TenantID: "acme", Subject: "alice", Source: "lenny", Value: value}
	err := k.Validate()
	var tle *KeyTooLongError
	if !errors.As(err, &tle) {
		t.Fatalf("expected *KeyTooLongError, got %v", err)
	}
	if tle.Length != MaxKeyLength+1 {
		t.Errorf("Length = %d, want %d (rune count, not byte count)", tle.Length, MaxKeyLength+1)
	}
}

// utf8RuneCount mirrors utf8.RuneCountInString without importing the
// package in the test file (the spec test only needs it to assert the
// fixture is sized in runes).
func utf8RuneCount(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

func TestHashBodyIsStable(t *testing.T) {
	a := HashBody([]byte(`{"input":"hello"}`))
	b := HashBody([]byte(`{"input":"hello"}`))
	if a != b {
		t.Errorf("HashBody must be stable for identical input")
	}
	c := HashBody([]byte(`{"input":"world"}`))
	if a == c {
		t.Errorf("HashBody must differ for different input")
	}
	// SHA-256 hex digest is 64 chars.
	if len(a) != 64 {
		t.Errorf("HashBody output: want 64 hex chars, got %d", len(a))
	}
}

// testNow is the deterministic anchor every idempotency test uses
// in place of time.Now(). DetectReuse and IsExpired accept the
// caller's "now" as an explicit argument, so a fixed value
// disconnects the suite from wall-clock without losing semantics.
var testNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestDetectReuseStoreNewWhenNoPrior(t *testing.T) {
	action, err := DetectReuse(Record{}, HashBody([]byte("body")), testNow)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if action != ActionStoreNew {
		t.Errorf("want store_new, got %q", action)
	}
}

func TestDetectReuseReplayWhenMatch(t *testing.T) {
	stored := Record{
		Key:      Key{TenantID: "acme", Subject: "alice", Value: "abc"},
		BodyHash: HashBody([]byte("body")),
		StoredAt: testNow,
	}
	action, err := DetectReuse(stored, HashBody([]byte("body")), testNow)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if action != ActionReplay {
		t.Errorf("want replay, got %q", action)
	}
}

func TestDetectReuseRejectsKeyReusedWithDifferentBody(t *testing.T) {
	stored := Record{
		Key:      Key{TenantID: "acme", Subject: "alice", Value: "abc"},
		BodyHash: HashBody([]byte("original-body")),
		StoredAt: testNow,
	}
	action, err := DetectReuse(stored, HashBody([]byte("different-body")), testNow)
	if action != ActionReject {
		t.Errorf("want reject, got %q", action)
	}
	var re *ReuseError
	if !errors.As(err, &re) {
		t.Fatalf("expected *ReuseError, got %T", err)
	}
	if re.Code() != 422 {
		t.Errorf("Code: want 422, got %d", re.Code())
	}
	if re.ErrorCode() != "IDEMPOTENCY_KEY_REUSED" {
		t.Errorf("ErrorCode: want IDEMPOTENCY_KEY_REUSED, got %q", re.ErrorCode())
	}
}

func TestDetectReuseTreatsExpiredAsNoPrior(t *testing.T) {
	stored := Record{
		Key:      Key{TenantID: "acme", Subject: "alice", Value: "abc"},
		BodyHash: HashBody([]byte("body")),
		StoredAt: testNow.Add(-25 * time.Hour), // outside the 24h TTL
	}
	action, err := DetectReuse(stored, HashBody([]byte("different-body")), testNow)
	if err != nil {
		t.Fatalf("expired key reused with different body should not error, got %v", err)
	}
	if action != ActionStoreNew {
		t.Errorf("expired record should be treated as no-prior; want store_new, got %q", action)
	}
}

func TestRecordIsExpired(t *testing.T) {
	now := testNow
	fresh := Record{StoredAt: now.Add(-1 * time.Hour)}
	expired := Record{StoredAt: now.Add(-25 * time.Hour)}
	if fresh.IsExpired(now) {
		t.Errorf("1h-old record must not be expired")
	}
	if !expired.IsExpired(now) {
		t.Errorf("25h-old record must be expired")
	}
}

func TestRecordZeroStoredAtIsNotExpired(t *testing.T) {
	// A zero StoredAt means "no record at all"; IsExpired returns
	// false so DetectReuse falls through to store_new via the
	// empty-key branch rather than the expired branch.
	if (Record{}).IsExpired(testNow) {
		t.Errorf("zero Record must not report IsExpired")
	}
}
