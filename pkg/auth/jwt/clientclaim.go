// SPDX-License-Identifier: MIT

package jwt

import (
	"strings"

	"github.com/lennylabs/lenny/pkg/auth"
)

// ClientClaimVerifier is a Verifier wrapper that records the
// operator-configured client claim (`auth.oidc.clientIdClaim`, the gateway's
// --oidc-client-id-claim flag) on every token an identity-provider key
// verified. ChainOf reads the named claim ahead of `azp` and `client_id` when
// it computes the rotation chain of an `idp` principal, so an identity
// provider that names the client in another claim gives each client
// application a record scope of its own.
//
// The gateway wraps only its identity-provider members, never the Lenny key
// set, because the setting names a claim of an identity-provider token. The
// wrapper records the claim's name rather than its value, and leaves a token
// that lacks the claim accepted: the claim affects only the record scope, and
// ChainOf falls back to `azp`, `client_id`, and `aud` for such a token.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token.";
// §11.5 (Idempotency) "Record scope."
type ClientClaimVerifier struct {
	inner Verifier
	claim string
}

// NewClientClaimVerifier returns a Verifier that delegates to inner and, on
// success, records claim as the client claim of the verified token. An empty
// or whitespace-only claim name is the unset setting, and inner is returned
// unchanged.
func NewClientClaimVerifier(inner Verifier, claim string) Verifier {
	if inner == nil {
		panic("jwt: NewClientClaimVerifier: inner verifier is nil")
	}
	claim = strings.TrimSpace(claim)
	if claim == "" {
		return inner
	}
	return &ClientClaimVerifier{inner: inner, claim: claim}
}

// Verify implements the Verifier interface.
func (v *ClientClaimVerifier) Verify(token string) (Claims, error) {
	claims, err := v.inner.Verify(token)
	if err != nil {
		return Claims{}, err
	}
	claims.ClientIDClaim = v.claim
	return claims, nil
}

// VerifySource implements SourceVerifier: the inner verifier's source, with
// the client claim recorded.
func (v *ClientClaimVerifier) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	claims, src, err := VerifyWithSource(v.inner, token)
	if err != nil {
		return Claims{}, "", err
	}
	claims.ClientIDClaim = v.claim
	return claims, src, nil
}

var _ SourceVerifier = (*ClientClaimVerifier)(nil)
