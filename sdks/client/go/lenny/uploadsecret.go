// SPDX-License-Identifier: MIT

package lenny

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
)

// MinUploadSecretSeedBytes is the shortest seed WithUploadSecretSeed
// accepts.
const MinUploadSecretSeedBytes = 32

// uploadSecretInfo is the HKDF info prefix of the seeded derivation. The
// idempotency key follows it after one zero byte.
const uploadSecretInfo = "lenny/upload-secret/v1"

// uploadSecretBytes is the number of random or derived bytes the SDK
// encodes as an upload token, which gives 43 base64url characters.
const uploadSecretBytes = 32

// NewUploadSecret returns a random upload token: 32 bytes from the
// operating system's cryptographic random source, encoded as base64url
// without padding. Client.CreateSession calls it when the request carries
// no seed; a caller that drives the REST API by hand calls it directly.
//
// spec: §7.1 (Normal Flow) — the upload token's format.
func NewUploadSecret() (string, error) {
	b := make([]byte, uploadSecretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("lenny: draw upload token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// DeriveUploadSecret returns the upload token derived from seed and an
// idempotency key: the base64url encoding, without padding, of the
// 32-byte HKDF-SHA256 (RFC 5869) output with seed as the input keying
// material, no salt, and as info the bytes of "lenny/upload-secret/v1",
// one zero byte, and the idempotency key. A retry with the same seed and
// key derives the same token, so it sends the same create body. It
// refuses a seed shorter than MinUploadSecretSeedBytes and an empty key.
//
// spec: §7.1 (Normal Flow) — a client persists the token, or a seed from
// which it derives the same token, with the idempotency key.
func DeriveUploadSecret(seed []byte, idempotencyKey string) (string, error) {
	if len(seed) < MinUploadSecretSeedBytes {
		return "", fmt.Errorf("lenny: upload secret seed is %d bytes, want at least %d", len(seed), MinUploadSecretSeedBytes)
	}
	if idempotencyKey == "" {
		return "", errors.New("lenny: an upload secret seed requires an idempotency key")
	}
	info := make([]byte, 0, len(uploadSecretInfo)+1+len(idempotencyKey))
	info = append(info, uploadSecretInfo...)
	info = append(info, 0)
	info = append(info, idempotencyKey...)
	key, err := hkdf.Key(sha256.New, seed, nil, string(info), uploadSecretBytes)
	if err != nil {
		return "", fmt.Errorf("lenny: derive upload token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(key), nil
}

// UploadTokenDigest returns the lowercase hexadecimal SHA-256 of an
// upload token's bytes, the value a create request sends as
// uploadTokenDigest.
//
// spec: §7.1 (Normal Flow) — the upload token's digest.
func UploadTokenDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// uploadSecretFor returns the upload token of a create call: the token
// derived from the request's seed and idempotency key when a seed is set,
// and a random token otherwise. A seed without an idempotency key is
// refused before any request.
func uploadSecretFor(ro requestOptions) (string, error) {
	if ro.uploadSecretSeed != nil {
		return DeriveUploadSecret(ro.uploadSecretSeed, ro.idempotencyKey)
	}
	return NewUploadSecret()
}
