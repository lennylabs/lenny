// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/lennylabs/lenny/pkg/auth/jwt"
	"github.com/lennylabs/lenny/pkg/gateway/replica/gatewaymetrics"
	"github.com/lennylabs/lenny/pkg/kms"
	"github.com/lennylabs/lenny/pkg/kms/providerflags"
	"github.com/lennylabs/lenny/pkg/signingkeys"
	signingkeyspg "github.com/lennylabs/lenny/pkg/signingkeys/pgstore"
	"github.com/lennylabs/lenny/pkg/tenancy/tenantstore"
	tenantpg "github.com/lennylabs/lenny/pkg/tenancy/tenantstore/pgstore"
	"github.com/lennylabs/lenny/pkg/uploadtoken"
)

// buildTokenSigningStores constructs the §4 / §17.5 KMS provider; the §7.1
// shared uploadToken signing-key ring, issuer, and verifier; its breaker
// observer; the §10.2 JWT key set and the shared remote signer; and the
// §10.2 bearer verifier, recording each on the accumulator. It is an
// extracted per-concern step of buildStores. uploadTokenLifetime is the
// configured maxCreatedStateTimeoutSeconds, from which the ring derives how
// long a replaced upload-token key keeps verifying.
//
// spec: §4.1 gateway subsystem seams; §7.1 uploadToken; §10.2
// (Authentication) verifiers and signing topology; §4 KMS provider.
func (w *gatewayWiring) buildTokenSigningStores(tenants tenantstore.Store, uploadTokenLifetime time.Duration) {
	f := w.f
	devMode := f.devMode
	kmsOpts := f.kmsOpts
	bearerExpectedIssuer := f.bearerExpectedIssuer
	bearerExpectedAudiences := f.bearerExpectedAudiences
	bearerTrustHMACKeyFile := f.bearerTrustHMACKeyFile
	// ----- §4 KMS provider -----
	// The §4 / §12.9 envelope-encryption KEK seam and the §10.2 remote
	// signing seam. The gateway wraps the §4.9 connector-credential DEKs
	// through this provider and signs every Lenny-issued JWT it mints
	// with its platform:jwt-signing key. --kms-provider selects local |
	// aws | gcp | azure; `local` is rejected when --environment=prod.
	// spec: F-4.3.11, F-10.2.11, F-17.5.2.
	kmsProvider, err := providerflags.Resolve(context.Background(), *kmsOpts)
	if err != nil {
		log.Fatalf("lenny-gateway: kms provider: %v", err)
	}
	log.Printf("lenny-gateway: §4 KMS provider = %s (environment=%s)",
		kmsOpts.Provider, kmsOpts.Environment)

	// spec: §12.8 — now that the KMS provider is resolved, wire it
	// into the Postgres tenant store so the §12.8 erasure_salt is
	// envelope-encrypted at rest (the store is built before the provider is
	// resolved, so the injection is deferred to here). F-12.8.5.
	if tps, ok := tenants.(*tenantpg.Store); ok {
		tps.SetSaltKMS(kmsProvider)
	}

	// ----- §10.2 Shared signer and key set -----
	// spec: §10.2 (Authentication) "Signing topology", "Verifier key set
	// and rotation"; §4.3 — the gateway mints the impersonation bearers,
	// the §17.6 admin credential, and the playground bearers in process,
	// with the same platform:jwt-signing key the Token Service signs with.
	// The key set is loaded once at startup, and a process that cannot
	// load it does not start.
	//
	// The signer goes through the §10.2 JWTSigner circuit breaker. More
	// than 3 consecutive hard Sign failures inside a 30s window trip it
	// open; later Sign calls short-circuit to ErrSigningUnavailable until
	// the cooldown elapses, and each mint site maps the refusal to 503
	// KMS_SIGNING_UNAVAILABLE. The observer is wired to gatewaymetrics
	// after gatewaymetrics.New() so the breaker can push the
	// signing-error counter and circuit-state gauge. Verification goes
	// through the key set, which holds public keys only and never calls
	// the KMS, so it does not gate on the breaker. F-10.2.6.
	kmsBreakerObs := &kmsBreakerObserver{}
	keySet, jwtSigner, err := jwt.LoadSigning(context.Background(), kmsProvider, kmsOpts.AliasToKey, kmsBreakerObs)
	if err != nil {
		log.Fatalf("lenny-gateway: §10.2 JWT key set: %v", err)
	}
	log.Printf("lenny-gateway: §10.2 JWT key set loaded (%d key(s), signing kid %s)",
		keySet.Len(), keySet.Signing().KeyID)

	// ----- §7.1 uploadToken shared signing keys -----
	// The issuer, the verifier, and the idempotency redactor read the
	// upload-token purpose's keys in platform_signing_keys, which every
	// replica loads, so the replicas agree on every token. The ring is opened after the KMS
	// provider that unwraps the keys and after the JWT key set, so a KMS
	// that cannot be reached is reported as the key-set load failure, and a
	// replica that cannot load the upload-token keys does not start. The
	// verifier carries no consumed tracker: the session core reads the
	// consumed mark on the session row.
	uploadKeyRing := w.openUploadTokenKeyRing(kmsProvider, kmsOpts.EphemeralKEK(), uploadTokenLifetime)
	uploadKeys := uploadtoken.NewSharedKeys(uploadKeyRing)
	uploadIssuer := uploadtoken.NewIssuer(uploadKeys, nil)
	uploadVerifier := uploadtoken.NewVerifier(uploadKeys, nil, nil)

	// ----- §10.2 Bearer verifier -----
	// The key set verifies every Lenny-issued token, whichever replica
	// or Token Service replica signed it. A production install runs with
	// that single verifier. §17.4 Embedded Mode additionally trusts the
	// embedded OIDC provider's HMAC key: when --bearer-trust-hmac-key-file
	// points at a key file, the gateway loads it and accepts tokens
	// signed with it alongside Lenny-issued tokens through a
	// jwt.MultiVerifier. The key set stays the primary member, so its
	// rejection reason is surfaced when neither member accepts a token.
	var bearerVerifier jwt.Verifier = keySet
	if *bearerTrustHMACKeyFile != "" {
		// spec: §10.2. The HMAC trust member is the dev-mode embedded
		// OIDC hook; the spec is explicit that the dev HMAC backend
		// "must never be used in production deployments".
		// --bearer-trust-hmac-key-file has no production use case.
		// Refuse to load it when --dev-mode is off so a misconfigured
		// chart fails closed at startup instead of silently widening the
		// trust set. F-10.2.13.
		if !*devMode {
			log.Fatalf("lenny-gateway: --bearer-trust-hmac-key-file requires --dev-mode (§10.2: the dev HMAC backend must never be used in production)")
		}
		trusted, err := jwt.LoadHMACKeyFile(*bearerTrustHMACKeyFile)
		if err != nil {
			log.Fatalf("lenny-gateway: --bearer-trust-hmac-key-file: %v", err)
		}
		// spec: §17.4 — "the embedded OIDC provider refuses any
		// audience claim not matching dev.local; the gateway rejects
		// externally-issued tokens." The embedded provider's own Verify
		// enforces the audience, but the gateway accepts the embedded key
		// directly and would otherwise honor any aud claim signed under it.
		// Wrap the embedded-key verifier in a ClaimChecker pinned to the
		// embedded OIDC audience (dev.local) so a foreign-audience token,
		// even one validly signed by the trusted key, is refused at the
		// gateway. The key-set member is unaffected. F-17.4.16.
		bearerVerifier = embeddedBearerVerifier(keySet, trusted, idpClaims(f))
		log.Printf("lenny-gateway: trusting an additional HMAC bearer key from %s (kid %s); embedded tokens must carry aud=dev.local",
			*bearerTrustHMACKeyFile, trusted.KeyID())
	}
	// spec: §10.2 — wrap the Lenny-issued member so the standard auth
	// chain enforces iss / aud alongside signature / exp / nbf when an
	// operator configures the expected values. An unset flag skips
	// the corresponding check so dev deployments retain their existing
	// posture. The upstream IdP member joins after this wrap, because it
	// checks its own iss and aud against auth.oidc.issuerUrl and
	// auth.oidc.clientId.
	expectedAuds := splitCSV(*bearerExpectedAudiences)
	if *bearerExpectedIssuer != "" || len(expectedAuds) > 0 {
		log.Printf("lenny-gateway: §10.2 bearer iss/aud enforced iss=%q audiences=%v",
			*bearerExpectedIssuer, expectedAuds)
	}
	idpVerifier := buildIdPVerifier(f)
	bearerVerifier = composeBearerVerifier(bearerVerifier, jwt.ExpectedClaims{
		Issuer:    *bearerExpectedIssuer,
		Audiences: expectedAuds,
	}, idpVerifier, idpClaims(f))
	// spec: §4.1 — record the §7.1 uploadToken, §4 KMS, and §10.2 / §10.3
	// signing and verification surfaces on the accumulator for the
	// credential-assignment step and the run loop.
	w.uploadKeys = uploadKeys
	w.uploadIssuer = uploadIssuer
	w.uploadVerifier = uploadVerifier
	w.uploadKeyRing = uploadKeyRing
	w.kmsProvider = kmsProvider
	w.kmsBreakerObs = kmsBreakerObs
	w.jwtKeySet = keySet
	w.jwtSigner = jwtSigner
	w.bearerVerifier = bearerVerifier
	w.idpVerifier = idpVerifier
	w.expectedAuds = expectedAuds
}

// openUploadTokenKeyRing opens the §7.1 shared signing-key ring of the
// upload-token purpose over platform_signing_keys when Postgres is
// configured and the KMS key-encryption key outlives the process, and over
// an in-process store otherwise. Without Postgres there is no table to
// share. With the local KMS provider and no master key file, each process
// draws its own key-encryption key, so no other process, and no later run
// of this one, could unwrap a key it stored, and a stored key would stop
// every later start. Either way tokens verify only on this process. A
// ring that cannot be opened, including one whose publish lead is not
// longer than its refresh interval, stops the process. The ring's stale
// bound is the overlap window, and its policy derives a replaced key's
// verification time from the overlap window and uploadTokenLifetime
// (signingkeys.UploadTokenVerificationTime).
//
// spec: §7.1 (Normal Flow), §12.3 (Postgres HA Requirements)
func (w *gatewayWiring) openUploadTokenKeyRing(provider kms.Provider, ephemeralKEK bool, uploadTokenLifetime time.Duration) *signingkeys.Ring {
	f := w.f
	var store signingkeys.Store
	switch {
	case w.pgPool != nil && !ephemeralKEK:
		pg, err := signingkeyspg.New(w.pgPool)
		if err != nil {
			log.Fatalf("lenny-gateway: §7.1 upload-token signing-key store: %v", err)
		}
		store = pg
	case w.pgPool != nil:
		store = signingkeys.NewMemoryStore()
		log.Printf("lenny-gateway: §7.1 upload-token signing keys held in memory (local KMS provider without --kms-master-key-file); tokens verify only on this process")
	default:
		store = signingkeys.NewMemoryStore()
		log.Printf("lenny-gateway: §7.1 upload-token signing keys held in memory (no --postgres-dsn); tokens verify only on this process")
	}
	sealer, err := signingkeys.NewEnvelopeSealer(provider, signingkeys.AliasUploadTokenSigning)
	if err != nil {
		log.Fatalf("lenny-gateway: §7.1 upload-token signing-key sealer: %v", err)
	}
	policy := signingkeys.UploadTokenPolicy(*f.uploadTokenKeyRotationInterval, uploadtoken.DefaultOverlapWindow, uploadTokenLifetime)
	ring, err := signingkeys.Open(context.Background(), policy, store, sealer, signingkeys.Options{
		RefreshInterval: *f.signingKeyRefreshInterval,
		PublishLead:     *f.signingKeyPublishLead,
		StaleAfter:      uploadtoken.DefaultOverlapWindow,
	})
	if err != nil {
		log.Fatalf("lenny-gateway: §7.1 upload-token signing keys: %v", err)
	}
	log.Printf("lenny-gateway: §7.1 upload-token signing keys loaded (refresh %s, publish lead %s, rotation %s, replaced key verifies for %s)",
		ring.RefreshInterval(), *f.signingKeyPublishLead, *f.uploadTokenKeyRotationInterval, policy.VerifyFor)
	return ring
}

// uploadTokenLifetime returns the lifetime an issued upload token carries
// for --max-created-state-timeout-seconds: the configured seconds, or
// uploadtoken.DefaultTTL when the value is not positive, as the session
// server's issuer applies it. The ring derives a replaced key's
// verification time from this value, so it must be the lifetime tokens
// actually carry.
//
// spec: §7.1 (Normal Flow)
func uploadTokenLifetime(maxCreatedStateSeconds int) time.Duration {
	if maxCreatedStateSeconds <= 0 {
		return uploadtoken.DefaultTTL
	}
	return time.Duration(maxCreatedStateSeconds) * time.Second
}

// kmsBreakerObserver routes the §10.2 JWTSigner breaker
// transitions and signing failures onto gatewaymetrics so the §16.5
// KMSSigningUnavailable alert reads them. The metrics pointer is wired
// in after gatewaymetrics.New() returns; pre-wire calls are no-ops.
// spec: §10.2. F-10.2.6.
type kmsBreakerObserver struct {
	mu sync.Mutex
	m  *gatewaymetrics.Metrics
}

func (o *kmsBreakerObserver) SetMetrics(m *gatewaymetrics.Metrics) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.m = m
}

func (o *kmsBreakerObserver) metrics() *gatewaymetrics.Metrics {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.m
}

func (o *kmsBreakerObserver) OnSigningFailure() {
	if m := o.metrics(); m != nil {
		m.RecordKMSSigningError("inner")
	}
}

func (o *kmsBreakerObserver) OnRejected() {
	if m := o.metrics(); m != nil {
		m.RecordKMSSigningError("rejected")
	}
}

// OnOutcome counts the sign request on
// lenny_jwt_sign_requests_total{component="gateway",outcome}.
// spec: §16.1 (JWT sign requests).
func (o *kmsBreakerObserver) OnOutcome(outcome string) {
	if m := o.metrics(); m != nil {
		m.RecordJWTSignRequest(jwt.SignComponentGateway, outcome)
	}
}

func (o *kmsBreakerObserver) OnCircuitOpen() {
	if m := o.metrics(); m != nil {
		m.SetKMSSigningCircuitState(2)
	}
}

func (o *kmsBreakerObserver) OnCircuitClosed() {
	if m := o.metrics(); m != nil {
		m.SetKMSSigningCircuitState(0)
	}
}

// splitCSV splits a comma-separated flag value into a trimmed,
// non-empty slice. An empty input yields a nil slice.
// embeddedOIDCAudience is the only audience the §17.4 embedded OIDC
// provider issues. It mirrors pkg/embedded/oidc.Audience; the gateway
// keeps the literal local so the production binary does not link the
// embedded dev-only provider. spec: §17.4.
const embeddedOIDCAudience = "dev.local"

// embeddedBearerVerifier composes the §17.4 Embedded Mode bearer
// verifier: the key-set member (primary) first, unwrapped, so a
// Lenny-issued token keeps its own `tenant_id`, then the embedded OIDC
// member, which reads the configured tenant claim. The key-set member's
// rejection reason is surfaced when neither accepts a token.
// spec: §10.2 (Authentication: `tenant_id` extraction), §17.4.
func embeddedBearerVerifier(primary, trusted jwt.Verifier, claims idpClaimNames) jwt.Verifier {
	return jwt.NewMultiVerifier(primary, embeddedHMACVerifier(trusted, claims))
}

// idpClaimNames are the operator-configured claim names the gateway reads
// from a token an identity-provider key verified: the tenant claim
// (auth.tenantIdClaim) and the client claim (auth.oidc.clientIdClaim, empty
// when unset).
type idpClaimNames struct {
	tenant string
	client string
}

// idpClaims reads the identity-provider claim names from the gateway flags.
func idpClaims(f *gatewayFlags) idpClaimNames {
	return idpClaimNames{tenant: *f.tenantIDClaim, client: *f.oidcClientIDClaim}
}

// wrapIdPMember wraps a verifier of identity-provider tokens with the
// operator-configured claim names: the client claim the rotation chain reads
// (jwt.ClientClaimVerifier) and the tenant claim (jwt.TenantClaimVerifier).
// The Lenny key-set member is never wrapped, because both settings name
// claims of an identity-provider token.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token."
func wrapIdPMember(idp jwt.Verifier, claims idpClaimNames) jwt.Verifier {
	return jwt.NewTenantClaimVerifier(jwt.NewClientClaimVerifier(idp, claims.client), claims.tenant)
}

// embeddedHMACVerifier wraps the trusted embedded OIDC HMAC verifier so
// the gateway refuses any token whose aud claim is not the embedded
// provider's audience, even when the signature is valid. §17.4
// requires the gateway to reject foreign-audience tokens; the embedded
// provider's own Verify enforces this, but the gateway trusts the key
// directly and must apply the same check on its side. F-17.4.16.
//
// The embedded provider is an identity provider, so a token its key
// verified takes its tenant from the configured tenant claim
// (--tenant-id-claim) through jwt.TenantClaimVerifier. The key-set
// member of the bearer verifier is not wrapped: a Lenny-issued token
// resolves from its own `tenant_id`. spec: §10.2 (Authentication:
// `tenant_id` extraction).
//
// The member is normalized and reports the idp principal source as the
// upstream IdP member does (jwt.IdPMember), so a token from the embedded
// key carries no act or rch claim to the principal and files its §11.5
// idempotency records under the issuer and client it names.
// spec: §11.5 (Idempotency)
func embeddedHMACVerifier(trusted jwt.Verifier, claims idpClaimNames) jwt.Verifier {
	return wrapIdPMember(jwt.IdPMember(jwt.NewClaimChecker(trusted, jwt.ExpectedClaims{
		Audiences: []string{embeddedOIDCAudience},
	})), claims)
}

// buildIdPVerifier returns the §10.2 verifier of bearers the deployer's
// upstream OIDC identity provider issues, or nil when the gateway has no
// IdP to trust. It needs both §10.3 OIDC keys: the issuer names the
// discovery document and the expected `iss`, and the client id is the
// audience every IdP token must carry. Outside dev mode the startup
// validation already requires both; in dev mode an issuer without a
// client id cannot be audience-checked, so the gateway trusts no IdP and
// says so.
//
// spec: §10.2 (Authentication) the Client → Gateway boundary and the
// `user_bearer` type; §10.3 (Gateway startup configuration validation)
// `auth.oidc.issuerUrl` and `auth.oidc.clientId`.
func buildIdPVerifier(f *gatewayFlags) jwt.Verifier {
	issuer := strings.TrimSpace(*f.oidcIssuerURL)
	clientID := strings.TrimSpace(*f.oidcClientID)
	if issuer == "" {
		return nil
	}
	if clientID == "" {
		log.Printf("lenny-gateway: §10.2 --oidc-issuer-url is set without --oidc-client-id; IdP-issued bearers are refused because their audience cannot be checked")
		return nil
	}
	v, err := jwt.NewOIDCVerifier(jwt.OIDCConfig{
		IssuerURL:          issuer,
		Audience:           clientID,
		KeyRefreshInterval: *f.oidcJWKSRefreshInterval,
		MinRefetchInterval: *f.oidcJWKSMinRefetchInterval,
		FetchTimeout:       *f.oidcFetchTimeout,
	})
	if err != nil {
		log.Fatalf("lenny-gateway: §10.2 OIDC verifier: %v", err)
	}
	log.Printf("lenny-gateway: §10.2 trusting IdP-issued bearers from %s (aud %s)", issuer, clientID)
	return v
}

// composeBearerVerifier assembles the §10.2 bearer verifier from the
// Lenny-issued member (the key set, joined by the §17.4 embedded key when
// the dev trust hook is set), the optional operator iss / aud check on
// that member, and the optional upstream IdP member. The Lenny-issued
// member is tried first, so its rejection reason is the one surfaced when
// no member accepts a token. The IdP member takes its tenant from
// auth.tenantIdClaim, because a token an IdP key verified resolves its
// tenant from the configured claim.
//
// spec: §10.2 (Authentication) the Client → Gateway boundary, "`tenant_id`
// extraction", and "Verifier key set and rotation".
func composeBearerVerifier(lenny jwt.Verifier, expected jwt.ExpectedClaims, idp jwt.Verifier, claims idpClaimNames) jwt.Verifier {
	if expected.Issuer != "" || len(expected.Audiences) > 0 {
		lenny = jwt.NewClaimChecker(lenny, expected)
	}
	if idp == nil {
		return lenny
	}
	return jwt.NewMultiVerifier(lenny, wrapIdPMember(idp, claims))
}
