# Decisions: 0196 Move the web playground out of Lenny

## Open decisions

The second adversarial review, of revision 3 (reviewers G, S, and A; `review-history.md`, revision 4), found that parts of decisions 9, 10, 12, 13, and 15 do not hold as written. Each question names the decision it would amend. The owner answered O16, O18, and O19 on 2026-12-02 (decisions 16 to 18); O17 stays open, and `change.md` is written on its recommended option.

- **O17. Where the token-model rebuild lands (amends decision 13; A-M5, G-M5, G-M4).** The 0167 copy of `tests/formal/tokens` was never committed and the 0168 fixes were never modelled, so the rebuild that 0196.S1 owns under decision 13 is new modelling that can produce counterexamples. "Formal models first" wants the runs before the design is decided, review 1 Q8 placed the rebuild after review 3, and about 22 base runs in series take several hours under the workstation lock.
  - (a) Move the rebuild to a change of its own, the pre-existing token-model debt, linked from review 1 Q8, 0142, and 0149. Record the owner's exception that 0196 is decided before those runs, because removing an operation only removes behaviors; a counterexample in a rule 0196 touches reopens 0196. 0196.S1 keeps the playground's removal from the rebuilt Alloy model and from the TLA+ model.
  - (b) Keep the rebuild in 0196.S1 and return 0196 to `Draft` until 0196.S1 reports.

  Under either option the rerun list is completed as "WP-8" of `change.md` states. **Recommendation: (a).** The debt does not come from the playground, and one place owns it. Blocks: 0196.S1 and the staged "Validation owed" items of 0142 and 0149.

## Decisions

1. **What happens to the playground in v1 (O1, review 4 P1) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". Lenny removes the playground in v1 and ships no browser UI in v1; a first-party browser application, shipped as an optional subchart of the umbrella chart and routed at `/playground` on the gateway's host, is recorded as a backlog item after v1. This is review 4's option (d) for v1 with its option (c) recorded for later. "WP-1" and "WP-5" state it.
2. **Where the post-v1 application is recorded and who owns it (O2, review 4 P2) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". An entry of "Planned after v1" in `docs/about/status.md`, staged in `change.md` under "The backlog item (decision 2)" and written by 0196.S3. No program or change owns it until a program takes it up, which removes it from that list; "WP-5" records what it needs from Lenny.
3. **CORS for browser clients on another origin (O3, review 4 P3) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". The gateway sends no CORS headers in v1 ("WP-4"). The owner's earlier question, "please elaborate. Would this be needed after v1 under a first-party repo design?", and its answer are in `review-history.md`.
4. **Sign-in at a tenant on a customer identity source (O4, review 4 P4) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". A browser application signs in at the deployment's identity source or accepts a pasted bearer; a customer registers the application's redirect URI at its own provider. Lenny adds nothing.
5. **Lenny's release and a browser application's suite (O5, review 4 P5) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". Lenny's release runs no suite of a browser application, which names the oldest Lenny release it supports. Lenny's gate tests no browser-class client ("Limits").
6. **How `lenny up` gives a browser application a token (O6, review 4 P6) (2026-12-01).** Option (c), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". The change that takes up the backlog item decides it, with the application in hand; the development bearer carries `platform-admin` with no scope, which that change weighs first.
7. **Where the removal lands (O7, review 4 P7) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". This change joins the v1 program; its removal step 0196.S3 lands before 0138.S4, which depends on it, and 0149.S2, 0149.S6, and 0149.S7 take no edge ("WP-7").
8. **The page that owns the shared browser login (O8) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". `BROWSER` keeps its code and owns the shared browser login of 0149 TS-6; PLAY-I7 moves there as BROWSER-I1 and stays planned in 0149.S6 ("WP-2").
9. **The cap on a browser application's token (O9) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". A browser application signs in with its own client ID, which the deployer lists as an `audienceAliases` entry of a 0138 adapter registration with `audienceRule: resource`, an `operations` list, and a `roleCeiling`; the client API never accepts that alias as a `rest` audience ("WP-4"). Open decision O16 would amend this decision.
10. **HTML served on the gateway's origin (O10) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". §15.1 **Browser clients.** states that a deployer routes on the gateway's origin only an application it trusts with the authority of every user who opens it, and that the route sets the page's security headers; 0138's no-HTML rule stays for every other subchart ("WP-6"). Open decision O16 would amend this decision.
11. **The WebSocket bearer carrier (O11) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". 0196.S3 deletes `pkg/gateway/api/wsbearer`, and the staged 0138 edit 29 removes it from 0138.S6.
12. **The form of §27 after the removal (O12) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". §27 and each of its subsection headings stay as full successor stubs naming the `BROWSER` page ("WP-1"). Open decision O18 would amend this decision.
13. **0196.S1 before the other decisions, and the owner of the model rebuild (O13) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". The owner rules 0196.S1 ready (its `ruled-ready` field), and 0196.S1 owns the rebuild of `tests/formal/tokens` to the token rules as built, to which 0142 and 0149 link ("WP-8"). Open decision O17 would amend this decision.
14. **Who owns AUTHZ-I1 (O14) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". 0196.S3 removes the domains `runtimes` and `pools` and edits the issue's evidence; the disagreement between §25.1 and §15.1 stays with AZ-3 of review 3 ("WP-7").
15. **Logout and user invalidation of a browser-held token (O15) (2026-12-01).** Option (a), in the owner's words "0196: go with all your recommendations. Adversarially review the change again". "WP-3" and "WP-5" state the revocation of the held token through the recursive-revocation request, "Limits" states the §11.4 gap, and an AUTHN issue is listed under "Issues to file". Open decision O16 would amend this decision.
16. **v1 states only the removal for browser clients (O16, 2026-12-02; amends decisions 9, 10, and 15).** Option (a), in the owner's words "O16: ok": 0196.S3 is cut back to the removal. §15.1 **Browser clients.** states only what holds in v1: Lenny offers no browser client and no server-side cap for one; a browser application holds an identity provider's token with the user's authority; the deployer does not register a browser application under the REST client `auth.oidc.clientId`. The design of decisions 9, 10, and 15 moves into design notes of the post-v1 backlog item, with every defect the second review found, so the change that takes it up starts from them. Rejected: keeping the statements with staged 0138 edits (b), and keeping them with the limits stated (c).
17. **A removed-section stub for §27 (O18, 2026-12-02; amends decision 12).** Option (a), in the owner's words "O18: ok": 0196.S3 adds a removed-section form to "Successor stubs" in `spec/conventions.md` and to `specshift ref stub`, which names the change that removed the content and lists no successor, and writes it at §27.1, §27.2, and §27.4 to §27.10; §27, §27.3, and §27.3.1 become moved stubs naming `BROWSER`. Rejected: a removal record with no stub text (b).
18. **v1 onboarding through the CLI waits for a working `lenny up` (O19, 2026-12-02).** Option (a), in the owner's words "O19: ok": the onboarding pages of 0196.S2 depend on the change that fixes the `lenny up` defects (review 6 question S1, not yet framed), recorded as a stated condition until that change exists; 0196.S2 adds `lenny runtime describe <name>`, which prints the options schema; and the TypeScript and Python client SDK gaps are listed under "Issues to file". Rejected: keeping 0196.S2 as revision 3 stated it with the gap under "Limits" (b).

### Settled open decisions O1 to O15

The owner answered O1 to O15 in chat on 2026-12-01 with one answer, "0196: go with all your recommendations. Adversarially review the change again". Each entry keeps its options and its recommendation as the record, as revision 2 of the change framed them, and states the answer. O1 to O7 carry questions P1 to P7 of review 4 ([`evidence/review-4-playground.md`](evidence/review-4-playground.md)); O8 was raised by revision 1, and O9 to O15 by the reviews of revision 1.

**O1 (review 4 P1, restated). What happens to the playground in v1? Settled 2026-12-01: (a) (decision 1).**
- (a) Remove it from Lenny in v1. v1 ships no browser UI. A first-party browser application, shipped as an optional subchart of the umbrella chart and routed at `/playground` on the gateway's host, is recorded as a backlog item after v1 with no owner. This is review 4's option (d) for v1, with its option (c) recorded for later.
- (b) Remove it and build the separate repository within the v1 program, so v1 ships a browser UI outside Lenny (review 4's (c) with P2 (b)).
- (c) Keep it embedded in the gateway, with a login the browser performs and no mint (review 4's (b)). It removes the token machinery and keeps the assets, `playground.enabled`, the CSP, a component page, the UI code, its documentation, and its tests in Lenny, and it needs O9's cap as much as a separate application does.
- (d) Keep it as §27 specifies (review 4's (a)).
- (e) Remove it and record no backlog item (review 4's (d)).

Recommendation: (a). It removes the playground's authentication system from Lenny under "Keep the core small" in `.claude/rules/design-principles.md`, follows the precedent of the adapters, and keeps v1's scope to Lenny. In v1 it is a removal: no user of v1 gets a browser UI. Blocks: 0196.S2, 0196.S3, and the staged edits. It does not block 0196.S1 (O13).

**O2 (review 4 P2, restated). Where is the post-v1 application recorded, and who owns it, under O1 (a)? Settled 2026-12-01: (a) (decision 2).**
- (a) An entry of "Planned after v1" in `docs/about/status.md`, which "leaves it when a program takes it up". No program or change owns it until then, and "WP-5" of `change.md` records what it needs from Lenny.
- (b) A change folder drafted now for a later program, holding "WP-5" as its design.

Recommendation: (a). Nothing in v1 depends on the application, and a later program states its scope with the Lenny it then has. Blocks: the "Planned after v1" entry of 0196.S3.

**O3 (review 4 P3). Does the gateway send CORS headers for browser clients served from another origin? Settled 2026-12-01: (a) (decision 3).**
- (a) No. An application routed on the gateway's host shares the API's origin and needs none. A browser application on another origin calls the API through a server of its own, or is routed on the gateway's host.
- (b) Add `auth.cors.allowedOrigins`, an operator list of origins, on the client API and `/v1/oauth/token`: no credentialed responses, the request headers `Authorization`, `Content-Type`, `Idempotency-Key`, `Last-Event-ID`, and `X-Lenny-Upload-Token`, and the exposed headers `WWW-Authenticate` and `Retry-After`.

Recommendation: (a) for v1, because it adds no setting and no browser application of v1 needs it. "WP-4" in `change.md` explains CORS and states that (b) can be added later without changing anything else. The owner asked on 2026-12-01 whether CORS would be needed after v1 under a first-party repository; the answer is in `review-history.md` and "WP-4". Blocks: the §15.1 **Browser clients.** paragraph of 0196.S3.

**O4 (review 4 P4). How does a browser application sign in at a tenant that uses a customer identity source of [0149](../0149-tenant-scoping-identity/change.md)? Settled 2026-12-01: (a) (decision 4).**
- (a) The application signs in at the deployment's identity source or accepts a pasted bearer. A customer that wants it registers the application's redirect URI at its own provider and configures the client ID in the application.
- (b) Lenny publishes a public per-tenant login descriptor beside the RFC 9728 document, naming each active source's issuer and `client_id`, which any browser or CLI client reads.

Recommendation: (a). It adds nothing to Lenny. Blocks: nothing in v1; it governs the post-v1 application.

**O5 (review 4 P5). Does Lenny's release run a browser application's test suite? Settled 2026-12-01: (a) (decision 5).**
- (a) No. The application names the oldest Lenny release it supports, as an adapter does (0138 "RO-5" **Versions**), and runs its own suite.
- (b) Yes, as the adapter conformance kit runs before the umbrella chart pins an adapter version (0138 ROR-8).

Recommendation: (a). The application is a client of the API and holds no protocol contract that Lenny's release keeps. Under (a), and in v1 under O1 (a), Lenny's gate tests no browser-class client: no test reads the event stream with `fetch` from a page or signs in through a browser ("Limits" in `change.md`). Blocks: nothing in v1.

**O6 (review 4 P6, restated). How does `lenny up` give a browser application a token, once one exists? Settled 2026-12-01: (c) (decision 6).**
- (c) The change that takes up the backlog item decides it, with the application in hand.
- (a) `lenny up` prints a URL whose fragment carries the development bearer, and the development profile enables the application's subchart. The development bearer carries `platform-admin` with no scope (`pkg/embedded/devauth/devauth.go`), so the URL would put an unscoped administrator bearer in the browser's history and in any screenshot or shared link of it; the change that adopts (a) states the bearer's authority and lifetime first.
- (b) The user pastes the bearer that `lenny token print` prints.

Recommendation: (c). No application exists in v1, and revision 2 moves the `lenny up` commitments of revision 1 to the change that builds one. Blocks: nothing in v1.

**O7 (review 4 P7). Where does the removal land? Settled 2026-12-01: (a) (decision 7).**
- (a) A new change of the v1 program, this one, whose removal step lands before 0138.S4, with a records step that writes its effect into each change that "Edits to other changes" in `change.md` lists.
- (b) Fold the removal into 0138.S4, which already rewrites the playground's client.

Recommendation: (a). A change covers one topic ("Decisions, planned changes, and the specification in step" in `.claude/rules/working-practices.md`). Review 4's wording of (a) also placed the change before 0149.S2, 0149.S6, and 0149.S7; revision 2 drops those edges, because the records step strips the playground parts of those steps, so they build no playground code in any order, and an edge on 0149.S6 would hold back 0143.S1, 0151.S2, 0149.S7, 0149.S8, and 0123.S1 ("WP-7"). Blocks: the program's `members` edit and the `depends-on` edit of 0138.S4.

**O8 (revision 1). Which specification page owns the shared browser login of 0149 TS-6? Settled 2026-12-01: (a) (decision 8).**
- (a) `BROWSER` (`spec/capabilities/tenancy-and-access/browser-sessions.md`) keeps its code, its summary becomes the browser login that the sign-in proof and the account-link start page use, and PLAY-I7 moves there.
- (b) `AUTHN` takes the content, `BROWSER` becomes an alias of `AUTHN` in the registry, and PLAY-I7 moves to `AUTHN`.

Recommendation: (a). The login is a mechanism of its own, with its callbacks, its state record, and a bound on anonymous writes, and a page code survives any later reorganization of the folders. Review 5 (the specification's structure) may still move the page, and the code stays valid through an alias. Blocks: the `BROWSER` edits of 0196.S3 and the move of PLAY-I7 in the records step.

**O9 (review of revision 1). How does the server limit the token a browser application holds? Settled 2026-12-01: (a) (decision 9).** §13.3 **Recursive-revocation request authorization.** states that every exchange that mints a token accepts only a Lenny-issued `subject_token`, and `verifyExchangeTokens` in `pkg/tokenservice/tokenservice.go` verifies a mint's subject with the Lenny key set alone, which `pkg/tokenservice/caller_idp_test.go` pins. Revision 1's "narrow it at `/v1/oauth/token`" does not exist, so without a cap a browser application holds the identity provider's token with the user's full roles, where the playground's `oidc` mode capped its bearer at 15 minutes and `playground_allowed_scope`.
- (a) Reuse the audience narrowing of 0138 "RO-4": the application signs in with its own client ID, which the deployer lists as an `audienceAliases` entry of an adapter registration with `audienceRule: resource`, an `operations` list, and a `roleCeiling`. The client API never accepts that alias as a `rest` audience, so the application's tokens act only on requests narrowed to the registration, which the gateway caps. A request is narrowed through an attested adapter hop, the application's own server, or through a `Lenny-Resource` header that an ingress route adds, as 0138 O16 settles. The staged 0138 edit 8 keeps the REST client ID out of the aliases and states that an alias is never a `rest` audience.
- (b) A protocol-neutral self-narrowing exchange on `/v1/oauth/token` that accepts an identity provider's token as subject only when the caller is the subject and the result is strictly narrower, recorded in `issued_tokens`. It changes a §13.3 rule, so the token models change first under "Formal models first".
- (c) Keep no cap, and state the regression.

Recommendation: (a). It adds no rule to Lenny: the gateway already caps narrowed requests, and the registration is operator configuration. It makes the application's server or an ingress route part of the deployment. Blocks: the §15.1 **Browser clients.** paragraph of 0196.S3, the staged 0138 edit 8, and the post-v1 application.

**O10 (review of revision 1). Which HTML may be served on the gateway's origin? Settled 2026-12-01: (a) (decision 10).** 0138 **Same-origin browser rules [design]** states that an adapter on the gateway's origin serves no HTML, because a script on that origin acts with the authority of every user who opens the page. A browser application routed at `/playground` serves HTML there.
- (a) §15.1 **Browser clients.** states that a deployer routes on the gateway's origin only an application it trusts with the authority of every user who opens it, and that the route serving it sets `Content-Security-Policy` with `frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, and `Referrer-Policy: same-origin` itself, starting from the directives of §27.7. 0138's rule stays a requirement on every other subchart that serves HTML; the staged 0138 edit 13 says so.
- (b) A browser application lives on its own host and reaches the client API through the credential-less CORS of O3 (b).

Recommendation: (a). A first-party application has the trust of the project's own code, and the route's headers hold whatever the application sends. Blocks: the §15.1 **Browser clients.** paragraph of 0196.S3 and the staged 0138 edit 13.

**O11 (review of revision 1). What happens to the WebSocket bearer carrier `pkg/gateway/api/wsbearer`? Settled 2026-12-01: (a) (decision 11).** Its `doc.go` cites `GWAPI, PLAY`; §27.3.1 alone specifies the `lenny.bearer.*` sub-protocol carrier; `cmd/lenny-gateway/httpsurface.go` installs it on the whole gateway; and 0138.S6 removes it with the WebSocket.
- (a) Delete it in 0196.S3, because the playground's browser page is its only user, and stage the matching 0138.S6 edit.
- (b) Keep it until 0138.S6, and move its statement from §27.3.1 to the `GWAPI` page in 0196.S3.

Recommendation: (a). A non-browser client sets `Authorization` on the upgrade, so the carrier has no other user, and keeping it needs a specification statement written only to be removed. Blocks: the `wsbearer` rows of 0196.S3 and the staged 0138 edit 29.

**O12 (review of revision 1). What form does §27 take after the removal? Settled 2026-12-01: (a) (decision 12).** "Successor stubs" in `spec/conventions.md` keeps a numbered heading while any section citation points at it, and 113 tracked files outside the playground's own cite `§27`.
- (a) Keep §27 and each of its subsection headings as a full successor stub whose list names the `BROWSER` page, and record in the change that the rest was removed by change 0196.
- (b) Repoint or remove every citation of §27 in 0196.S3, and remove the headings.

Recommendation: (a). Most citing files are deleted or edited by 0196.S3 anyway, and a stub keeps every remaining citation resolving through `specshift ref lookup`. Blocks: the §27 row of 0196.S3.

**O13 (review of revision 1). May 0196.S1 run before the other decisions, and where is the model rebuild owned? Settled 2026-12-01: (a) (decision 13).** 0196.S1 rebuilds `tests/formal/tokens` to the token rules as built before it removes the playground operation, and "Formal models first" wants the models current before the design is recorded as decided. Revision 1's O1 blocked every step, which leaves no step the owner can rule ready under `changes/README.md`. Review 1's question Q8 (a) asks for the same rebuild before 0142 and 0149.
- (a) O1's blocks exclude 0196.S1, and the owner rules 0196.S1 ready while the change is `Draft`: removing an operation only removes behaviors, and the rebuild to the rules as built is a debt that exists without this change. 0196.S1 owns the rebuild, and 0142 and 0149 link to it (staged edits).
- (b) 0196.S1 waits for O1, and review 1 Q8 owns the rebuild in a change of its own.

Recommendation: (a). It records the rebuild in one place ("Maintenance" in `.claude/rules/working-practices.md`) and lets the owner decide O1 on models that match the rules. Blocks: 0196.S1.

**O14 (review of revision 1). Who owns AUTHZ-I1? Settled 2026-12-01: (a) (decision 14).** [0195](../0195-retire-lenny-ops/change.md) states that "AZ-3 and change 0196 own" the scope-spelling disagreement that AUTHZ-I1 records. The program's "Reading the program" asks that members that disagree record the conflict as an open decision on both; this change stages the matching edit for 0195.
- (a) Split it: 0196.S3 removes the domains `runtimes` and `pools` and edits the issue's evidence, and the disagreement between §25.1 and §15.1 stays with AZ-3 (review 3 Q9).
- (b) 0196.S3 also settles the spelling of every domain in §25.1 and §15.1.

Recommendation: (a). The spelling of the other domains is unrelated to the playground, and AZ-3 decides the narrowing model it belongs to. Blocks: the AUTHZ-I1 row of 0196.S3.

**O15 (review of revision 1). What stops a browser-held identity provider token at logout and at user invalidation? Settled 2026-12-01: (a) (decision 15).** The §13.3 recursive-revocation request accepts an upstream ID token as its `subject_token` and records it revoked, so a logout can revoke the held token. §11.4's hard disable and full revoke do not stop such a token on most routes: `requireActiveUser` runs on create, create-and-start, derive, and replay alone (`pkg/gateway/core/session/sessionserver/user_gate.go`), and `pkg/auth/authmw` reads no user row. The gap exists today for every client that presents an identity provider's token.
- (a) "WP-3" and "WP-5" state the revocation at logout, "Limits" states the §11.4 gap, and "Issues to file" files it as an AUTHN issue.
- (b) This change adds a §11.4 level check to the auth middleware for tokens with no `issued_tokens` row.

Recommendation: (a). The gap does not come from the removal, and its fix touches every client and the auth middleware's read path, which an issue scopes better than this change. Blocks: nothing in 0196's steps.

### Superseded text of the answered questions (kept for the record)

- **O16. Scope of the v1 browser-client statements (amends decisions 9, 10, and 15; G-H1, G-H2, G-M1 to G-M3, S1 to S6, A-H1, A-H2, A-M1, A-M4).** Under 0138 as written, an alias token is `adapter-only`, which 0138 "RO-4" refuses on `/v1/oauth/` by its prefix gate and in every token exchange (**Minting refusals**), so decision 15's logout through the recursive-revocation request cannot run; many identity providers issue ID tokens without a `jti` (OpenID Connect Core §2 requires only `iss`, `sub`, `aud`, `exp`, and `iat`), which the Token Service refuses to revoke (`pkg/tokenservice/tokenservice.go`, "subject_token carries no jti to revoke"); 0138 classifies a token by `aud` alone, so a `mixed` token, or one whose `azp` is the browser client and whose `aud` is the REST audience, takes full authority; a script on the gateway's origin can sign in with the public deployment client through a same-origin redirect URI and obtain an uncapped token; the cap works only through the application's own server as an attested 0138 peer, while the header path depends on the open 0138 O16, neither of whose options is "ingress adds the header"; a direct `/v1` call with an alias token answers `401`; a customer identity source cannot use aliases under 0138 R9, and a pasted bearer is uncapped; and 0196.S3 would write §15.1 text, a client-guide section, and a `security` test for registrations that only 0138.S2 builds, with no edge on it.
  - (a) 0196.S3 is cut back to the removal. §15.1 **Browser clients.** states only what holds in v1: Lenny offers no browser client and no server-side cap for one; a browser application holds an identity provider's token with the user's authority; the deployer does not register a browser application under the REST client `auth.oidc.clientId`. The design of decisions 9, 10, and 15 moves into design notes of the post-v1 backlog item, with every defect above, so the change that takes it up starts from them.
  - (b) Keep the statements in v1 and stage 0138 edits: exempt a self-revocation by the same `adapter-only` token from the prefix gate and the minting refusals, classify any token whose `azp` or any `aud` is an alias as `adapter-only`, add an RFC 8707 alias paragraph to **Identity providers without RFC 8707**, and widen the conformance scope, with an edge on 0138.S2 (part).
  - (c) Keep the statements in v1 with the limits stated.

  **Recommendation: (a).** v1 ships no browser client, so a v1 statement of a cap that no v1 client uses adds requirements with no reader and defects with no fix; the notes keep the work for the change that builds the client. Blocks: the §15.1 row, the client-guide row, and the tests of 0196.S3, and the staged 0138 edits 8 and 13.

- **O18. The form of the §27 stubs (amends decision 12; A-M3, G-L4).** "Successor stubs" in `spec/conventions.md` defines only a stub whose content moved ("The content of this section has moved to these pages and identifiers:"), which `specshift ref stub` writes (`scripts/specshift/ref/stub_test.go`). The content of §27.1, §27.2, and §27.4 to §27.10 is removed, so a stub naming `BROWSER` there is false.
  - (a) 0196.S3 adds a removed-section form to "Successor stubs" and to `specshift ref stub`, which names the change that removed the content and lists no successor, and writes it at §27.1, §27.2, and §27.4 to §27.10; §27, §27.3, and §27.3.1 become moved stubs naming `BROWSER`, whose "Content today" names them in turn.
  - (b) A removal record for those sections under the registry's existing mechanism, with no stub text.

  **Recommendation: (a).** A citation of a removed section keeps resolving to a heading that says what happened, and `specshift ref lookup` reports it. Blocks: the §27 and `CONV` rows of 0196.S3.

- **O19. v1 onboarding through the CLI (A-M2).** `lenny up` does not work on `main`: the review 6 spike found eight unfiled defects, among them the development render's `--no-environment-policy=deny-all`, which refuses the quickstart's `lenny session new --runtime echo`. No CLI command shows a runtime's `runtimeOptionsSchema`, and only the Go client SDK gains `RuntimeOptions`.
  - (a) The onboarding pages of 0196.S2 depend on the change that fixes the `lenny up` defects (review 6 question S1, not yet framed), recorded as a stated condition until that change exists; 0196.S2 adds `lenny runtime describe <name>`, which prints the options schema; and the TypeScript and Python client SDK gaps are listed as issues to file.
  - (b) Keep 0196.S2 as revision 3 states it and record the gap under "Limits".

  **Recommendation: (a).** The quickstart is the onboarding path that replaces the playground, so it is written against a `lenny up` that works. Blocks: 0196.S2.

