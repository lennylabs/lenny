// SPDX-License-Identifier: MIT

package jwt

import (
	"encoding/json"
	"slices"

	"github.com/lennylabs/lenny/pkg/auth"
)

// ChainOf returns the rotation chain of a verified token under the source
// of the verifier that accepted it, or the empty string when the token has
// none.
//
//   - A Lenny-verified token: the `rch` claim, falling back to the jti.
//   - An identity-provider token's chain names its issuer and its client:
//     the `iss` with the claim that Claims.ClientIDClaim names, when the
//     operator configured one and the token carries it as a non-empty
//     string; otherwise the `iss` with the `azp` claim; without one, the
//     `iss` with the `client_id` claim (RFC 9068); without either, the `iss`
//     with the sorted `aud` values. Every token of one subject from one client therefore
//     shares a chain, so a client that refreshes its IdP token keeps replay.
//     The value is a JSON array of the issuer, the name of the claim the
//     client came from (`aud` for the audiences), and the values, so no two
//     claims or issuers collide. A configured claim named `azp` or
//     `client_id` yields the chain of the fallback of the same name.
//   - Any other source has no chain from a token.
//
// spec: §11.5 (Idempotency); §13.3 (Credential Flow) "Rotation chain."; §10.2 (Authentication) "Client claim of an identity-provider token."
func ChainOf(c Claims, src auth.PrincipalSource) string {
	switch src {
	case auth.SourceLenny:
		if c.RotationChain != "" {
			return c.RotationChain
		}
		return c.JWTID
	case auth.SourceIdP:
		return idpChain(c)
	default:
		return ""
	}
}

// idpChain encodes the issuer and client of an identity-provider token.
func idpChain(c Claims) string {
	var parts []string
	switch {
	case rawClaimString(c, c.ClientIDClaim) != "":
		parts = []string{c.Issuer, c.ClientIDClaim, rawClaimString(c, c.ClientIDClaim)}
	case c.ClaimString("azp") != "":
		parts = []string{c.Issuer, "azp", c.ClaimString("azp")}
	case c.ClaimString("client_id") != "":
		parts = []string{c.Issuer, "client_id", c.ClaimString("client_id")}
	default:
		aud := slices.Clone(c.Audience)
		slices.Sort(aud)
		parts = append([]string{c.Issuer, "aud"}, aud...)
	}
	out, err := json.Marshal(parts)
	if err != nil {
		// A slice of strings always encodes.
		return ""
	}
	return string(out)
}

// rawClaimString returns the string value of the claim named name in the
// token's payload as the identity provider signed it, or the empty string
// when name is empty, the payload lacks the claim, or its value is not a
// string. It reads the raw payload rather than ClaimString, whose typed fields
// hold values the verifier wrappers rewrite (the tenant that
// TenantClaimVerifier resolves from auth.tenantIdClaim, the claims the
// boundary normalization clears), so the configured client claim names the
// value the token carries.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token."
func rawClaimString(c Claims, name string) string {
	if name == "" {
		return ""
	}
	raw, ok := c.Extras[name]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}
