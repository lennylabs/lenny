# Wiring reachability gates

Status: `Draft`, revision 1, 2026-11-30. Program: [v1](../programs/v1.md).

## Problem

The behavioral test tiers cannot see a class of defects in which the code that a test exercises is never reached in production. `gateway-runtime-comms-remediation.md` (section 7.1, and step R9) recorded the forms below, each of which reached `main` with a green suite:

- **A missing caller.** A test calls a function directly, and `go test` cannot tell a test double that stands in for an expensive collaborator from one that stands in for a collaborator that does not exist. The adapter's hold-state entry was tested by a direct call while the stream that should have triggered it had no client.
- **A missing feature.** A specification sentence with no implementation looks the same as a missing test.
- **A synthesized host.** A harness writes the precondition itself, such as a manifest or a Helm overlay that switches a chart default off, so the tests pass against a deployment no operator runs.

The tree guards a small part of this class:

- `TestOpsPackagesHaveNoUnreferencedFunctions` (`tests/static/lint/ops_dead_code_test.go`) counts non-test references to each function of the packages of `opsDeadCodePackages` (`cmd/lenny-ops`, `pkg/ops/events`, `pkg/ops/eventsubscription`, and `pkg/ops/opsservice`), with an exempted declaration (`trackedUnwiredDeclarations`). Counting misses a chain in which each function has a production reference and the chain's first caller does not exist.
- No check pairs each RPC of `schemas/lenny-adapter.proto`, `lenny-tokenservice.proto`, and `lenny-interceptor.proto` with a production client call and a production handler. The partial check `adapterClientReachableRPCs` left with the claim register (0116.S5).
- `tests/testinfra/kind/e2e-values.yaml`, the overlay that every `e2e_kind` run installs, sets `mtls.enabled: false`, `global.devMode: true`, `referenceRuntimes.enabled: false`, `deploymentAudit.enabled: false`, and `coredns.deploy: false`, among others, and no register records why each default is switched off or what ends the divergence. The security tier's mTLS suite skips for the same reason (`tests/security/tls_test.go`).
- No check finds a test double whose interface has no production implementation.

The deployment-boundary gate (`tests/static/chart/deployment_boundary_test.go`, with `tests/registers/exceptions-deployment-boundary.yaml` and `deployment-boundary-defaults.yaml`) already covers the flags and environment variables of the adapter that no rendered pod sets.

The v1 program's areas start in M3, and each area moves, removes, and adds code. A gate that lands before the first area starts records today's unreachable surface once, so member changes that remove code only shrink its register, while new unwired code fails the gate when it is written.

The owner approved this change on 2026-11-30, with the other new single-topic changes of the plan's retirement, in the words "D1-D9: ok if you think these don't belong in other existing changes" (decision 1).

## Scope

The change covers static checks, their registers, and their documentation: the unreachable-surface detector (G1), the RPC to client to handler bijection (G2a), the default-values parity gate for the e2e overlay (G6), and the test-double honesty register (G10), with the subsection "Wiring and deployment-boundary checks" in `TESTING.md` that carries the rationale of section 7.1 of the remediation plan and the design notes of G1, so that they survive the plan's deletion.

It leaves out:

- The control-event bijection (G2b) and the metric bijection (G2c). They belong to step 0145.S1 of [0145](../0145-session-isolation/change.md), which builds the `CH-ADAPTEREVENTS` consumer and changes the event set and the adapter's metrics, as the owner's answer to RP-4 placed them; a bijection built earlier would be rewritten there. `TESTING.md` records the `RATE_LIMITED` trap for G2b in this change so that 0145.S1 reads it.
- The flag-to-podspec bijection (G3a), which `tests/static/chart/deployment_boundary_test.go` already enforces, and its blockers that name remediation steps, which the step deleting the remediation plan re-points.
- The fixes of the defects the gates find. Each register row names the issue or the member change that ends it.
- A nightly install with the chart's defaults, which open decision O5 asks about.

## Terms

| Term | Meaning |
| :-- | :-- |
| Production root | **[design]** The `main` package of each binary that `.github/workflows/release.yml` builds, read as the static tier's lint already reads it (`cmd/lenny-test/lint_deps.go`), and every `init` function in a package such a binary imports. |
| Name closure | The set of identifiers reachable from the production roots by name: starting from the roots, every identifier a reachable declaration's body names, by bare name or selector, makes every declaration of that name in a covered package reachable. It over-approximates reachability, so an error is a missed unreachable declaration, never a false report of one. |
| Unreachable declaration | A function, method, or package-level variable of a covered package that the name closure does not reach. |
| Value-flow check | Stage 3 of G1: for the identifiers the register names, a check that a struct field is assigned somewhere it is read, a flag is read after it is parsed, or a call site passes a variable where the register says a literal is the defect. |
| Shrink-only register | A register that the gate fails on for a finding the register does not carry and for a row whose finding no longer occurs, so rows leave as their findings are fixed and enter only by an edit that the merge-gate review sees, as `tests/registers/gateway-layout.yaml` works. |
| Divergence | A leaf value of `tests/testinfra/kind/e2e-values.yaml` that differs from the value `charts/lenny/values.yaml` gives the same key, or that the chart does not define. |
| Test double | A type declared in a `_test.go` file or under `tests/testinfra/` that implements an interface declared in a production package. |

## High-level design

Each gate is a Go test of the static tier with a register under `tests/registers/`. G1 parses the production packages with the standard library's `go/ast`, computes the name closure from the production roots, and reports each unreachable declaration of a covered package that its register does not carry. Its register starts with today's findings, keyed by today's package paths after the moves of 0117 and 0137, and each row names the issue or the member change that ends it. G2a reads the services of the proto files and the type information of the production packages, as the gateway wiring check already loads it, and reports an RPC with no production client call or no production handler. G6 compares the e2e overlay with the chart's values and reports each divergence its register does not carry; a row is either a property of the test harness, such as local images, or a gap with an open issue that ends it. G10 reports an interface of a covered package that a test double implements and no production type implements.

`TESTING.md` gains a subsection that states why these checks exist and how G1 is built, so a contributor who meets a failure reads the reason and the remedy there, and the remediation plan can be deleted without losing them.

## Requirements

None. The gates are test harness, which `.claude/rules/spec-driven-development.md` ("Escape hatches") places outside the specification. Each gate's doc comment states its diagnosis, as `lenny-test validate-diagnosis` requires.

## Current state

On `main` at `e13b6d6d3`:

- `tests/static/lint/ops_dead_code_test.go` parses the packages of `opsDeadCodePackages` with `go/ast`, collects identifiers from non-test files under `pkg`, `cmd`, `sdks`, and `migrations` (`productionRoots`), exempts `interfaceMethodNames`, and reports each function or method no production identifier names.
- `tests/static/lint/gateway_wiring_test.go` loads `cmd/lenny-gateway` with `gatewaywiring.LoadProgram`, which type-checks one package against the export data of its dependencies from `go list -export` using the standard library's `go/types` and `go/importer`. The module declares no direct dependency on `golang.org/x/tools`.
- `tests/registers/gateway-layout.yaml` is a shrink-only register with rows that name the step or change that ends each one; its test maps a renamed row back through `scripts/refactor/manifest` (0117, decision 14).
- `schemas/lenny-adapter.proto` declares the services `Adapter` and `GatewayControl`, `lenny-tokenservice.proto` declares `TokenService`, and `lenny-interceptor.proto` declares `RequestInterceptor`, whose handler is a deployer's interceptor outside Lenny.
- `tests/testinfra/kind/e2e-values.yaml` documents its `mtls.enabled: false` with a comment naming the missing per-pod serving certificate, which [CHGWPOD-I1](../../issues/CHGWPOD/CHGWPOD-I1-agent-podspec-mtls-certificate-material.md) and [CHGWPOD-I3](../../issues/CHGWPOD/CHGWPOD-I3-agent-pod-mtls-client-identity.md) record.
- The static tier runs the Go tests of `tests/static/build`, `chart`, `lint`, and `structure`, one check per package, with budgets of 30 seconds for `lint` and `chart` (`TESTING.md`, "Static-tier packages").
- No model under `tests/formal/` describes any of this, and the gates change no rule a model describes.

## Detailed design

### WG-1 G1, the unreachable-surface detector

**Covered packages.** Every non-generated package under `pkg/` and `cmd/` that a production root imports, directly or through other packages. Generated files (the `pkg/proto` stubs and any file carrying the generated-code header) are parsed for names and never reported. Test-only build tags, such as `contract`, are not production: a declaration reachable only under such a tag is unreachable, as `Server.ForwardToHolder` in `pkg/gateway/core/session/sessionserver/holder_forward_contract.go` is today.

**Stage 1, counting.** For each covered package, a declaration that no non-test identifier names anywhere in the production packages is unreachable. This is today's check over every covered package, and it replaces `TestOpsPackagesHaveNoUnreferencedFunctions`; its exempted declaration moves into the register.

**Stage 2, the name closure.** From the production roots, the check walks the bodies of reachable declarations and marks every declaration whose name they mention, until nothing changes. A method is reachable when its name is reachable, which covers dispatch through an interface. A declaration that stage 1 passes and stage 2 does not reach is unreachable: this finds a chain whose every link has a production reference and whose first caller is unreachable, as the hold-state entry was. The closure uses `go/ast` alone, because it over-approximates: an error leaves an unreachable declaration unreported and never reports a reachable one, which keeps the register small and the gate's reports credible. The check adds no module dependency.

**Stage 3, the value-flow check.** For the identifiers its register names, and only those, the check reports a struct field that is read and never assigned, a flag that is declared and never read after parsing, and a call site whose argument is the literal the register names. It starts with the rows the remediation plan named that remain: the literal `false` that `pkg/gateway/core/session/sessionserver/interrupt.go` passes as the hard mode of `Adapter/Interrupt` (the RP-9 decision builds hard mode in 0146.S1) and `PodSpiffeURI`, which is read and never set ([CHEGRESS-I2](../../issues/CHEGRESS/CHEGRESS-I2-llm-proxy-credential-not-bound-to-pod-identity.md)), a field of `podsession`'s bind request in `pkg/gateway/core/session/podsession/slotbinder.go`. Stage 3 is narrow by design, because a value-flow analysis over the whole tree reports more false defects than a ratchet survives.

**Exemptions.** `interfaceMethodNames` stays for methods that satisfy an interface declared outside the repository, and grows to the methods that `encoding`, `database/sql`, `net/http`, and the gRPC and Kubernetes libraries call by interface. A declaration reached only through reflection is a register row whose reason names the reflection.

**Register.** `tests/registers/production-reachability.yaml` **[design]**, shrink-only. A row names the package path, the declaration, the stage that reports it, and either `removed-by` (the member change whose removal deletes it), `blocker` (the issue that wires it), or `reflection` with a reason. The gate fails on an unregistered unreachable declaration, on a row that no longer occurs, and on a `blocker` that names an issue that is closed or does not exist. A row whose package a move of `scripts/refactor/manifest` renamed is matched through the manifest, as the gateway layout gate does. The step seeds the register from the run on its head; open decision O1 settles what the seeding does with the findings that no issue or change yet owns.

**Budget.** The check parses every production file once. The step measures it against the 30-second budget of `tests/static/lint`; open decision O3 settles where it runs if it exceeds the budget.

### WG-2 G2a, the RPC bijection

For each `service` and `rpc` of the proto files under `schemas/`, the check reads the generated Go client interface and server interface in `pkg/proto` and reports:

- an RPC whose client method no production package calls, outside the generated files and tests;
- an RPC that no production type implements on a type registered with the service's `Register<Service>Server`, where a method promoted from the generated `Unimplemented<Service>Server` does not count.

It type-checks the production packages that import the generated package, with the loader that `gatewaywiring.LoadProgram` uses, generalized to several packages, so it adds no module dependency. Its register, `tests/registers/rpc-bijection.yaml` **[design]**, shrink-only, carries a side whose other end lives outside Lenny by design, such as the `RequestInterceptor` handler, with `external: true` and a reason, and each gap with its blocker or `removed-by`.

### WG-3 G6, default-values parity

The check reads `charts/lenny/values.yaml` and `tests/testinfra/kind/e2e-values.yaml` as YAML and lists every divergence by its dotted key. The overlays that `install.sh` generates, such as `image-tags.gen.yaml`, are harness properties and are not read. Its register, `tests/registers/e2e-overlay-divergences.yaml` **[design]**, carries each divergence with one of:

- `harness`, with a reason, for a value the test harness needs and an operator would not set, such as the local image names, `pullPolicy: Never`, and the cleared registry URL;
- `gap`, with a `blocker` that names an open or planned issue, for a default the harness switches off because the product does not yet work with it, such as `mtls.enabled: false` with CHGWPOD-I1 and CHGWPOD-I3.

The gate fails on an unregistered divergence, on a row that no longer diverges, and on a `gap` row whose blocker is closed or missing, so the row leaves when the default works. Open decision O4 settles whether `global.devMode: true` is a harness row or a gap row.

### WG-4 G10, test-double honesty

For each interface declared in a covered package, the check reports an interface that a test double implements and that no type of a production package implements, using the type information of WG-2. Its register, `tests/registers/test-double-honesty.yaml` **[design]**, carries an interface whose production implementation is outside the repository by design, such as an interface a deployer's plugin implements, and each gap with its blocker. Open decision O2 settles whether G10 is built now.

### WG-5 `TESTING.md`, "Wiring and deployment-boundary checks"

A subsection of `TESTING.md`, after "12.0 Static (`static`)", states:

- why the behavioral tiers miss a missing caller, a missing feature, and a synthesized host, and which static check catches each (G1 and G2a, the specification's pages and their annotation gates, and G3a with G6);
- the design notes of G1: the name closure over-approximates, so its errors are missed findings; stage 3 exists because a name closure cannot see a defect in the value a reachable reference carries, and it stays limited to registered identifiers;
- the trap for G2b, which step 0145.S1 builds: `RATE_LIMITED` and `AUTH_EXPIRED` also appear in the gateway's HTTP `429` envelope and admission code, so a consumer check must resolve the event constant through type information, never the string literal, or it reports a false consumer;
- each register, what a row means, and what a contributor does when the gate fails: wire the declaration, delete it, or add a row with its blocker in the same commit, which the merge-gate review sees.

The static tier's check list and the "Static-tier packages" table name the new checks.

## Worked example

A change wires a new `GatewayControl` RPC into the gateway's server and leaves the adapter's client call for a later step. G2a fails on the branch: the RPC has a handler and no production client call. The author either adds the call, or adds a `rpc-bijection.yaml` row whose `blocker` names the issue that records the later step. The review of `.claude/rules/git-workflow.md` sees the row. When the later step adds the call, G2a fails on the stale row until the step deletes it.

A member change removes the connector packages. G1's rows with `removed-by: '0124'` no longer occur, and the gate fails until the step deletes them, so the register shrinks with the removal.

## Limits, and alternatives rejected

Limits:

- G1 reports no unreachable method whose name some reachable code mentions for another type, because the closure works by name.
- A declaration reached only through reflection or a plugin interface is a register row by hand.
- G6 compares values, so a default the overlay keeps while another key disables its effect is not reported.
- G2a sees the services of the proto files; an HTTP route with no client is the concern of 0138's route classification.
- The gates read the code; they do not show that a reachable path behaves as the specification states, which the behavioral tiers do.

Alternatives rejected:

- `golang.org/x/tools/go/callgraph` for G1. It is not a direct dependency, a new dependency puts new code into the checks (`.claude/rules/git-workflow.md`, "Review changes to the merge gate"), and a precise call graph reports interface dispatch and reflection as unreachable, which grows the register.
- Building G2b and G2c here, which 0145.S1 would rewrite.

## Specification and non-specification changes

### Specification

None.

### Non-specification changes

- `tests/static/lint`: the G1 test and its helper package `tests/static/lint/reachability` **[design]**, the G2a test with `tests/static/lint/rpcbijection` **[design]**, and the G10 test; `ops_dead_code_test.go` is removed into G1.
- `tests/static/lint/gatewaywiring`: its loader generalized to several packages, or moved to a helper package both checks import.
- `tests/static/chart`: the G6 test.
- `tests/registers`: `production-reachability.yaml`, `rpc-bijection.yaml`, `e2e-overlay-divergences.yaml`, and `test-double-honesty.yaml` **[design]**, with their entries in `tests/registers/README.md`.
- `cmd/lenny-test`: `lenny-test validate` checks the form of the new registers, as it checks the others, and the static tier's check table if open decision O3 adds a package.
- `TESTING.md`: WG-5, the check list, and the budget table.

Every branch of this change touches `tests/static/` and `tests/registers/`, and the branch that changes `lenny-test validate` touches `cmd/lenny-test/`, so each build step takes the review of `.claude/rules/git-workflow.md`, "Review changes to the merge gate", over its diff before it merges, and its digest records the outcome.

## Documentation

- `TESTING.md` (contributor): WG-5.
- `docs/testing/conventions.md` (contributor): a section on the wiring registers: what each gate reports, and how a row is added with its blocker or removed with its fix.
- No reader-facing behavior changes for clients, operators, or runtime authors; the change edits no specification page.

## Tests

The gates are tests, so each step tests the gate itself:

- **Unit** (the helper packages): fixtures under `testdata/` for each report and each non-report: a chain whose first caller is missing (stage 2), a field read and never assigned (stage 3), a method reached through an interface, a declaration under a test-only build tag, an RPC with a client and no handler and the reverse, an RPC whose handler is the generated `Unimplemented` method, a divergence of each register kind, a stale row, a row with a closed blocker, and a test double whose interface has a production implementation and one without.
- **Static**: each gate passes on the tree with its seeded register, and fails, in a fixture tree, when a row is removed or a finding is added, as `TestGatewayLayoutHoldsTheImportRule`'s tests do.
- Each test's doc comment carries a diagnosis string, as `lenny-test validate-diagnosis` requires.
