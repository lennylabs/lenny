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
//   - A Lenny-verified token's chain is its `rch` claim, or its jti when the
//     claim is absent.
//   - An identity-provider token's chain names its issuer and its client:
//     the `iss` with the `azp` claim; without one, the `iss` with the
//     `client_id` claim (RFC 9068); without either, the `iss` with the sorted
//     `aud` values. Every token of one subject from one client therefore
//     shares a chain, so a client that refreshes its IdP token keeps replay.
//     The value is a JSON array of the issuer, the kind of the second
//     element, and the values, so no two kinds or issuers collide.
//   - Any other source has no chain from a token.
//
// spec: §11.5 (Idempotency); §13.3 (Credential Flow) "Rotation chain."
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
