// SPDX-License-Identifier: MIT

package mcptools

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/lennylabs/lenny/pkg/gateway/platformtools/mcp"
)

// defaultUploadTokenLifetime is the §7.1 default upload token lifetime
// (maxCreatedStateTimeoutSeconds, 300 s), used when Deps.UploadTokenTTL is
// unset.
const defaultUploadTokenLifetime = 300 * time.Second

// uploadSecretBytes is the number of random bytes of an upload token the
// edge lenny/create_session tool generates: 32, the §7.1 minimum, which
// encode as 43 base64url characters.
const uploadSecretBytes = 32

// uploadSecrets keeps the upload tokens that the edge lenny/create_session
// tool generated, in this replica's memory, keyed by tenant and session,
// until each token's expiry. lenny/upload_files and lenny/finalize_workspace
// present the kept token, so no tool result carries it. A call that reaches
// another replica, or this replica after a restart, finds no token and is
// refused by the gateway with UPLOAD_TOKEN_INVALID. The edge client tools
// leave the gateway with change 0138; until then this is the least
// machinery that keeps them working (change 0182, decision 8).
//
// spec: §7.1 (uploadToken format and security properties) Upload phase;
// §15.2 (MCP API)
type uploadSecrets struct {
	mu    sync.Mutex
	now   func() time.Time
	ttl   time.Duration
	byKey map[uploadSecretKey]keptSecret
}

// uploadSecretKey names one session in one tenant.
type uploadSecretKey struct{ tenant, session string }

// keptSecret is an upload token and the instant after which the gateway
// refuses it.
type keptSecret struct {
	secret  string
	expires time.Time
}

// newUploadSecrets returns an empty keeper whose tokens expire ttl after
// they are kept, or after the default lifetime when ttl is not positive.
func newUploadSecrets(now func() time.Time, ttl time.Duration) *uploadSecrets {
	if ttl <= 0 {
		ttl = defaultUploadTokenLifetime
	}
	return &uploadSecrets{now: now, ttl: ttl, byKey: map[uploadSecretKey]keptSecret{}}
}

// put keeps secret for the session and drops every expired token.
func (k *uploadSecrets) put(tenant, session, secret string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	for key, kept := range k.byKey {
		if now.After(kept.expires) {
			delete(k.byKey, key)
		}
	}
	k.byKey[uploadSecretKey{tenant, session}] = keptSecret{secret: secret, expires: now.Add(k.ttl)}
}

// get returns the token kept for the session, or "" when none is kept or
// it has expired.
func (k *uploadSecrets) get(tenant, session string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	kept, ok := k.byKey[uploadSecretKey{tenant, session}]
	if !ok || k.now().After(kept.expires) {
		return ""
	}
	return kept.secret
}

// newUploadSecret draws a §7.1 upload token: 32 bytes from crypto/rand,
// base64url without padding, and returns it with its digest, the lowercase
// hexadecimal SHA-256 of its ASCII bytes.
//
// spec: §7.1 (uploadToken format and security properties) Format and Digest
func newUploadSecret() (secret, digest string, err error) {
	var b [uploadSecretBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generate upload token: %w", err)
	}
	secret = base64.RawURLEncoding.EncodeToString(b[:])
	sum := sha256.Sum256([]byte(secret))
	return secret, hex.EncodeToString(sum[:]), nil
}

// withUploadDigest returns the lenny/create_session arguments with
// uploadTokenDigest set to digest. Arguments that are not a JSON object are
// refused with VALIDATION_ERROR. The MCP server has already refused
// arguments that carry the field.
func withUploadDigest(args json.RawMessage, digest string) (json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if len(args) > 0 && string(args) != "null" {
		if err := json.Unmarshal(args, &m); err != nil {
			return nil, errInvalidArgs(err)
		}
	}
	d, err := json.Marshal(digest)
	if err != nil {
		return nil, mcp.NewToolError("INTERNAL_ERROR", "encode upload token digest: "+err.Error(), nil)
	}
	m["uploadTokenDigest"] = d
	out, err := json.Marshal(m)
	if err != nil {
		return nil, mcp.NewToolError("INTERNAL_ERROR", "encode create arguments: "+err.Error(), nil)
	}
	return out, nil
}

// uploadTokenHeader returns the X-Lenny-Upload-Token header carrying the
// token kept for the session, or no header when none is kept, so the REST
// handler refuses the request with UPLOAD_TOKEN_INVALID.
func uploadTokenHeader(secrets *uploadSecrets, tenant, session string) map[string]string {
	if tok := secrets.get(tenant, session); tok != "" {
		return map[string]string{"X-Lenny-Upload-Token": tok}
	}
	return nil
}
