// SPDX-License-Identifier: MIT

package uploadtoken

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
)

// The §7.1 bounds of a client-chosen upload token: 43 characters encode
// 32 random bytes as base64url without padding, the least a client
// generates, and 128 is the longest token the gateway accepts.
const (
	MinSecretLen = 43
	MaxSecretLen = 128
)

// DigestLen is the length of an upload token digest: the lowercase
// hexadecimal SHA-256 of the token.
const DigestLen = 64

// ValidSecret reports whether s has the §7.1 format of an upload token:
// between MinSecretLen and MaxSecretLen bytes, each a letter, a digit, '-',
// or '_'. The HMAC tokens that earlier gateway versions issued contain '.',
// so ValidSecret refuses every one of them.
//
// spec: §7.1 (uploadToken format and security properties)
func ValidSecret(s string) bool {
	if len(s) < MinSecretLen || len(s) > MaxSecretLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isBase64URL(s[i]) {
			return false
		}
	}
	return true
}

// ValidDigest reports whether d has the §7.1 format of an upload token
// digest: 64 lowercase hexadecimal characters.
//
// spec: §7.1 (uploadToken format and security properties)
func ValidDigest(d string) bool {
	if len(d) != DigestLen {
		return false
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// SecretDigest returns the §7.1 digest of an upload token: the lowercase
// hexadecimal SHA-256 of its ASCII bytes.
//
// spec: §7.1 (uploadToken format and security properties)
func SecretDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// SecretMatches reports whether the digest of secret equals recorded, in
// time independent of where the two differ. It always hashes secret, so a
// request whose recorded digest is empty takes the same work, and an empty
// recorded digest matches nothing.
//
// spec: §7.1 (uploadToken format and security properties)
func SecretMatches(secret, recorded string) bool {
	presented := SecretDigest(secret)
	eq := subtle.ConstantTimeCompare([]byte(presented), []byte(recorded)) == 1
	return eq && recorded != ""
}

// isBase64URL reports whether c is in the base64url alphabet.
func isBase64URL(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
}
