---
id: APICONV-I12
status: open
kind: spec-defect
severity: low
requirements: []
---

# IdP tokens that name the client in neither azp nor client_id share a rotation chain across client applications

## Specification

§11.5 Idempotency, **Record scope.**: the chain of an `idp` token is its `iss` with its `azp` claim; when it has none, its `iss` with its `client_id` claim (RFC 9068); when it has neither, its `iss` with its `aud` values in sorted order.

## Evidence

- `idpChain` in `pkg/auth/jwt/chain.go` implements the three fallbacks.
- The security review of steps 0178.S3 and 0178.S4 reports that some identity providers name the client in another claim, citing `cid` in Okta access tokens and `appid` in Entra ID v1 tokens; this was not checked against the providers' documentation.
- Such a token falls to the audience fallback, so every client application of one subject whose tokens carry the same audiences shares one chain.

## Gap

Another client application of the user that knows the key and the body receives the user's stored response, including a create response's restored `uploadToken`. §11.5 states the shared scope only for tokens "that name the same client, or that name none and carry the same audiences".

## Suggested resolution

Open decision O10 of change 0178: an operator setting naming the client claim, read ahead of `azp` and `client_id`, or a stated limit in §11.5 and the documentation.
