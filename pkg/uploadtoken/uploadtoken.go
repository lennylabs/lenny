// SPDX-License-Identifier: MIT

// Package uploadtoken holds the §7.1 upload token helpers.
//
// The upload token is a secret the client generates for one session
// (secret.go): the gateway checks its format (ValidSecret) and the format of
// the digest a creating request sends (ValidDigest), and compares the digest
// of a presented token with the digest the session row records
// (SecretMatches). The gateway mints no upload token and holds no key for
// one. The session row records the digest, the expiry, and the consumed
// mark, and the session core refuses a token with one of the sentinel
// errors below.
//
// **Secret-credential handling — gateway side.** Per §7.1 the upload token
// is a secret credential: clients MUST NOT log it, embed it in URLs, or
// include it in client-side error reports. The gateway receives the token
// only in the X-Lenny-Upload-Token header of an upload or a finalize,
// returns it in no response, and stores only the digest the client sent at
// creation. A verify failure logs the §15.1 error code, never the token.
package uploadtoken

import (
	"errors"
	"time"
)

// DefaultTTL is the §7.1 default upload phase lifetime: 300 s, matching
// `maxCreatedStateTimeoutSeconds`.
const DefaultTTL = 5 * time.Minute

// Sentinel errors. The gateway maps each to its §15.1 / §7.1 error code.
var (
	// ErrInvalid corresponds to `401 UPLOAD_TOKEN_INVALID`: a missing
	// row, a session with no upload phase, a malformed token, or a token
	// whose digest the row does not record.
	ErrInvalid = errors.New("uploadtoken: invalid token")

	// ErrExpired corresponds to `401 UPLOAD_TOKEN_EXPIRED`.
	ErrExpired = errors.New("uploadtoken: token expired")

	// ErrConsumed corresponds to `410 UPLOAD_TOKEN_CONSUMED`.
	ErrConsumed = errors.New("uploadtoken: token already consumed")
)
