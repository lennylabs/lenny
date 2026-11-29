// SPDX-License-Identifier: MIT

// Package storedcredential holds the name rule the static and contract
// tests of stored idempotent responses share: a JSON field whose name marks
// it as a credential, which no response the gateway stores may carry.
//
// The package is test wiring that decides no platform behavior, so it
// carries no specification annotation.
package storedcredential

import (
	"encoding/json"
	"strings"
)

// credentialSuffixes are the endings, compared without case and without
// underscores and hyphens, of a JSON field name that names a credential. A
// bare "tokens" or "key" is left out, because names such as inputTokens and
// idempotencyKey count or name something else.
var credentialSuffixes = []string{
	"token", "secret", "password", "apikey", "credential",
	"secretkey", "accesskey", "privatekey", "signingkey", "sdkkey",
	"credentials", "secrets", "passwords",
}

// capabilityURLNames are the JSON field names, compared without case, of a
// URL that grants access by its possession.
var capabilityURLNames = []string{"signedurl", "presignedurl", "uploadurl", "downloadurl", "capabilityurl"}

// IsCredentialName reports whether name, a JSON field name, names a
// credential: compared without case and without underscores and hyphens, it
// ends in one of credentialSuffixes, or it is the name of a capability URL.
func IsCredentialName(name string) bool {
	n := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(name))
	for _, s := range credentialSuffixes {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	for _, c := range capabilityURLNames {
		if n == c {
			return true
		}
	}
	return false
}

// CredentialKeys returns the JSON object keys of raw, at any depth, that
// IsCredentialName matches, including the keys of a JSON document held in a
// string value, as an MCP tool result's text content holds one. A body that
// is not JSON has none.
func CredentialKeys(raw []byte) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	walk(v, &out)
	return out
}

func walk(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if IsCredentialName(k) {
				*out = append(*out, k)
			}
			walk(child, out)
		}
	case []any:
		for _, child := range x {
			walk(child, out)
		}
	case string:
		t := strings.TrimSpace(x)
		if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			*out = append(*out, CredentialKeys([]byte(t))...)
		}
	}
}
