// SPDX-License-Identifier: MIT

package auth

// PrincipalSource names the verifier path that authenticated a principal.
// The verifier that accepts a credential sets it, and nothing derives it
// from the claims a credential carries, because a token an identity
// provider signed can carry any payload. The §11.5 idempotency record scope
// pairs it with the principal's rotation chain, so two sources never share
// a chain value.
//
// spec: §11.5 (Idempotency)
type PrincipalSource string

const (
	// SourceLenny is a token the Lenny verifier key set verified.
	SourceLenny PrincipalSource = "lenny"
	// SourceIdP is a token the keys of the upstream identity provider, or
	// of the embedded OIDC provider of the development install, verified.
	SourceIdP PrincipalSource = "idp"
	// SourceAgent is a platform tool call from a session's pod over
	// LNK-GWCONTROL, which presents no client credential.
	SourceAgent PrincipalSource = "agent"
	// SourceService is a platform service account's token, which the
	// service-identity resolver admitted.
	SourceService PrincipalSource = "service"
	// SourceDev is the development header path, which authenticates
	// nothing.
	SourceDev PrincipalSource = "dev"
)
