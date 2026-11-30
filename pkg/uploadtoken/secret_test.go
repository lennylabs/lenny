// SPDX-License-Identifier: MIT

package uploadtoken_test

import (
	"strings"
	"testing"

	"github.com/lennylabs/lenny/pkg/uploadtoken"
)

// TestValidSecretAcceptsOnlyTheBase64URLFormat pins the format of a
// client-chosen upload token: 43 to 128 characters from the base64url
// alphabet, which refuses padding, the standard base64 alphabet, and the
// '.'-separated HMAC token that a gateway issued before the client chose the
// token.
//
// spec: §7.1 (Normal Flow)
func TestValidSecretAcceptsOnlyTheBase64URLFormat(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"43 characters", strings.Repeat("a", 43), true},
		{"128 characters", strings.Repeat("Z", 128), true},
		{"full alphabet", "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_", true},
		{"42 characters", strings.Repeat("a", 42), false},
		{"129 characters", strings.Repeat("a", 129), false},
		{"empty", "", false},
		{"dot", strings.Repeat("a", 42) + ".", false},
		{"plus", strings.Repeat("a", 42) + "+", false},
		{"slash", strings.Repeat("a", 42) + "/", false},
		{"padding", strings.Repeat("a", 42) + "=", false},
		{"the HMAC form", "sess_abc.1767225600." + strings.Repeat("0f", 32), false},
	}
	for _, tc := range cases {
		if got := uploadtoken.ValidSecret(tc.in); got != tc.want {
			t.Errorf("%s: ValidSecret = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestValidDigestAcceptsOnlyLowercaseHexOfSixtyFour pins the format of the
// uploadTokenDigest field.
//
// spec: §7.1 (Normal Flow)
func TestValidDigestAcceptsOnlyLowercaseHexOfSixtyFour(t *testing.T) {
	good := strings.Repeat("0123456789abcdef", 4)
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"64 lowercase hex", good, true},
		{"uppercase", strings.ToUpper(good), false},
		{"63 characters", good[:63], false},
		{"65 characters", good + "0", false},
		{"non-hex", strings.Repeat("g", 64), false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		if got := uploadtoken.ValidDigest(tc.in); got != tc.want {
			t.Errorf("%s: ValidDigest = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestSecretDigestIsTheHexSHA256 pins the digest against a known SHA-256.
//
// spec: §7.1 (Normal Flow)
func TestSecretDigestIsTheHexSHA256(t *testing.T) {
	const want = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got := uploadtoken.SecretDigest("hello"); got != want {
		t.Fatalf("SecretDigest(hello) = %s, want %s", got, want)
	}
	if !uploadtoken.ValidDigest(uploadtoken.SecretDigest(strings.Repeat("a", 43))) {
		t.Fatal("a digest does not have the digest format")
	}
}

// TestSecretMatchesOnlyTheRecordedDigest pins the compare: the right token
// matches, another token does not, and an empty recorded digest matches
// nothing.
//
// spec: §7.1 (Normal Flow)
func TestSecretMatchesOnlyTheRecordedDigest(t *testing.T) {
	secret := strings.Repeat("s", 43)
	recorded := uploadtoken.SecretDigest(secret)
	if !uploadtoken.SecretMatches(secret, recorded) {
		t.Error("the right token does not match")
	}
	if uploadtoken.SecretMatches(strings.Repeat("t", 43), recorded) {
		t.Error("another token matches")
	}
	if uploadtoken.SecretMatches(secret, "") || uploadtoken.SecretMatches("", "") {
		t.Error("an empty recorded digest matches")
	}
}
