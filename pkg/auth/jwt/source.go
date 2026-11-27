// SPDX-License-Identifier: MIT

package jwt

import (
	"github.com/lennylabs/lenny/pkg/auth"
)

// SourceVerifier is a Verifier that also reports the principal source of
// the tokens it accepts: the key set reports auth.SourceLenny, the OIDC
// verifier auth.SourceIdP, and a verifier that wraps or composes others
// reports the source of the member that accepted the token. The auth
// middleware records the source on the principal, so the source follows
// the verifier path rather than any claim the token carries.
//
// spec: §11.5 (Idempotency)
type SourceVerifier interface {
	Verifier
	// VerifySource verifies token as Verify does and also returns the
	// source of the verifier that accepted it.
	VerifySource(token string) (Claims, auth.PrincipalSource, error)
}

// VerifyWithSource verifies token with v and returns the source v reports.
// A verifier that reports no source yields the empty source, which carries
// no rotation chain, so a keyed request on it is refused rather than filed
// under a guessed value.
//
// spec: §11.5 (Idempotency)
func VerifyWithSource(v Verifier, token string) (Claims, auth.PrincipalSource, error) {
	if sv, ok := v.(SourceVerifier); ok {
		return sv.VerifySource(token)
	}
	c, err := v.Verify(token)
	return c, "", err
}

// Tagged returns a verifier that verifies with inner and reports source for
// every token inner accepts. The gateway tags a member whose own type does
// not fix its source, such as the HMAC verifier of the development install's
// embedded OIDC provider.
func Tagged(inner Verifier, source auth.PrincipalSource) SourceVerifier {
	if inner == nil {
		panic("jwt: Tagged: inner verifier is nil")
	}
	return &taggedVerifier{inner: inner, source: source}
}

type taggedVerifier struct {
	inner  Verifier
	source auth.PrincipalSource
}

// Verify implements Verifier.
func (t *taggedVerifier) Verify(token string) (Claims, error) {
	return t.inner.Verify(token)
}

// VerifySource implements SourceVerifier.
func (t *taggedVerifier) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	c, err := t.inner.Verify(token)
	if err != nil {
		return Claims{}, "", err
	}
	return c, t.source, nil
}

// VerifySource implements SourceVerifier: every token the key set accepts
// is a Lenny-issued token.
func (k *KeySet) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	c, err := k.Verify(token)
	if err != nil {
		return Claims{}, "", err
	}
	return c, auth.SourceLenny, nil
}

// VerifySource implements SourceVerifier: every token the OIDC verifier
// accepts is an identity-provider token.
func (v *OIDCVerifier) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	c, err := v.Verify(token)
	if err != nil {
		return Claims{}, "", err
	}
	return c, auth.SourceIdP, nil
}

// VerifySource implements SourceVerifier: the source of the first member
// that accepts the token, with Verify's error rule when none does.
func (v *MultiVerifier) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	var firstErr error
	for _, m := range v.members {
		claims, src, err := VerifyWithSource(m, token)
		if err == nil {
			return claims, src, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return Claims{}, "", firstErr
}

// VerifySource implements SourceVerifier: the inner verifier's source for a
// token that also passes the expected-claim checks.
func (c *ClaimChecker) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	claims, src, err := VerifyWithSource(c.inner, token)
	if err != nil {
		return Claims{}, "", err
	}
	claims, err = c.check(claims)
	if err != nil {
		return Claims{}, "", err
	}
	return claims, src, nil
}

// VerifySource implements SourceVerifier: the inner verifier's source, with
// the tenant read from the configured claim.
func (v *TenantClaimVerifier) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	claims, src, err := VerifyWithSource(v.inner, token)
	if err != nil {
		return Claims{}, "", err
	}
	claims.TenantID = claims.ClaimString(v.claim)
	return claims, src, nil
}

var (
	_ SourceVerifier = (*KeySet)(nil)
	_ SourceVerifier = (*OIDCVerifier)(nil)
	_ SourceVerifier = (*MultiVerifier)(nil)
	_ SourceVerifier = (*ClaimChecker)(nil)
	_ SourceVerifier = (*TenantClaimVerifier)(nil)
)

// IdPMember returns a verifier for a member that trusts an identity
// provider's key directly, such as the HMAC key of the development install's
// embedded OIDC provider: it verifies with inner, applies the boundary
// normalization the OIDC verifier applies, and reports auth.SourceIdP, so a
// token from that key reaches the principal exactly as an upstream IdP token
// does, without an `act` or `rch` claim.
//
// spec: §10.2 (Authentication) "JWT claims" `user_bearer`; §11.5 (Idempotency)
func IdPMember(inner Verifier) SourceVerifier {
	if inner == nil {
		panic("jwt: IdPMember: inner verifier is nil")
	}
	return &idpMember{inner: inner}
}

type idpMember struct{ inner Verifier }

// Verify implements Verifier.
func (m *idpMember) Verify(token string) (Claims, error) {
	c, err := m.inner.Verify(token)
	if err != nil {
		return Claims{}, err
	}
	return normalizeUserBearer(c), nil
}

// VerifySource implements SourceVerifier.
func (m *idpMember) VerifySource(token string) (Claims, auth.PrincipalSource, error) {
	c, err := m.Verify(token)
	if err != nil {
		return Claims{}, "", err
	}
	return c, auth.SourceIdP, nil
}
