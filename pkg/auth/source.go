// SPDX-License-Identifier: MIT

package auth

// PrincipalSource names the verifier path that authenticated a principal.
// The verifier that accepts a credential sets it, and nothing derives it
// from the claims a credential carries, because a token an identity
// provider signed can carry any payload. The §11.5 idempotency record scope
// names it, which keeps a session-bound Lenny token's records apart from
// the records a pod writes through its platform tools.
//
// spec: §11.5 (Idempotency)
type PrincipalSource string

const (
	// SourceLenny is a token the Lenny verifier key set verified.
	SourceLenny PrincipalSource = "lenny"
	// SourceIdP is a token an identity provider's key verified: the
	// deployer's upstream IdP, or the development install's embedded one.
	SourceIdP PrincipalSource = "idp"
	// SourceAgent is the caller of a platform tool that a session's pod
	// invokes over LNK-GWCONTROL, with no client credential.
	SourceAgent PrincipalSource = "agent"
	// SourceService is a platform service account's token, which the
	// service-identity resolver admitted.
	SourceService PrincipalSource = "service"
	// SourceDev is the development header path, which authenticates
	// nothing.
	SourceDev PrincipalSource = "dev"
)
