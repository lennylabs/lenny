// SPDX-License-Identifier: MIT

package jwt_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/lennylabs/lenny/pkg/auth"
	"github.com/lennylabs/lenny/pkg/auth/jwt"
)

// TestChainOfReadsTheConfiguredClientClaimFirst checks the client of an
// identity-provider token's chain under a configured client claim: the named
// claim ahead of azp and client_id; a token without it, or with an empty or
// non-string value, falls back to azp, then client_id, then the sorted aud;
// and a Lenny-issued token ignores the setting.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token."; §11.5 (Idempotency)
func TestChainOfReadsTheConfiguredClientClaimFirst(t *testing.T) {
	const iss = "https://idp.example"
	idp := func(extras map[string]any) jwt.Claims {
		raw := make(map[string]json.RawMessage, len(extras))
		for k, v := range extras {
			b, _ := json.Marshal(v)
			raw[k] = b
		}
		return jwt.Claims{Issuer: iss, Audience: []string{"b-app", "a-app"}, Extras: raw, ClientIDClaim: "cid"}
	}
	cases := []struct {
		name string
		c    jwt.Claims
		src  auth.PrincipalSource
		want string
	}{
		{"claim ahead of azp", idp(map[string]any{"cid": "app-a", "azp": "cli", "client_id": "svc"}), auth.SourceIdP, `["https://idp.example","cid","app-a"]`},
		{"absent claim falls back to azp", idp(map[string]any{"azp": "cli", "client_id": "svc"}), auth.SourceIdP, `["https://idp.example","azp","cli"]`},
		{"absent claim falls back to client_id", idp(map[string]any{"client_id": "svc"}), auth.SourceIdP, `["https://idp.example","client_id","svc"]`},
		{"absent claim falls back to aud", idp(nil), auth.SourceIdP, `["https://idp.example","aud","a-app","b-app"]`},
		{"empty claim falls back", idp(map[string]any{"cid": "", "azp": "cli"}), auth.SourceIdP, `["https://idp.example","azp","cli"]`},
		{"non-string claim falls back", idp(map[string]any{"cid": []string{"x"}, "azp": "cli"}), auth.SourceIdP, `["https://idp.example","azp","cli"]`},
		{"claim read from the payload, not the rewritten tenant", func() jwt.Claims {
			c := idp(map[string]any{"tenant_id": "from-token"})
			c.ClientIDClaim, c.TenantID = "tenant_id", "rewritten"
			return c
		}(), auth.SourceIdP, `["https://idp.example","tenant_id","from-token"]`},
		{"typed field without a payload claim falls back", func() jwt.Claims {
			c := idp(map[string]any{"azp": "cli"})
			c.ClientIDClaim, c.Scope = "scope", "set-by-typed-field"
			return c
		}(), auth.SourceIdP, `["https://idp.example","azp","cli"]`},
		{"lenny token ignores the claim", jwt.Claims{JWTID: "j1", RotationChain: "c1", ClientIDClaim: "cid"}, auth.SourceLenny, "c1"},
	}
	for _, c := range cases {
		if got := jwt.ChainOf(c.c, c.src); got != c.want {
			t.Errorf("%s: chain %q, want %q", c.name, got, c.want)
		}
	}
	// Two client applications of one subject with equal audiences get two
	// chains once the claim is configured, and one chain without it.
	a, b := idp(map[string]any{"cid": "app-a"}), idp(map[string]any{"cid": "app-b"})
	if jwt.ChainOf(a, auth.SourceIdP) == jwt.ChainOf(b, auth.SourceIdP) {
		t.Error("two client applications share a chain under the configured claim")
	}
	a.ClientIDClaim, b.ClientIDClaim = "", ""
	if jwt.ChainOf(a, auth.SourceIdP) != jwt.ChainOf(b, auth.SourceIdP) {
		t.Error("without the setting, the audience fallback gives two client applications two chains")
	}
}

// fixedVerifier returns fixed claims, or a fixed error, and reports the idp
// source.
type fixedVerifier struct {
	c   jwt.Claims
	err error
}

func (f fixedVerifier) Verify(string) (jwt.Claims, error) { return f.c, f.err }

func (f fixedVerifier) VerifySource(tok string) (jwt.Claims, auth.PrincipalSource, error) {
	c, err := f.Verify(tok)
	if err != nil {
		return jwt.Claims{}, "", err
	}
	return c, auth.SourceIdP, nil
}

// TestClientClaimVerifierRecordsTheConfiguredName checks the wrapper: an
// unset or whitespace-only name returns the inner verifier, a set name is
// recorded trimmed on the claims through Verify and VerifySource with the
// inner source kept, and an inner refusal passes through with no claims and
// no source.
//
// spec: §10.2 (Authentication) "Client claim of an identity-provider token."
func TestClientClaimVerifierRecordsTheConfiguredName(t *testing.T) {
	inner := &fixedVerifier{c: jwt.Claims{Subject: "alice"}}
	for _, unset := range []string{"", "  "} {
		if v := jwt.NewClientClaimVerifier(inner, unset); v != jwt.Verifier(inner) {
			t.Errorf("name %q: wrapper %T, want the inner verifier", unset, v)
		}
	}
	v := jwt.NewClientClaimVerifier(inner, " cid ")
	c, err := v.Verify("tok")
	if err != nil || c.ClientIDClaim != "cid" || c.Subject != "alice" {
		t.Errorf("Verify: claims %+v err %v, want subject alice and client claim cid", c, err)
	}
	c, src, err := jwt.VerifyWithSource(v, "tok")
	if err != nil || c.ClientIDClaim != "cid" || src != auth.SourceIdP {
		t.Errorf("VerifySource: claim %q source %q err %v, want cid idp", c.ClientIDClaim, src, err)
	}

	refused := jwt.NewClientClaimVerifier(fixedVerifier{err: errors.New("bad signature")}, "cid")
	if c, err := refused.Verify("tok"); err == nil || c.ClientIDClaim != "" {
		t.Errorf("Verify of a refused token: claim %q err %v, want an error and no claims", c.ClientIDClaim, err)
	}
	if c, src, err := jwt.VerifyWithSource(refused, "tok"); err == nil || src != "" || c.ClientIDClaim != "" {
		t.Errorf("VerifySource of a refused token: claim %q source %q err %v, want an error", c.ClientIDClaim, src, err)
	}
	defer func() {
		if recover() == nil {
			t.Error("a nil inner verifier does not panic")
		}
	}()
	jwt.NewClientClaimVerifier(nil, "cid")
}
