# Decisions: 0196 Move the web playground out of Lenny

## Open decisions

O1 to O7 carry questions P1 to P7 of review 4 ([`evidence/review-4-playground.md`](evidence/review-4-playground.md), "Questions for the owner"); revision 2 restates O1, O2, and O6 so that what v1 ships is plain. O8 was raised by revision 1, and O9 to O15 by the reviews of revision 1. The owner's direction of 2026-12-01, quoted in `review-history.md`, leans toward the recommendations and settles none of them. `change.md` is written on the recommended option of each, and every option is listed with the recommendation first.

- **O1 (review 4 P1, restated). What happens to the playground in v1?**
  - (a) Remove it from Lenny in v1. v1 ships no browser UI. A first-party browser application, shipped as an optional subchart of the umbrella chart and routed at `/playground` on the gateway's host, is recorded as a backlog item after v1 with no owner. This is review 4's option (d) for v1, with its option (c) recorded for later.
  - (b) Remove it and build the separate repository within the v1 program, so v1 ships a browser UI outside Lenny (review 4's (c) with P2 (b)).
  - (c) Keep it embedded in the gateway, with a login the browser performs and no mint (review 4's (b)). It removes the token machinery and keeps the assets, `playground.enabled`, the CSP, a component page, the UI code, its documentation, and its tests in Lenny, and it needs O9's cap as much as a separate application does.
  - (d) Keep it as §27 specifies (review 4's (a)).
  - (e) Remove it and record no backlog item (review 4's (d)).

  **Recommendation: (a).** It removes the playground's authentication system from Lenny under "Keep the core small" in `.claude/rules/design-principles.md`, follows the precedent of the adapters, and keeps v1's scope to Lenny. In v1 it is a removal: no user of v1 gets a browser UI. Blocks: 0196.S2, 0196.S3, and the staged edits. It does not block 0196.S1 (O13).

- **O2 (review 4 P2, restated). Where is the post-v1 application recorded, and who owns it, under O1 (a)?**
  - (a) An entry of "Planned after v1" in `docs/about/status.md`, which "leaves it when a program takes it up". No program or change owns it until then, and "WP-5" of `change.md` records what it needs from Lenny.
  - (b) A change folder drafted now for a later program, holding "WP-5" as its design.

  **Recommendation: (a).** Nothing in v1 depends on the application, and a later program states its scope with the Lenny it then has. Blocks: the "Planned after v1" entry of 0196.S3.

- **O3 (review 4 P3). Does the gateway send CORS headers for browser clients served from another origin?**
  - (a) No. An application routed on the gateway's host shares the API's origin and needs none. A browser application on another origin calls the API through a server of its own, or is routed on the gateway's host.
  - (b) Add `auth.cors.allowedOrigins`, an operator list of origins, on the client API and `/v1/oauth/token`: no credentialed responses, the request headers `Authorization`, `Content-Type`, `Idempotency-Key`, `Last-Event-ID`, and `X-Lenny-Upload-Token`, and the exposed headers `WWW-Authenticate` and `Retry-After`.

  **Recommendation: (a)** for v1, because it adds no setting and no browser application of v1 needs it. "WP-4" in `change.md` explains CORS and states that (b) can be added later without changing anything else. The owner asked on 2026-12-01 whether CORS would be needed after v1 under a first-party repository; the answer is in `review-history.md` and "WP-4". Blocks: the §15.1 **Browser clients.** paragraph of 0196.S3.

- **O4 (review 4 P4). How does a browser application sign in at a tenant that uses a customer identity source of [0149](../0149-tenant-scoping-identity/change.md)?**
  - (a) The application signs in at the deployment's identity source or accepts a pasted bearer. A customer that wants it registers the application's redirect URI at its own provider and configures the client ID in the application.
  - (b) Lenny publishes a public per-tenant login descriptor beside the RFC 9728 document, naming each active source's issuer and `client_id`, which any browser or CLI client reads.

  **Recommendation: (a).** It adds nothing to Lenny. Blocks: nothing in v1; it governs the post-v1 application.

- **O5 (review 4 P5). Does Lenny's release run a browser application's test suite?**
  - (a) No. The application names the oldest Lenny release it supports, as an adapter does (0138 "RO-5" **Versions**), and runs its own suite.
  - (b) Yes, as the adapter conformance kit runs before the umbrella chart pins an adapter version (0138 ROR-8).

  **Recommendation: (a).** The application is a client of the API and holds no protocol contract that Lenny's release keeps. Under (a), and in v1 under O1 (a), Lenny's gate tests no browser-class client: no test reads the event stream with `fetch` from a page or signs in through a browser ("Limits" in `change.md`). Blocks: nothing in v1.

- **O6 (review 4 P6, restated). How does `lenny up` give a browser application a token, once one exists?**
  - (c) The change that takes up the backlog item decides it, with the application in hand.
  - (a) `lenny up` prints a URL whose fragment carries the development bearer, and the development profile enables the application's subchart. The development bearer carries `platform-admin` with no scope (`pkg/embedded/devauth/devauth.go`), so the URL would put an unscoped administrator bearer in the browser's history and in any screenshot or shared link of it; the change that adopts (a) states the bearer's authority and lifetime first.
  - (b) The user pastes the bearer that `lenny token print` prints.

  **Recommendation: (c).** No application exists in v1, and revision 2 moves the `lenny up` commitments of revision 1 to the change that builds one. Blocks: nothing in v1.

- **O7 (review 4 P7). Where does the removal land?**
  - (a) A new change of the v1 program, this one, whose removal step lands before 0138.S4, with a records step that writes its effect into each change that "Edits to other changes" in `change.md` lists.
  - (b) Fold the removal into 0138.S4, which already rewrites the playground's client.

  **Recommendation: (a).** A change covers one topic ("Decisions, planned changes, and the specification in step" in `.claude/rules/working-practices.md`). Review 4's wording of (a) also placed the change before 0149.S2, 0149.S6, and 0149.S7; revision 2 drops those edges, because the records step strips the playground parts of those steps, so they build no playground code in any order, and an edge on 0149.S6 would hold back 0143.S1, 0151.S2, 0149.S7, 0149.S8, and 0123.S1 ("WP-7"). Blocks: the program's `members` edit and the `depends-on` edit of 0138.S4.

- **O8 (revision 1). Which specification page owns the shared browser login of 0149 TS-6?**
  - (a) `BROWSER` (`spec/capabilities/tenancy-and-access/browser-sessions.md`) keeps its code, its summary becomes the browser login that the sign-in proof and the account-link start page use, and PLAY-I7 moves there.
  - (b) `AUTHN` takes the content, `BROWSER` becomes an alias of `AUTHN` in the registry, and PLAY-I7 moves to `AUTHN`.

  **Recommendation: (a).** The login is a mechanism of its own, with its callbacks, its state record, and a bound on anonymous writes, and a page code survives any later reorganization of the folders. Review 5 (the specification's structure) may still move the page, and the code stays valid through an alias. Blocks: the `BROWSER` edits of 0196.S3 and the move of PLAY-I7 in the records step.

- **O9 (review of revision 1). How does the server limit the token a browser application holds?** §13.3 **Recursive-revocation request authorization.** states that every exchange that mints a token accepts only a Lenny-issued `subject_token`, and `verifyExchangeTokens` in `pkg/tokenservice/tokenservice.go` verifies a mint's subject with the Lenny key set alone, which `pkg/tokenservice/caller_idp_test.go` pins. Revision 1's "narrow it at `/v1/oauth/token`" does not exist, so without a cap a browser application holds the identity provider's token with the user's full roles, where the playground's `oidc` mode capped its bearer at 15 minutes and `playground_allowed_scope`.
  - (a) Reuse the audience narrowing of 0138 "RO-4": the application signs in with its own client ID, which the deployer lists as an `audienceAliases` entry of an adapter registration with `audienceRule: resource`, an `operations` list, and a `roleCeiling`. The client API never accepts that alias as a `rest` audience, so the application's tokens act only on requests narrowed to the registration, which the gateway caps. A request is narrowed through an attested adapter hop, the application's own server, or through a `Lenny-Resource` header that an ingress route adds, as 0138 O16 settles. The staged 0138 edit 8 keeps the REST client ID out of the aliases and states that an alias is never a `rest` audience.
  - (b) A protocol-neutral self-narrowing exchange on `/v1/oauth/token` that accepts an identity provider's token as subject only when the caller is the subject and the result is strictly narrower, recorded in `issued_tokens`. It changes a §13.3 rule, so the token models change first under "Formal models first".
  - (c) Keep no cap, and state the regression.

  **Recommendation: (a).** It adds no rule to Lenny: the gateway already caps narrowed requests, and the registration is operator configuration. It makes the application's server or an ingress route part of the deployment. Blocks: the §15.1 **Browser clients.** paragraph of 0196.S3, the staged 0138 edit 8, and the post-v1 application.

- **O10 (review of revision 1). Which HTML may be served on the gateway's origin?** 0138 **Same-origin browser rules [design]** states that an adapter on the gateway's origin serves no HTML, because a script on that origin acts with the authority of every user who opens the page. A browser application routed at `/playground` serves HTML there.
  - (a) §15.1 **Browser clients.** states that a deployer routes on the gateway's origin only an application it trusts with the authority of every user who opens it, and that the route serving it sets `Content-Security-Policy` with `frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: same-origin` itself, starting from the directives of §27.7. 0138's rule stays a requirement on every other subchart that serves HTML; the staged 0138 edit 13 says so.
  - (b) A browser application lives on its own host and reaches the client API through the credential-less CORS of O3 (b).

  **Recommendation: (a).** A first-party application has the trust of the project's own code, and the route's headers hold whatever the application sends. Blocks: the §15.1 **Browser clients.** paragraph of 0196.S3 and the staged 0138 edit 13.

- **O11 (review of revision 1). What happens to the WebSocket bearer carrier `pkg/gateway/api/wsbearer`?** Its `doc.go` cites `GWAPI, PLAY`; §27.3.1 alone specifies the `lenny.bearer.*` sub-protocol carrier; `cmd/lenny-gateway/httpsurface.go` installs it on the whole gateway; and 0138.S6 removes it with the WebSocket.
  - (a) Delete it in 0196.S3, because the playground's browser page is its only user, and stage the matching 0138.S6 edit.
  - (b) Keep it until 0138.S6, and move its statement from §27.3.1 to the `GWAPI` page in 0196.S3.

  **Recommendation: (a).** A non-browser client sets `Authorization` on the upgrade, so the carrier has no other user, and keeping it needs a specification statement written only to be removed. Blocks: the `wsbearer` rows of 0196.S3 and the staged 0138 edit 29.

- **O12 (review of revision 1). What form does §27 take after the removal?** "Successor stubs" in `spec/conventions.md` keeps a numbered heading while any section citation points at it, and 113 tracked files outside the playground's own cite `§27`.
  - (a) Keep §27 and each of its subsection headings as a full successor stub whose list names the `BROWSER` page, and record in the change that the rest was removed by change 0196.
  - (b) Repoint or remove every citation of §27 in 0196.S3, and remove the headings.

  **Recommendation: (a).** Most citing files are deleted or edited by 0196.S3 anyway, and a stub keeps every remaining citation resolving through `specshift ref lookup`. Blocks: the §27 row of 0196.S3.

- **O13 (review of revision 1). May 0196.S1 run before the other decisions, and where is the model rebuild owned?** 0196.S1 rebuilds `tests/formal/tokens` to the token rules as built before it removes the playground operation, and "Formal models first" wants the models current before the design is recorded as decided. Revision 1's O1 blocked every step, which leaves no step the owner can rule ready under `changes/README.md`. Review 1's question Q8 (a) asks for the same rebuild before 0142 and 0149.
  - (a) O1's blocks exclude 0196.S1, and the owner rules 0196.S1 ready while the change is `Draft`: removing an operation only removes behaviors, and the rebuild to the rules as built is a debt that exists without this change. 0196.S1 owns the rebuild, and 0142 and 0149 link to it (staged edits).
  - (b) 0196.S1 waits for O1, and review 1 Q8 owns the rebuild in a change of its own.

  **Recommendation: (a).** It records the rebuild in one place ("Maintenance" in `.claude/rules/working-practices.md`) and lets the owner decide O1 on models that match the rules. Blocks: 0196.S1.

- **O14 (review of revision 1). Who owns AUTHZ-I1?** [0195](../0195-retire-lenny-ops/change.md) states that "AZ-3 and change 0196 own" the scope-spelling disagreement that AUTHZ-I1 records. The program's "Reading the program" asks that members that disagree record the conflict as an open decision on both; this change stages the matching edit for 0195.
  - (a) Split it: 0196.S3 removes the domains `runtimes` and `pools` and edits the issue's evidence, and the disagreement between §25.1 and §15.1 stays with AZ-3 (review 3 Q9).
  - (b) 0196.S3 also settles the spelling of every domain in §25.1 and §15.1.

  **Recommendation: (a).** The spelling of the other domains is unrelated to the playground, and AZ-3 decides the narrowing model it belongs to. Blocks: the AUTHZ-I1 row of 0196.S3.

- **O15 (review of revision 1). What stops a browser-held identity provider token at logout and at user invalidation?** The §13.3 recursive-revocation request accepts an upstream ID token as its `subject_token` and records it revoked, so a logout can revoke the held token. §11.4's hard disable and full revoke do not stop such a token on most routes: `requireActiveUser` runs on create, create-and-start, derive, and replay alone (`pkg/gateway/core/session/sessionserver/user_gate.go`), and `pkg/auth/authmw` reads no user row. The gap exists today for every client that presents an identity provider's token.
  - (a) "WP-3" and "WP-5" state the revocation at logout, "Limits" states the §11.4 gap, and "Issues to file" files it as an AUTHN issue.
  - (b) This change adds a §11.4 level check to the auth middleware for tokens with no `issued_tokens` row.

  **Recommendation: (a).** The gap does not come from the removal, and its fix touches every client and the auth middleware's read path, which an issue scopes better than this change. Blocks: nothing in 0196's steps.

## Decisions

None. The owner's direction of 2026-12-01 asks for a draft and an adversarial review before any other change is edited, and settles no question; `review-history.md` records it.
