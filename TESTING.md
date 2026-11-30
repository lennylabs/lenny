# Lenny Testing Infrastructure

> Status: living specification. Phase 0 scaffolding is in place (the `lenny-test` harness, the `tests/testinfra/` helper packages, the annotation-based traceability layer, the static gate, and the GitHub Actions workflows). Later tiers and feature suites land per the §13 phase milestones. The document is the architecture reference the platform is built against.

## Table of Contents

1. [Purpose and philosophy](#1-purpose-and-philosophy)
2. [Outcomes the test infrastructure must deliver](#2-outcomes-the-test-infrastructure-must-deliver)
3. [Test layer model](#3-test-layer-model)
4. [Repository and directory layout](#4-repository-and-directory-layout)
5. [Spec traceability](#5-spec-traceability)
6. [The `lenny-test` harness](#6-the-lenny-test-harness)
7. [Verdict format and machine-readable output](#7-verdict-format-and-machine-readable-output)
8. [Test selection groups](#8-test-selection-groups)
9. [Local dependencies](#9-local-dependencies)
10. [Service and cluster provisioning](#10-service-and-cluster-provisioning)
11. [Test runtimes](#11-test-runtimes)
12. [Per-layer specification](#12-per-layer-specification)
13. [Build-and-test sequence](#13-build-and-test-sequence)
14. [Domain-specific test suites](#14-domain-specific-test-suites)
15. [Operability, CLI, and runbook tests](#15-operability-cli-and-runbook-tests)
16. [Documentation tests](#16-documentation-tests)
17. [Test authoring conventions](#17-test-authoring-conventions)
18. [Fixtures and golden data](#18-fixtures-and-golden-data)
19. [Property-based, fuzz, and mutation testing](#19-property-based-fuzz-and-mutation-testing)
20. [CI pipeline](#20-ci-pipeline)
21. [Flakiness and reliability](#21-flakiness-and-reliability)
22. [Quality gates and metrics](#22-quality-gates-and-metrics)
23. [Open questions and forward compatibility](#23-open-questions-and-forward-compatibility)
24. [Load-test platform components](#24-load-test-platform-components)

---

## 1. Purpose and philosophy

Lenny is being built with a spec-driven, test-driven workflow. The technical specification in `spec/` is the source of truth. The user-facing documentation in `docs/` reinforces and clarifies the contracts the spec defines. Implementation follows by making tests pass.

The test infrastructure exists before any application code. It encodes the spec as executable contracts, scaffolds failing tests for every required behavior, and gives implementing agents structured feedback when those tests fail.

This document is the build plan for that infrastructure. It defines the layered test taxonomy, the directory structure, the shared infrastructure packages, the dependencies, the local development modes, the CI pipeline, the test authoring conventions, and the optimal sequence in which the infrastructure should itself be built.

### Operating principles

1. **Tests are first-class artifacts of the spec.** Every test carries a `// spec:` annotation pointing back to one or more spec sections. Every spec section that defines behavior has at least one test.
2. **Agents are the primary test consumers.** Output is structured for machine reasoning. Diagnosis strings are written by the test author and surfaced verbatim on failure.
3. **Real backing services beat mocks.** Postgres, Redis, MinIO, and Kubernetes run in containers or Kind clusters. Mocks are reserved for genuinely external surfaces such as LLM providers and OAuth servers.
4. **Layered escalation.** Fast layers gate slow layers. A unit-test failure stops the run before a load test even starts.
5. **Local first.** Every layer below `e2e/cloud` runs on a developer laptop with one-command setup. The cloud tier is reserved for behavior that requires managed Kubernetes, gVisor at the node level, or sustained Tier 3 load.
6. **Deterministic and reproducible.** Container images, seed data, time, and randomness are pinned. Test runs that fail in CI must be reproducible on a laptop with the same command.
7. **Forward-compatible.** Areas the spec calls out as deferred (A2A adapters, multi-cluster federation, SSH git URLs) appear in the test infrastructure as interface stubs and unimplemented suites. The infrastructure does not lock in behavior the spec has not committed to.
8. **Tests are documentation.** A new contributor or a new agent reading a test must be able to understand the spec contract it covers from the test alone.

### How this document is maintained

This file changes when the test taxonomy changes, when a new dependency is introduced, when a new test layer is added, or when the build sequence is revised. Day-to-day test additions do not change this file: they add the test with its `// spec:` annotation, and a row in `tests/non-go-inputs.yaml` when the test reads an input no Go package owns.

---

## 2. Outcomes the test infrastructure must deliver

The infrastructure is complete when an implementing agent can:

1. Run `lenny-test --spec <identifier | code | §N.M>` and get every test whose `// spec:` annotation cites that requirement, page, or section.
2. Run `lenny-test --changed` and get the minimal set of tests affected by uncommitted changes.
3. Run `lenny-test --group pr` and get the PR gate suite that completes in under fifteen minutes on a laptop.
4. Run `lenny-test --group nightly` and get the nightly suite that includes e2e on Kind and a representative load and chaos pass.
5. Run `lenny-test --group pre-release` and get the full release gate including the SLO re-validation suite.
6. Inspect `tests/results/latest.json` and find a machine-readable verdict, per-test diagnoses, and pointers to spec sections.
7. Add a new test with the `// spec:` annotation that names what it verifies, and have the coverage view and the selection find it with no map to update.

The infrastructure is also complete only when the operator and the runtime author can:

8. Run the conformance harness against a third-party runtime image and receive a pass/fail report against Basic, Standard, and Full integration levels.
9. Run the operator preflight suite against a candidate Kubernetes cluster and receive a deterministic compatibility report.
10. Reproduce any failing test seen in CI with one local command and identical artifacts.

---

## 3. Test layer model

Lenny's tests run in tiers, and each tier has a name that says what its tests need. `lenny-test --tier <name>` selects a tier by that name. Each tier has a scoped responsibility, a defined dependency set, an order in which it runs, and a position in the gate hierarchy. The load tests run in two local stages, `load_local` and then `load_kind`, and `load_cloud` runs after every other tier.

| Tier | Title | Scope | Backing services | Runs in PR | Runs nightly | Runs pre-release |
|:-----|:-----|:------|:-----------------|:----------:|:------------:|:----------------:|
| `static` | Static | Lint, type-check, schema validate, query/schema linter, license check, secret scan | None | Yes | Yes | Yes |
| `unit` | Unit | Pure logic, no I/O, no goroutines spanning processes | None | Yes | Yes | Yes |
| `component` | Component | One Lenny component against real backing services | Postgres, Redis, MinIO, KMS stub, OIDC stub | Yes | Yes | Yes |
| `contract` | Contract | Wire-format equivalence across surfaces (REST, MCP, OpenAI Completions, OpenAI Responses) | Gateway process, echo runtime | Yes | Yes | Yes |
| `integration` | Integration | Multi-component flows via a local stack | Compose stack: gateway, controller-sim, agent pods, stores | Yes | Yes | Yes |
| `e2e_kind` | E2E (Kind) | Full deployment on local Kubernetes | Kind cluster, Helm install, agent-sandbox CRDs | Critical-path subset | Full | Full |
| `e2e_cloud` | E2E (cloud) | Real managed Kubernetes with gVisor and Kata | GKE, EKS, and AKS, each with a sandbox-capable node pool | No | Subset | Full on all three |
| `load_local` | Load and SLO (local) | Hot-path concurrency, atomicity, error-propagation under load — every component exercised in-process | In-process Lenny, miniredis, embedded Postgres, fakekube | Yes | Yes | Yes |
| `load_kind` | Load and SLO (Kind) | Sustained traffic and SLO assertions on a Kind cluster; cases that require real Kubernetes primitives | Kind cluster, Helm install, real kubelet and scheduler | Smoke only | Path-specific | Full |
| `chaos` | Chaos | Failure injection on a real cluster | Kind plus toxiproxy, plus cloud cluster for severe scenarios | Core scenarios | Most | All |
| `security` | Security | Tenant isolation, RBAC, NetworkPolicy, mTLS, admission policy, fuzzing | Kind plus dedicated security cluster, OWASP ZAP, kube-bench | Critical subset | Full | Full plus external pen-test |
| `conformance` | Conformance | Runtime adapter validation against the published contracts | `lenny-compliance` binary, sample images | Internal runtimes | All bundled | All bundled plus third-party |
| `docs` | Documentation | Doc samples, links, code blocks, ADR catalog | Local doc build | Yes | Yes | Yes |
| `load_cloud` | Load and SLO (cloud) | Cloud-scale load envelope; load generated off-cluster from dedicated VMs against a real managed cluster | EKS / GKE / AKS, managed Postgres + cache, `lenny-loadctl` control plane, `lenny-loadrunner` pool, Prometheus snapshot, S3-resident HTML report | No | No | On-demand and pre-release |

The persona journey tier, `journeys`, is not in this order. A Claude Code agent in an isolated container plays a persona and follows the documentation on a fresh Kind cluster, and deterministic postconditions decide the verdict. Every run costs money, with a cap of $6 a run and $54 for the pilot, so the tier runs only at the release gate and the area gate, outside the merge gate, and no `--gate` bound or `--tier` list reaches it. §12.13 describes it.

### Former tier numbers

The tiers carried numbers before change 0155 named them. The historical records (`changes/archive/`, `proposals/`, `BUILD-GAPS.md`, `TEST-GAPS.md`, `CODE-REVIEW.md`, and `CHANGELOG.md`) keep the numbers and the numbered directory names. The table maps each number to the tier's name and its directory.

| Former number | Former directory | Tier | Directory |
|:--|:--|:--|:--|
| 0 | `tests/tier0_static/` | `static` | `tests/static/` |
| 1 | `tests/tier1_unit/` | `unit` | Beside the code it tests |
| 2 | `tests/tier2_component/` | `component` | `tests/component/` |
| 3 | `tests/tier3_contract/` | `contract` | `tests/contract/` |
| 4 | `tests/tier4_integration/` | `integration` | `tests/integration/` |
| 5 | `tests/tier5_e2e_kind/` | `e2e_kind` | `tests/e2e_kind/` |
| 6 | `tests/tier6_e2e_cloud/` | `e2e_cloud` | `tests/e2e_cloud/` |
| 7a | `tests/tier7a_load_local/` | `load_local` | `tests/load_local/` |
| 7b | `tests/tier7b_load_kind/` | `load_kind` | `tests/load_kind/` |
| 8 | `tests/tier8_chaos/` | `chaos` | `tests/chaos/` |
| 9 | `tests/tier9_security/` | `security` | `tests/security/` |
| 10 | `tests/tier10_conformance/` | `conformance` | `tests/conformance/` |
| 11 | `tests/tier11_docs/` | `docs` | `tests/docs/` |
| 12 | `tests/tier12_load_cloud/` | `load_cloud` | `tests/load_cloud/` |

`lenny-test` accepts only the names. The Go package of a tier directory takes the tier's name without underscores (`e2ekind`, `loadlocal`), following the Go convention for package names.

### Gate hierarchy

A failure in a lower tier short-circuits higher tiers within the same invocation: a plan runs its tiers in the order of the table above and stops at the first failing tier. The order does not decide which tiers run. The merge, area, and release gates (`.claude/rules/test-coverage.md`, "Gates") state which tiers run, `--gate <merge|area|release>` bounds a selection at a gate's tiers, and `--tier` names tiers directly (§6, "Selection algorithm"). The CI orchestrator records the skipped tiers as `status: skipped, reason: <lower-tier-failure>` rather than as absent.

The load tests run as two sequential stages: `load_local` gates `load_kind`. The `load_cloud` tier sits after the `docs` tier because a `load_cloud` run is the most expensive part of the pipeline and should never fire while a lower-tier signal is missing.

### What "component" means

A component test wires a single Lenny component (for example, the Session Manager, the Token Service, the Warm Pool Controller) to real backing services and exercises the public interface of that component. It does not start a full gateway, does not stand up a Kubernetes cluster, and does not invoke a runtime. The boundary is `<one component> + <its stores>`. Component tests are the workhorse of the suite: they have realistic dependencies but they start in seconds.

### What "integration" means

An integration test exercises a flow that involves two or more Lenny components communicating through their normal interfaces, using the docker-compose local stack. It exercises wire formats, control flow, and persistence, but it does not require a Kubernetes API. The Warm Pool Controller appears as `controller-sim`, a stand-in that obeys the same RPC contract.

### What "e2e" means

An e2e test installs the full chart, registers runtimes, claims pods through the real Warm Pool Controller, exercises admission webhooks, and validates NetworkPolicy and mTLS end to end. The e2e_kind tier uses Kind. The e2e_cloud tier uses managed Kubernetes for the behaviors Kind cannot reproduce (gVisor at node level, Kata, real load-balancer integration, multi-zone DR).

---

## 4. Repository and directory layout

```
lenny/
├── spec/                          # Source of truth (existing)
├── docs/                          # User-facing docs (existing)
├── schemas/                       # Wire-contract artifacts (Phase 1 deliverable)
│   ├── lenny-adapter.proto
│   ├── lenny-adapter-jsonl.schema.json
│   ├── messagepart.schema.json
│   └── workspaceplan-v1.json
├── migrations/                    # Authoritative Postgres migrations (Phase 1.5)
├── charts/lenny/                  # Helm chart
│   └── tests/                     # helm-unittest cases
├── pkg/                           # Application code (Phase 2 onward)
├── cmd/                           # Binaries
│   ├── lenny-gateway/
│   ├── lenny-controller/
│   ├── lenny-adapter/
│   ├── lenny-webhook/
│   ├── lenny-token-service/
│   ├── lenny-ops/
│   ├── lenny-ctl/
│   ├── lenny-migrate/
│   ├── lenny-backup/
│   ├── lenny-preflight/
│   ├── lenny-tier-promote/
│   ├── lenny-egress-capture/
│   ├── lenny-compliance/          # Runtime conformance harness
│   ├── lenny-test/                # Test selector and runner (this plan's CLI)
│   ├── lenny-test-cached/         # Container-cache daemon for the harness
│   ├── lenny/                     # Embedded-mode single-binary entry point
│   ├── gen-alerting-rules/        # Renders the §16.5 alert catalog
│   └── runtimes/                  # Reference and conformance runtimes
│       ├── echo/                  # Basic-level reference runtime
│       ├── streaming-echo/        # Full-level streaming + lifecycle
│       ├── delegation-echo/       # Scripted delegation behaviour
│       ├── mcp-reference/         # MCP reference adapter
│       ├── elicitation-echo/      # Elicitation channel fixture
│       ├── cred-shell-echo/       # Credential-shell fixture
│       └── echo-embedded/         # Embedded-model runtime (links adapter)
└── tests/
    ├── README.md                  # Pointer to this file
    ├── non-go-inputs.yaml         # Inputs no Go package owns → tests that read them
    ├── groups.yaml                # Named test selection groups
    ├── groups.subsets.yaml        # Concrete subset definitions
    ├── flake-budget.yaml          # Per-test flake budget
    ├── testdata/                  # Canonical fixtures (translator corpora, uploads, migrations)
    ├── results/                   # Latest verdict, kept under .gitignore
    │   └── latest.json
    ├── testinfra/                 # Shared infrastructure (see tests/testinfra/README.md)
    │   ├── admission/             # Webhook validation test fixture
    │   ├── assertions/            # Cross-cutting assertions (RLS, state machine)
    │   ├── audit/                 # Audit-pipeline helpers
    │   ├── chaos/                 # Failure injection primitives
    │   ├── cloud/                 # e2e_cloud cloud-provider lifecycle
    │   ├── compose/               # docker-compose harness
    │   ├── containers/            # testcontainers-go wrappers
    │   ├── envtest/               # controller-runtime envtest for the component tier
    │   ├── fixtures/              # Seeded tenants, users, runtimes, pools
    │   ├── fuzz/                  # §19.2 fuzz-crash corpus mirror
    │   ├── gateway/               # cmd/lenny-gateway subprocess for the integration tier
    │   ├── golden/                # Golden-file roundtrip helpers
    │   ├── goleak/                # Per-test goroutine-leak detection
    │   ├── helm/                  # Helm chart render and apply helpers
    │   ├── k8s/                   # Asset directory (workload + datastore manifests)
    │   ├── kind/                  # Kind cluster lifecycle helpers
    │   ├── load/                  # k6 / vegeta wrappers and baseline diffing
    │   ├── matrix/                # Contract-test matrix runner
    │   ├── mocks/                 # LLM provider mocks, OAuth mocks
    │   ├── ports/                 # Random free-port allocator
    │   ├── randctl/               # Seeded RNG
    │   ├── runtimes/              # Asset directory (conformance-fixture runtime images)
    │   ├── schematest/            # JSON Schema + protobuf roundtrip helpers
    │   ├── sdkhelper/             # SDK conformance scaffolding (`echo/` subcommand)
    │   ├── security/              # SBOM, cosign, ZAP, trivy, kube-bench wrappers
    │   ├── sessiondriver/         # Live session driver (HTTP, SSE, chaos bridge)
    │   ├── stubs/                 # In-process fault models (KMS, OIDC, SIEM, LLM)
    │   ├── timectl/               # Deterministic time control
    │   ├── tokenservice/          # Token-service minting helpers
    │   └── wait/                  # Polling helpers (For, ForResult)
    │
    │   # Diagnosis extraction and verdict production live in
    │   # cmd/lenny-test/ (cmd_validate.go validate-diagnosis,
    │   # verdict.go) rather than as separate testinfra packages;
    │   # both are exposed through the harness's subcommands.
    ├── static/                    # The static tier's Go test packages
    │   ├── build/                 # Build and generated-artifact drift
    │   ├── chart/                 # Chart render and deployment boundary
    │   ├── lint/                  # Code invariants and test hygiene
    │   └── structure/             # Specification structure, migration gates, maps
    ├── component/
    │   ├── auditintegrity/
    │   ├── auditstore/
    │   ├── breakers/
    │   ├── controllers/
    │   ├── coordination/
    │   ├── gateway_subsystems/
    │   ├── healthchecks/
    │   ├── leases/
    │   ├── migrations/
    │   ├── observability/
    │   ├── quota/
    │   ├── ratelimit/
    │   ├── rls/
    │   ├── securitycaches/
    │   ├── storagequota/
    │   ├── stores/
    │   └── translators/
    ├── contract/
    │   ├── adapter_jsonl/         # Adapter JSONL binary protocol
    │   ├── cloudevents/           # CloudEvents envelope
    │   ├── oauth_token/           # OAuth token exchange
    │   ├── ocsf_audit/            # OCSF audit-event schema
    │   ├── ops_endpoints/         # Ops HTTP surface
    │   ├── playground/            # Playground API
    │   ├── rest_auth/             # REST auth contract
    │   ├── rest_circuitbreaker/   # REST circuit breaker
    │   ├── rest_idempotency/      # REST idempotency
    │   ├── rest_mcp_consistency/  # REST ↔ MCP consistency
    │   ├── rest_openai_chat/      # REST ↔ OpenAI Chat Completions
    │   ├── rest_openai_responses/ # REST ↔ OpenAI Responses
    │   ├── rest_sessions/         # REST sessions surface
    │   ├── sdks/                  # SDK contract matrix
    │   └── workspaceplan/         # Workspace plan JSON schema
    ├── integration/         # Flat *_test.go layout, one file per subject
    ├── e2e_kind/            # Flat *_test.go layout, one file per subject
    ├── e2e_cloud/           # Flat *_test.go layout + parity-matrix.yaml + README.md
    ├── load_kind/                # Kind smoke runs + per-scenario baselines
    │   ├── scenarios/             # k6 scripts (one subdir per scenario)
    │   └── baselines/             # Per-scenario baseline JSON files
    ├── load_cloud/          # Opt-in cloud-profile load runs
    │   └── scenarios/             # Cloud-only k6 scenarios
    ├── chaos/               # Flat *_test.go layout + runbook-map.yaml
    ├── security/            # Flat *_test.go layout
    │   ├── pentest/               # Driver, fixtures, findings store
    │   └── reviews/               # Security-review notes
    ├── conformance/        # Runtime-adapter conformance battery (see tests/conformance/README.md)
    ├── journeys/           # Persona journey scenarios (one YAML file each) and the agent image (§12.13)
    └── docs/               # No build tag; verification-only doc tests
```

### Why this layout

- Unit tests live next to the code they cover (`pkg/.../foo_test.go`). A unit test of a test helper sits beside the helper under `tests/testinfra/`, and the chart's unit tests (helm-unittest and the RBAC verb check) sit in `pkg/chart/values/`. There is no unit-tier directory under `tests/`.
- Every other tier has its own directory, its own build tag, and its own dependency set.
- The load tests have three directories: `load_local/` (in-process scenarios), `load_kind/` (Kind-based smoke and the canonical baseline corpus), and `load_cloud/` (opt-in cloud-profile runs). `load_kind/` and `load_cloud/` share scenario definitions but bind to different harnesses and run cadences.
- A few `testinfra/` subdirectories carry only YAML, fixtures, or a single subcommand (`runtimes/`, `k8s/`, `sdkhelper/`). They are listed as asset directories in `tests/testinfra/README.md` so a reader does not expect a Go package at the top of each path.
- Shared infrastructure lives under `tests/testinfra/`. There is one canonical helper per concern (one container manager, one fixture loader, one verdict producer).
- `cmd/lenny-test/` builds the harness binary. It is the only entry point developers and CI use to run tests.

---

## 5. Spec traceability

### Annotation index

The `// spec:` annotations are the record of what each test verifies and of which code makes the decision a requirement states (`.claude/rules/spec-annotations.md`). `scripts/specshift/annotation` reads them into an index: every annotation in the Go files of the shared read domain, with its file, line, the declaration whose doc comment carries it, its site kind (test, code, or package doc comment), the identifiers its items cite, and the section numbers its items cite. The index also lists every top-level test function, annotated or not. It leaves out `testdata/` directories, generated files (a `// Code generated ... DO NOT EDIT.` line before the package clause), the change records, and the staged proposals. It refuses a symbolic link and a file whose folder resolves outside the repository, and reports each file it could not read rather than failing. An annotation counts for a test only inside the test's doc comment, so a `// spec:` comment separated from its function by a blank line leaves the test unannotated. The index is computed on each run and never committed; reading the whole tree takes about two seconds.

The tier of a test is the tier whose directory holds its package, from the table in `cmd/lenny-test/tiers.go`. A test outside the tier directories is a unit test.

The index serves `lenny-test coverage --spec`, `lenny-test list --spec`, `lenny-test --spec`, the `spec_sections` of a verdict's failures, the site lists of `specshift where` and `specshift digest`, and the coverage gate. The harness indexes the tracked files. `where`, `digest`, and the coverage gate index the working tree, including untracked files that are not ignored, so they report on work not yet committed.

### Coverage view

`lenny-test coverage --spec [<identifier | code | §N.M>...] [--area <area>] [--json]` prints what the index says about the specification. It reads the index, `spec/registry.json`, the successor stubs of the numbered files, and the open and planned issues under `issues/`.

- **Identifiers.** For each requirement, operation, and definition block in the registry, the view lists the tests that cite it, grouped by tier, the code that cites it, and the open and planned issues whose `requirements` list names it. It also lists the tests that reach the identifier indirectly: a test that cites a numbered section whose successor stub links the identifier. The test has to cite the stub's own section, because a stub lists the successors of its own heading's body and a subsection carries its own stub.
- **Pages.** For each page, the view lists the code and the tests that cite its page code, and the identifiers the page holds.
- **Numbered sections.** For each numbered heading that is not a full successor stub, the view lists the tests that cite the section or one of its subsections. A heading with no citing test is reported as uncovered, and the reader judges whether it states behavior.
- **Unresolved citations.** Cited section numbers that name no numbered heading, and cited identifiers that neither the registry nor an issue record carries, are listed with the annotations that cite them. Each area change fixes the ones in its packages when it re-annotates them.
- **Unannotated tests.** The view counts the test functions with no annotation, per tier and per package.

With no argument the view prints one line per page, identifier, and numbered heading, followed by the unresolved citations and the unannotated tests. Each argument selects rows and prints every test, code site, and issue of each: an identifier selects itself, a page code selects the page and its identifiers, and `§N.M` (or `N.M`) selects the numbered heading and the identifiers its stub lists. `--area` selects the pages whose front matter names the area, given by its folder name or by the code of one of its pages, and leaves the numbered sections out. `--json` prints the same rows as JSON. The rate is the share of identifier and numbered-heading rows with at least one citing test, direct or indirect, and `--threshold <fraction>` fails the command when the rate falls below it.

`lenny-test list --spec` and `lenny-test --spec` resolve their arguments the same way. An identifier resolves to the tests that cite it directly or through a stub, a page code to those of every identifier on the page and the tests that cite the code, and a numbered section to the tests that cite it or a subsection and those of the identifiers its stub lists. `lenny-test --spec` runs each tier that holds a resolved test, scopes the unit tier to the packages of the unit tests it resolved, and runs the whole unit tier when no test resolves. A query that names no identifier, page code, or numbered section fails the command with exit code 2, as it does in `coverage --spec`.

### Coverage gate

`TestEveryChangedRequirementHasACitingTest` in the structure package of the static tier holds the test rule of `.claude/rules/spec-annotations.md` on a branch's diff. It compares the requirements of the working tree with those at the branch's merge base with `main` (or `origin/main`), with the specification comparison that `specshift digest` reports. Each requirement the branch adds, or whose text it modifies, passes when one of the following holds, and the gate fails naming the requirement and its page otherwise:

- a top-level test function's doc comment cites the requirement directly, read from the annotation index of the working tree, including untracked files. A test in a file the go tool never builds does not count: a file whose `//go:build` line holds for no set of tags with `ignore` unset, a file under a folder whose name opens with `_` or `.`, and a file under a nested module;
- an open or planned issue record `issues/<CODE>/<file>.md` lists the requirement in its `requirements` front matter, where `<CODE>` is any page code or alias the specification registers. A record with no status is open, and the records under `issues/closed/` are left out.

A requirement that moves to another page with its text unchanged, a retired requirement, an operation, a definition block, and a numbered section are outside the gate. The coverage view reports numbered sections, and each area change adds its requirements in its own diff, so the gate checks the area when it lands. The gate skips with a reason when the repository carries neither `main` nor `origin/main`, fails when the branch shares no history with them, and passes with nothing to check while the specification defines no requirement. An issue record under a folder that is no registered page code, a record whose front matter does not parse, and a record that is a symbolic link cover nothing. The gate logs each with the reason, so such a record fails the requirements it names and leaves the other requirements to their own tests and issues.

### Selection and validation

The annotation index and the Go import graph replace the two hand-kept maps the harness read before change 0116, `tests/spec-map.json` and `tests/change-graph.json`, which that change retired with their exception and pending lists and the register of directories the change graph did not key. `--changed` and `--pkg` select from the import graph, the specification edits, and `tests/non-go-inputs.yaml` (§6, "Selection algorithm"), and `--spec` resolves through the index, as "Coverage view" states.

`lenny-test validate` checks the committed selection and register files, and the static tier runs it on every invocation:

1. `tests/groups.yaml` parses, and every tier and gate a group names exists.
2. `tests/groups.subsets.yaml` parses, and every subset names a tier and its content.
3. `tests/flake-budget.yaml` holds its cap, and every quarantine entry names its owner, reason, issue, and ETA.
4. `tests/e2e_cloud/parity-matrix.yaml` names known providers and states.
5. Every register under `tests/registers/` that declares the shared entry schema holds to it.
6. Every row of `tests/non-go-inputs.yaml` matches a tracked file and names a target. Each `runs` target is a tier or a Go package directory, and each `tests` target is a Go package directory that holds a test file, is listed once in its row, and is not also under `runs`.
7. Every test function in the component tier and the tiers after it carries a `// spec:` annotation in its doc comment, or a doc comment saying that the test verifies no requirement. A skip in the test's body does not excuse it.

`lenny-test validate-diagnosis` checks that every test of the component tier and the tiers after it carries a `// diagnosis:` comment, as "Diagnosis strings" below states.

### Diagnosis strings

Every component-and-higher test must carry a `// diagnosis:` comment immediately above the function declaration. The harness extracts this comment at compile time and surfaces it in the verdict.

```go
// spec: 4.6.1 (warm pool controller — pod lifecycle), 12.3 (postgres ha)
// diagnosis: ClaimSandbox returned a row that was already claimed.
//            Likely missing transaction isolation in pkg/controller/warmpool/claim.go,
//            or SELECT ... FOR UPDATE SKIP LOCKED is wrapping the wrong query.
func TestPodClaimSkipLocked(t *testing.T) { ... }
```

Diagnosis strings are not stack traces. They explain the most common cause of the most-likely failure mode. The author of the test owns the diagnosis.

---

## 6. The `lenny-test` harness

`cmd/lenny-test/` is the single entry point for running tests. It wraps `go test`, `helm-unittest`, `k6`, and the Kind cluster lifecycle. It produces a structured JSON verdict and a human-readable summary.

### Command surface

```bash
# Tier and group selection
lenny-test --tier <unit|component|...>            # Run tiers whole; a comma-separated list names several
lenny-test --gate <merge|area|release>            # Run the tiers of a gate whole
lenny-test --group <pr|nightly|pre-release|...>   # Named selection (see §8)

# Change-aware selection
lenny-test --changed                              # Inspects git diff; runs the static, unit, component, and contract tiers it reaches
lenny-test --changed --tier unit,integration      # The selection restricted to the named tiers
lenny-test --changed --gate merge                 # The selection within the merge gate's tiers
lenny-test --since main                           # Diff from the merge base with main
lenny-test --changed --rdeps-depth -1             # Every dependent of the changed packages (the default, 1, adds their direct importers)
lenny-test --changed --all                        # Unit tier runs every package
lenny-test --spec POOL-R5,§4.2                    # Identifiers, page codes, or numbered sections
lenny-test --pkg pkg/store/session                # A package, the packages under it, and the packages that import them directly

# Persona journeys (see §12.13); outside every --gate bound, --tier list, and the merge gate
lenny-test --tier journeys --probe                # Check the agent container under a $0.05 cap
lenny-test --tier journeys [--journey <name>] [--trials N]   # Run journeys on fresh Kind clusters

# Merge gate (see "Merge gate" below)
lenny-test gate                                   # Run the merge gate in the gate container
lenny-test gate merge                             # The same; the area and release gates have no gate command yet
lenny-test gate --base <ref>                      # Select the changed tiers against <ref> (default: main; UNVERIFIED unless its merge base is the one with main)
lenny-test gate --here                            # Run the gate's tiers here (UNVERIFIED outside the gate image)
lenny-test gate --all                             # Run the unit, component, contract, and integration tiers in full rather than by the diff
lenny-test gate --tier static,unit,component,contract --cover   # The check before a merge: the changed packages and their direct importers
lenny-test gate --rerun-failed                    # Rerun the failed tests of the latest gate run on HEAD (--rerun-count, default 3)
lenny-test secretscan                             # The static tier's secret scan alone, on HEAD (records-only commits)
lenny-test lint-cache-fill                        # Fill golangci-lint's cache with the whole-tree run (the gate container runs it before the gate)
lenny-test static-snapshot <commit> <dir>         # Make <dir> a checkout of <commit> for the gate's static tier (the gate container runs it before the gate)

# Discovery and validation
lenny-test --dry-run --changed                    # Show what would run
lenny-test list --tier component                  # List discoverable tests
lenny-test validate                               # CI gate: selection and register files, test annotations
lenny-test validate-diagnosis                     # CI gate: diagnosis coverage

# Infrastructure lifecycle (see §10)
lenny-test infra up   --profile compose|compose-mtls|compose-redis-cluster|kind|all
lenny-test infra down --profile compose|compose-mtls|compose-redis-cluster|kind|all
lenny-test infra prune
lenny-test infra status

# Cached container daemon (§6.1)
lenny-test cached status                          # daemon liveness
lenny-test cached ensure                          # spawn if absent, return endpoints
lenny-test cached endpoints                       # print endpoint table
lenny-test cached shutdown                        # stop the daemon

# Iteration helpers
lenny-test stress --test TestX --runs 50          # flake budget (§17.10)
lenny-test stress --pattern 'TestSession.*' --runs 25
lenny-test watch  --tier unit                     # rerun on file changes
lenny-test watch  --changed

# Coverage
lenny-test coverage --go                          # Go coverage from tests/results/cover.out
lenny-test coverage --spec [<id | code | §N.M>]   # coverage view from the annotations (see §5)
lenny-test coverage --diff <ref>                  # coverage of lines changed since <ref>
lenny-test coverage --diff <ref> --require-gate   # the same, refused when no gate run with --cover on HEAD is recorded or when that run left out static, unit, component, or contract (the check before a merge)

# Mutation (§19.3)
lenny-test mutation                               # pkg/...
lenny-test mutation --pkg pkg/quota
lenny-test mutation --threshold 0.80

# Baselines (§22.5)
lenny-test baseline diff --before old.json --after new.json
lenny-test baseline diff --before old.json --after new.json --threshold 0.15

# Reporting
lenny-test report  --dir tests/results            # aggregate verdict JSONs
lenny-test report  --dir tests/results --output markdown|json
lenny-test comment --verdict tests/results/latest.json [--output comment.md]

# Conformance and operator surfaces
lenny-test conformance --image <runtime-image> --level <basic|standard|full>
lenny-test preflight   --cluster <kubeconfig>

# Output
lenny-test --output json|junit|tap|human|github-annotations
lenny-test --verdict-file tests/results/<name>.json
```

### Selection algorithm

1. Resolve selectors into a candidate test set:
   - `--tier` → all tests with the build tag of each named tier. The value is a comma-separated list of tier names.
   - `--gate` → all tests of the tiers of the named gate.
   - `--group` → the set named in `tests/groups.yaml`.
   - `--changed` → reads the paths of the working-tree diff (unstaged, staged, and untracked). `--since <ref>` diffs from the merge base of `<ref>` and `HEAD` instead, and accepts an explicit `A..B` or `A...B` range. The selection reads these sources for those paths:
     - **The import graph.** One `go list -e -json ./...` call with every tier's build tag loads the in-module packages with their imports, test imports, and embedded files, so a tagged tier package is in the graph. The owning package of a changed path is the package whose directory, or nearest ancestor directory, holds it, and every package that embeds it. A `testdata/` fixture and a file that does not compile therefore select their package. The owning packages and every package whose build or test build depends on them are selected. A build import carries the dependency on to that package's own importers; a test import ends the walk, because nothing imports a package's tests. `--rdeps-depth` bounds the walk: -1 walks the full closure, 1 adds the packages whose build or tests import an owning package, and 0 runs the owning packages alone. The default of `lenny-test run` and `lenny-test list` is 1, the depth of the check before a merge, so the developer loop selects what that check runs. The default of `lenny-test gate` is 1 for a run that `--tier` restricts and -1 for a run of every tier, which is the gate on `main` (change 0172, decision 26). A row target under `runs` is walked to the same depth.
     - **The specification edits.** A changed numbered file selects, for each hunk, the tests whose annotation cites the numbered heading that encloses the hunk or a subsection of it, and, when the heading is a successor stub, the tests of the identifiers it lists. A changed page of the new tree selects, for each requirement, operation, or definition block whose text the diff changes, the tests that cite it directly or through a stub, and treats the packages whose code cites it as changed. An edit outside every identifier of a page runs the unit tests of the packages whose `doc.go` names the page's code. These tests run by name.
     - **`tests/non-go-inputs.yaml`.** Each row maps path patterns no Go package owns, such as the chart, the compose files, the supervisor's C sources, the documentation, and the specification, to the tiers and packages that read them. A row lists its targets under `runs`, `tests`, or both. Under `runs`, a tier name runs the whole tier, and a package directory is treated as changed, so a helper package whose code outside its tests reads the input, such as the envtest helper that loads the chart's CRDs, selects every test that imports it. Under `tests`, a package directory names a package whose own tests read the input, such as the tracing package's attribute test that reads the specification: the package's tests run in the tier that runs them, and none of its dependents is selected, because nothing imports a package's tests. `lenny-test validate` fails a row that has no target, a row whose pattern matches no tracked file, a `runs` target that is neither a tier name nor a Go package directory, and a `tests` target that is not a clean repo-relative Go package directory, that holds no test file, that the row lists twice, or that the row also lists under `runs`. A row marked `generated: true` names generated files: files a generator regenerates from a source, such as the chart's alert rules and `docs/alerting/rules.yaml`, which `cmd/gen-alerting-rules` writes from `pkg/alerting/rules`, and the embedded manifests, which `make generate` renders from the chart, and the registers under `tests/registers/` whose counts a static-tier check writes back. Its targets are the checks that regenerate or read the files. A changed path that a generated row matches selects only the targets of the generated rows that match it: no other row that matches the path, and no package that owns or embeds it. A change to the source selects its own dependents, and a hand edit of a generated file fails its generator's check (change 0172, decision 26). `lenny-test validate` also fails a generated row whose pattern is not a literal tracked file, whose file is neither one the specification tooling's generated-artifact rule classifies as generated nor a register a static-tier check writes back, whose `runs` names a package rather than a tier, or whose file lies in a Go package directory that the row does not list under `tests`. The selection reads the rows of the branch and the rows at the diff's base commit together, so a branch that deletes or narrows a row still runs what the row named, and a generated row narrows a path's selection only when the base's rows also carry a generated row for it, and narrows nothing when the base's rows cannot be read.

     Each selected package runs in the tier that runs it: the tier whose directory holds it, or the unit tier for a package beside its code. The component tier also runs the tagged tests that `cmd/lenny-ops` and the container helpers under `tests/testinfra/containers` keep in-package, so a selected package there runs in the component tier as well. The unit, component, and contract tiers run the selected packages, and every other tier is one Go package, or a few, and runs whole when the selection reaches it. A test function a specification edit selects runs by name in the unit, component, contract, and integration tiers, and runs its whole tier in any other. A selected test function outside the tier directories whose file carries a tier's build tag runs by name in that tier. The static tier runs whole on every invocation, so `tests/static` is never selected again. A path that no package owns and no row matches selects the static tier only and is reported, except the records under `changes/`, `proposals/`, and `issues/` and the root-level documents that no test reads. A change to `go.mod`, `go.sum`, or `go.work` is reported as module-wide, and `--all` runs every package in the unit tier. Rename detection is off, so a moved file selects the package it left as well as the one it joined. When the diff, the package graph, or the specification edits cannot be read, the selection runs the unit, component, contract, and integration tiers whole and notes why, because a narrower selection would pass on tests it never ran. `--dry-run` prints each tier's scope, the functions it runs by name, and these reports without running anything.
   - `--spec` → resolves each identifier, page code, or numbered section (`§N.M` or `N.M`) through the annotation index to its tests (see §5, "Coverage view"). Each tier that holds such a test runs. The unit tier is scoped to the packages of the unit tests the index found. When no test resolves, the unit tier runs whole. An unknown query exits 2.
   - `--pkg` → resolves through the import graph: the packages at or under each named directory are treated as changed, and the selection is that of a diff changing them, bounded by `--rdeps-depth` (default 1). A name that matches no package is reported.
2. Bound the set. `--tier` beside a discovery selector (`--changed`, `--since`, `--spec`, or `--pkg`) keeps the named tiers, and a named tier the selection does not reach runs nothing and is reported. `--gate` keeps the tiers of the named gate, whatever the other selectors: the merge gate's tiers are static, unit, component, contract, integration, and docs; the area gate's are e2e_kind, chaos, security, conformance, and docs, where `--gate area` runs the chaos tier whole rather than its core; and the release gate's are e2e_cloud, load_local, load_kind, chaos, and load_cloud, as `.claude/rules/test-coverage.md` ("Gates") lists them. `--tier` and `--gate` together keep the tiers both name. `--changed` or `--since` with neither runs only the static, unit, component, and contract tiers it reaches, which start no compose stack and no cluster, and reports the tiers it reached and left out; a gate or `--tier` runs those. `--spec` and `--pkg` with neither run every tier they resolve. `--tier` replaces the default set rather than adding to it. `--group` names a complete plan that only `--gate` narrows. `--subset` names subsets of one tier and needs exactly one `--tier`.
3. Order by tier ascending. Within a tier, group by package to maximize test-binary reuse.
4. For each tier, ensure required infrastructure is up. If `lenny-test infra status` reports the dependency stack as not running, start it (subject to `--no-infra`).
5. Execute. Stop after the first failing tier unless `--continue-on-failure` is set.
6. Emit the verdict to `tests/results/latest.json` and, if `--verdict-file` is set, to that path.

### Test temp root

Every process the harness starts inherits a temp root outside `/tmp`, because a host cleanup of `/tmp` during a run removes the fixture binaries a `TestMain` builds once and the socket directories a package reuses, and every later test in the package then fails with `fork/exec ... no such file or directory`. The harness exports the root as `TMPDIR` and `LENNY_TEST_TMPDIR`, and as `GOTMPDIR` unless the operator already set `GOTMPDIR` outside `/tmp`. The root is `$LENNY_TEST_TMPDIR` when set, otherwise the operator's `TMPDIR` when it is outside `/tmp`, otherwise `$HOME/.lenny-tmp`. A test creates a build-once fixture with `testtmp.MkdirTemp` (`tests/testinfra/testtmp`) and a Unix socket directory with `testtmp.ShortDir`, so a plain `go test` resolves the same root. The static-tier check `TestBuildOnceFixturesStayOutOfTmp_spec_17_10` refuses an `os.MkdirTemp` call in the default temp directory inside a `TestMain` or a `sync.Once`, and any literal `/tmp` parent.

### Container caching daemon

The harness ships a long-lived helper, `lenny-test-cached`, that holds testcontainers running between invocations. On first run it provisions Postgres, Redis, MinIO, an OIDC stub, a KMS stub, and an OTLP collector. On subsequent runs it reuses the same containers and applies migrations on demand. Without this daemon, each component-tier run pays a five-to-ten-second container-startup tax.

The daemon exposes a Unix socket at `${XDG_RUNTIME_DIR}/lenny-test/cached.sock`. The harness probes the socket before starting; if absent, it spawns the daemon and waits for readiness.

The daemon is opt-in via `--cached`. CI defaults to fresh containers per run for isolation. Developers default to cached for speed.

### Merge gate

The merge gate is the set of tiers a branch passes before it merges into `main`. `lenny-test gate` runs it and writes a verdict for the commit it ran on. The gate runs these tiers:

- The static tier, in full.
- The unit tier on the packages the branch changes and all their in-module dependents. A run that `--tier` restricts, the check before a merge, walks one hop: the changed packages and the packages whose build or tests import one directly (change 0172, decision 26). The verdict records the depth as `gate.rdeps_depth`, and the summary names it. A run of every tier with `--rdeps-depth` at 0 or above, and a restricted run with `--rdeps-depth 0`, narrow the walk below what the run stands for, so the verdict is `UNVERIFIED` at best. The gate's unit run passes `-race` and `-count=1` and, without `--cover`, writes no coverage profile, because no check of the gate reads one. `lenny-test --tier unit` and `lenny-test run --changed` write the profile to `tests/results/cover.out`, which `lenny-test coverage --go` and `lenny-test coverage --diff` read, so a coverage report on `main` comes from `lenny-test --tier unit` followed by `lenny-test coverage --go`. A gate run without `--cover` leaves an existing `tests/results/cover.out` as it is, so `lenny-test coverage --diff` after such a run reads the profile of the last run that wrote one; `--cover`, under "Restricted runs and coverage" below, makes the gate write it.
- The component and contract packages, and the integration tier, that the `--changed` selection against the merge base of `--base` (default `main`) and `HEAD` selects (see "Selection algorithm"). The integration tier is one Go package and runs whole when the selection reaches it. The selection reads committed changes only, so commit the work before running the gate.
- The general documentation gates of the docs tier, which check the published documentation as a whole: links, code blocks, runbooks, alert-to-runbook resolution, the ADR catalog, the quickstart, and the harness inventories. The list is `gateDocsFiles` in `cmd/lenny-test/cmd_gate.go`. The rest of the docs tier runs at the area gate.

Every tier runs whatever another tier reports, so one run reports every failure.

**Lanes.** The gate resolves its plan first and then runs the tiers in phases. The lanes of a phase run at the same time, each lane runs its tiers one after another, and the next phase starts when every lane of the phase has ended. `--layout` names the arrangement:

- `static-first`, the default: the static tier alone, then the contract tier in one lane beside the component and integration tiers in another, then the unit tier alone, then the general documentation gates. golangci-lint and the static tier's compiles never share the machine with the containers. Its validation run, gate run `40f5968e0e96924efb1c59a3` on 2026-11-25, recorded no container-start timeout and one contract test failure, of `TestPythonClientStreamingReconnect`, that a rerun on the same commit did not reproduce, so it became the default (decision 19 of change 0172).
- `unit-alone`: the static and contract tiers in one lane beside the component and integration tiers in another, then the unit tier alone, then the general documentation gates. The two tiers that start containers share a lane, so their containers never start at the same time as each other, and the unit tier, which compiles and runs the most code under `-race`, runs apart from them.
- `serial`: every tier one after another, in the order static, unit, component, contract, integration, and the documentation gates. It was the default until decision 19 of change 0172. The validation run of `unit-alone` on 2026-11-24 recorded two container-start timeouts while the static tier ran beside the container lane.

The gate runs on `main` watch the default layout (decisions 7 and 19 of change 0172). When a container-start timeout, or a failure of `TestPythonClientStreamingReconnect` that a rerun does not reproduce, recurs in two of the next few gate runs on `main`, the gate runs on `main` that follow pass `--layout serial` until the owner decides the layout.

`--go-test-p <tier>=<count>[,...]` sets the `go test -p` of the unit, component, contract, or integration tier while it shares its phase with another lane, such as `--layout static-first --go-test-p component=2,integration=2`. A tier it does not name keeps the go command's default, the number of CPUs the container sees. A count for a tier that runs alone in the layout, such as the unit tier, or any count with the serial layout, stops the command with a usage error, so the verdict records only counts the run applied. Each tier collects its own `go test` output into its own result, so the results of lanes do not interleave, and the progress lines on standard error name the tier they report. The verdict records the layout as `gate.layout`, the counts as `gate.go_test_p`, and the time from the start of the first tier to the end of the last as `gate.wall_time_ms`. Each tier keeps its own `duration_ms`, so the tiers' durations add up to more than the wall time when lanes overlap. The gate reads `HEAD` and the tree's state again after every lane of the last phase has ended. The printed summary names the layout and the wall time.

**The static tier's snapshot.** A test in a lane beside the static tier runs as the gate's user, so it could edit the worktree or move `HEAD` and restore both before its run ends, and the read of `HEAD` and the tree after the last lane would not see it. The gate therefore resolves `HEAD` to a commit once, before anything else runs, and the static tier reads that commit rather than the worktree (decision 14 of change 0172). Its checks run in a checkout of the commit, its snapshot, and the secret scan reads the commit by its ID. The snapshot is a git repository of its own: it borrows the worktree's objects through git's alternates file, carries `main` and `origin/main` at the values the worktree held when the snapshot was taken, carries the shallow boundary of a shallow clone, and its `HEAD` names the worktree's branch at the commit, or the commit itself when the worktree's `HEAD` is detached, so the static tier's git reads, such as the changed-line lint and `buf breaking`, work in it unchanged. In the gate container the snapshot lies at `/var/lib/lenny-gate/static/<8 hex digits of the worktree path>`, which stays the same from one run of a worktree to the next, so the static tier's build cache entries and golangci-lint's cache directory are warm from a worktree's second run on. The test tiers build in the worktree, so they do not reuse the static tier's compiles of the repository's packages. The container creates the snapshot before any test runs, gives it to root, removes every write bit, refreshes its index, and bind-mounts it read-only over itself, so the gate's user cannot write its files or its refs. Three writers remain: a gate that runs as root, whose tests hold `CAP_SYS_ADMIN` and can remount the snapshot; a process that uses the host Docker socket; and, in a main checkout, the gate's user through the worktree's object store, which the snapshot borrows and whose objects git does not check against their names when it reads them. A linked worktree's object store is mounted read-only. A `--here` run creates its own snapshot under the temporary directory, removes its write bits, and removes it after the run; its own user can restore the bits, so the verdict of such a run is `UNVERIFIED`. The static tier's checks still write their working files, such as the secret scan's tree and the lint's patch, under the fixture root, which the gate's user can write. The verdict records the snapshot as `gate.static_snapshot`. `lenny-test run` reads the worktree.

`--all` replaces the `--changed` selection with every package of the unit tier and every test of the component, contract, and integration tiers, whatever the diff. The unit tier of a full run lists the module's packages with the unit tier's `-race` build flag and runs all of them except the package `tests/docs` (decision 16 of change 0172). Its tests build without a tag, so `./...` would run them, and they belong to the docs tier. A selected run places the package in the docs tier as well. Of the docs tier, the merge gate runs only the general documentation gates (`gateDocsFiles`), and the rest of `tests/docs` runs at the area gate, so no merge-gate run executes the other tests of the package. [GATE-I9](issues/GATE/GATE-I9-tests-docs-gap-record-tests-fail.md) records the gap-record reconciliation tests there that failed in a full run. A package in a directory below `tests/docs` stays in the full run. A run with `--all` is a full run, and a run without it is a selected run. A full run covers what the selection misses: a dependency through a path that no package owns and no row of `tests/non-go-inputs.yaml` matches, a change to `go.mod` (which the selection reports and does not widen), and drift in the environment, for example after a change to the image or to the container's options. The verdict records a full run as `gate.all`, and its `command` ends with `--all`. "The gate on `main`" in `.claude/rules/git-workflow.md` states when a full run happens on `main`.

The verdict's `gate.selection` records what the gate ran of each test tier its plan selected: `{"whole": true}` for a tier it ran whole, with `excludes` naming the package directories it left out, or the number of package patterns it ran whole (`packages`) and of test functions it ran by name in other packages (`functions`), where a count of zero is omitted. A full run records every tier as whole, and its unit tier with `"excludes": ["tests/docs"]`, the package it left out. A tier the plan did not select is absent. The gate's printed summary names the run as selected or full and shows each tier's selection beside its result.

**Environment.** The gate runs in one canonical Linux environment: a container built from `tests/gate/Dockerfile`. The image pins Go at the version `go.mod` names, Python, Helm, `buf`, `controller-gen`, `golangci-lint`, `gofumpt`, `goimports`, the protobuf plugins, the envtest binaries for Kubernetes 1.31.0, the Docker CLI, `jq`, git, and a C toolchain, at the versions the workflows and `scripts/setup-dev.sh` pin, and gitleaks at the release the Dockerfile names. The base images (`golang`, `python`, and `docker` for the CLI) are pinned by the digest of their multi-arch index, and every downloaded binary is checked against the checksum its publisher releases, including the SHA-512 that controller-tools publishes for envtest. The image tag is a digest of the Dockerfile, so a changed pin builds a new image on the next run. On the host, `lenny-test gate` does the following:

1. It builds the image when no image with that tag exists, and records the ID of the image it built under the user's cache directory (`lenny-test/gate-images`). Before it reuses an image it checks that the tag still names the recorded ID, and it rebuilds when it does not. `--rebuild` builds the image again. The container runs the image by that ID.
2. It mounts the worktree at its host path. For a linked worktree, it also mounts the main checkout's git directory read-only at its host path, so git works inside the container. It sets `GIT_OPTIONAL_LOCKS=0` and `GOFLAGS=-buildvcs=false`, and `GIT_NO_REPLACE_OBJECTS=1`, so a replace ref that a test plants in the `.git` directory of a main checkout cannot change what a later run reads at the merge base. On a Docker Desktop file share a rename over a file is not atomic to a concurrent reader, so a `git status` that rewrites `.git/index` while parallel `go build` runs read it for their VCS stamp fails those builds. No test reads the VCS stamp.
3. It points `TMPDIR` and the fixture root (`LENNY_TEST_TMPDIR`) at `/var/tmp/lenny-test`, a directory on the container's own file system. On every host that file system enforces file modes, makes a rename over a file atomic to a concurrent reader, and shows an unlink in the next directory listing, which a Docker Desktop file share does not do reliably. The path is short, so a Unix socket under a test's `t.TempDir()` stays below the 108-byte limit of Linux.
4. It mounts a shared fixture directory, `/tmp/lenny-gate-<8 hex digits>` with one directory per worktree, at its host path and names it in `LENNY_TEST_SHARED_TMPDIR`. A test that bind-mounts a fixture into a testcontainer creates the fixture with `testtmp.SharedDir`, which uses this directory, so the bind mount names a path the host daemon resolves. Docker Desktop shares `/tmp` with its VM. The directory lies outside the worktree so that the static checks that walk the tree do not read fixtures other checks are writing. The container empties it before each run.
5. It keeps the Go module cache and the build cache in the named volumes `lenny-gate-gomod` and `lenny-gate-gocache`, so only the first run downloads and compiles from cold. The container runs `go mod verify` against `go.sum` before it compiles anything from the module cache. Each run builds several build-tag sets and a `-race` build into the build cache, and Go trims only entries unused for five days, so the build cache volume has a size cap. Before the gate container starts, it measures the volume with `du -sk` in a short container of the gate image. When the volume holds more than the cap, it empties the volume with `go clean -cache` in another short container and logs one line that names the size it measured. The gate run that follows the cleanup compiles from cold. The cleanup does not run while any container has the volume mounted (`docker ps --filter volume=lenny-gate-gocache`), because a gate running in another worktree builds from the same volume; the gate then logs that the volume was not emptied and runs with the cache as it is. Each short container runs its command under `timeout`, so a container that overruns ends on its own. The cap defaults to 30 GB, where 1 GB is 10^9 bytes. `--gocache-cap-gb <n>` sets it for one run, `LENNY_GATE_GOCACHE_CAP_GB` sets it when the flag is absent, and 0 turns the check off. A cap that is negative, above 1,000,000, or not a whole number stops the command with a usage error. A measurement, listing, or cleanup that fails logs a warning, and the gate runs with the cache as it is. A `--here` run does not use the volume, skips the check, and ignores the cap.
6. It gives the container the host Docker socket, so the testcontainers of the component and integration tiers start on the host daemon. The container joins the Docker host's network namespace (`--network host`), where the testcontainers publish their ports, and `TESTCONTAINERS_HOST_OVERRIDE` is `127.0.0.1`, so a test reaches a fixture at `127.0.0.1` as it does on a host. The Redis cluster fixture, whose nodes announce `127.0.0.1`, and the Docker-backed k3s, whose kubeconfig names `127.0.0.1`, depend on this. `--no-docker-socket` withholds the socket.
7. It gives the container `CAP_SYS_ADMIN`, unmasks the `/proc` paths Docker masks (`--security-opt systempaths=unconfined`), and runs it without an AppArmor profile, so the runtime supervisor tests can create user, PID, mount, and IPC namespaces with `unshare` and mount a fresh `/proc` in them. A Linux host that restricts unprivileged user namespaces, such as Ubuntu 24.04 with `kernel.apparmor_restrict_unprivileged_userns=1`, refuses those namespaces whatever the container's options. The gate-main workflow sets that setting to 0 on its runner before the gate runs (§20.8.1), and a local Linux host with the restriction needs the same setting (GATE-I31). The runtime supervisor's fuzz driver, which the unit tier runs, is built with AddressSanitizer by the image's GCC 12 when the toolchain links and runs a sanitized program. That sanitizer runtime can fail to start, printing only `AddressSanitizer:DEADLYSIGNAL`, on an x86-64 kernel whose `vm.mmap_rnd_bits` is above 28, such as 32, the value the kernels of GitHub's Ubuntu runners boot with when nothing lowers it. Whether a start fails depends on where the randomized layout places the program, so the failure comes and goes between runs. The setting belongs to the host's kernel and the container's options do not change it. The gate-main workflow sets it to 28 on its runner before the gate runs (§20.8.1), and a local Linux host with a larger value needs the same setting (GATE-I33). When the sanitizer check fails, for that reason or another, the build falls back to stack protection and fortified string calls. The build writes the flag set it chose to `fuzz.flags` next to the driver, and `TestRuntimeSupervisorBoundedFuzz_spec_28_5_3` logs it. In a container of the gate image that `lenny-test` starts, which carries `LENNY_GATE_IMAGE`, the test fails when the build fell back, and the failure prints the output of the sanitizer check, which the build keeps in `fuzz.sancheck.log`. Outside the gate image the fallback is allowed and logged (GATE-I34).
8. It runs the gate as the user that owns the worktree rather than as root. The container starts as root, creates a user with the worktree owner's user and group IDs and the Docker socket's group as a supplementary group, gives it the fixture root and the cache volumes, and drops to it with `setpriv`. Tests then run unprivileged, as they do on a developer host: `initdb` refuses to run as root, and the runtime supervisor tests derive the adapter's user ID from their own. Files the gate writes into the worktree, the verdict among them, belong to the worktree's owner. A worktree that root owns runs the gate as root.
9. It resolves `HEAD` to a commit once and passes the commit on as `LENNY_GATE_COMMIT`, builds `lenny-test` inside the container from that commit, makes the static tier's snapshot of the commit with `lenny-test static-snapshot` and locks it (see "The static tier's snapshot" above), fills golangci-lint's cache in the snapshot with `lenny-test lint-cache-fill`, which runs the whole-tree lint run of the static tier with its arguments and discards the report, and then runs `lenny-test gate --here`, which runs the tiers in the current environment. The build exports the commit with `git archive` into a new directory under `GOTMPDIR` on the container's own file system, and stops when the export holds another number of files than the commit's tree, as an `export-ignore` attribute would cause. In the export it runs `go mod verify` and `go build` with `GOWORK=off` and `-mod=readonly`, so a `go.work` file and a `vendor` directory play no part, and with a build cache of its own: a new, empty directory under `GOTMPDIR`. The container removes the export and that build cache after the compile (owner's answer to GT-15, 2026-11-20). Root then installs the binary at `/usr/local/libexec/lenny-gate/lenny-test`, owned by root and read-only, and the cache fill and the gate run that file, so no test can replace the binary that a check of the static tier runs again. The test tiers of every gate run can write the build cache volume, so a build of `lenny-test` from the volume could link an entry that an earlier run's tests wrote, and a test of an earlier run in the same worktree could leave an untracked Go file there. The program that runs the tiers and decides the verdict is therefore compiled only from the committed tree, the module cache, and the image's toolchain. An uncommitted edit of the harness does not reach the gate's own binary, so commit it before running the gate. A cold compile of `lenny-test` took about nine seconds in the gate image when it was measured on 2026-11-20. The private cache covers that one compile. Every other go command of the run, including the builds of the test tiers, the static tier's checks, and the cache fill's golangci-lint, still uses the build cache volume, so an entry a branch's tests write can still change what another test builds or what the lint reads in a later run, and the verdict reports the outcome of those builds. The module cache volume also stays writable to the gate user, and `go build` checks a module's recorded hash rather than its extracted files, so a process that writes the volume between `go mod verify` and the compile, such as a test of a gate container that another worktree runs at the same time or a container that a test starts through the host Docker socket, can still change the source the compile reads. Between the fill and the gate, root bind-mounts golangci-lint's cache directory on the build cache volume read-only over itself, so the static tier's lint runs read the filled cache and no test tier can write it (owner's answer to GT-11, 2026-11-20). The gate user holds no capability after `setpriv`, and the kernel locks a mount that a user namespace inherits, so a test cannot remount the directory writable, including from a namespace it creates. golangci-lint completes a run against the read-only cache, logging a warning for each result it cannot store. A fill that does not finish, such as one the kernel stops for lack of memory, logs one warning line and the gate continues. The static tier's golangci-lint runs then use a private, empty cache that the static tier creates for that run under the fixture root and removes after the runs, and the shared cache stays read-only. Against a shared cache that a stopped fill left incomplete or never initialized, golangci-lint can exit non-zero on a clean tree, and the private cache removes that failure. The runs then start with no cached golangci-lint results, alongside the other checks of the static tier, so they take longer and can still be stopped for lack of memory, which fails the tier. Their findings match those of runs against a filled cache. The other checks of the static tier, including the branch's scripts under `scripts/` and the static tier's Go test packages, run as the gate user at the same time and can write the private cache. The static tier's detail in the verdict and a note in the gate's summary record the fallback. A mount that fails stops the gate. The mount covers only the test tiers of a gate that runs as the worktree's owner. These can still write the cache: a gate that runs as root, whose tests hold `CAP_SYS_ADMIN`; a process that uses the host Docker socket to mount the volume in another container; the fill itself, which runs `lenny-test` as the branch builds it, including the packages it imports, which the merge-gate review rule leaves out; and the fill of a gate container another worktree starts at the same time. The owner accepted these limits on 2026-11-20 (owner's answer to GT-16). The Go build cache on the same volume stays writable to the test tiers.

**Restricted runs and coverage.** `--tier <name>[,<name>...]` restricts a run to some of the merge gate's tiers: static, unit, component, contract, integration, and docs, where docs stands for the general documentation gates. The selection of each named tier is the same as in an unrestricted run, the tiers the list leaves out are recorded as not selected, and the verdict records the list as `gate.restricted_to`, the run history records it as `restricted_to`, and the printed summary states that the verdict does not stand for every tier of the merge gate. A restricted run never sets the base of the gate on `main` ("The gate on `main`" in `.claude/rules/git-workflow.md`). A name that is not one of those tiers stops the command with a usage error. `--cover` writes a coverage profile to `tests/results/cover.out` that merges the unit run's profile with the coverage the component and contract runs record of the changed packages, and `lenny-test coverage --diff` reads it there. A `--here` run writes it to the path `LENNY_COVER_PROFILE` names when that variable is set; the gate container does not receive the host's environment, so the host half refuses `--cover` when `LENNY_COVER_PROFILE` names another path, and either half refuses it when the variable is set empty. The run removes an earlier profile first. When the run wrote no profile, because its selection held no unit tier or its unit tier ran only test functions by name, it writes a profile that covers nothing, so the coverage check reads this run's result. The verdict records `gate.cover`, the profile as `gate.cover_profile`, and the profile's SHA-256 as `gate.cover_profile_sha256`, which the run history and the printed summary also carry. Change 0181 (CV-1 to CV-3, decision 4) sets how the component and contract coverage is recorded. The changed packages of each of the component and contract tiers are the module's packages that hold a non-test Go file the branch adds or changes against the base the run compares with, outside a tier's test directory, `testdata/`, and `vendor/`, as `go list` loads them with the tier's build tag. Each `go test` invocation of the component and contract tiers runs with `-covermode=atomic`, `-coverpkg` naming the tier's changed packages, and a profile of its own in a directory the run creates under the temporary directory, outside the checkout. After the last tier, and before the run hashes the profile, the gate merges into `tests/results/cover.out` the profiles that the run's invocations were given, summing the counts of a block that several profiles name, and removes the directory; a run whose unit tier wrote no profile merges them into an empty profile. The merge reads no other file, so a profile an earlier run left under `tests/results/`, and a file of another name that a test writes into the directory, are not merged. The test binaries also use the temporary directory, so a test can still write to a profile path the run gave an invocation, which is the limit that the branch under test runs its own tests. A tier with no changed package runs without coverage. A run that cannot list the changed packages or create the directory does not run the component and contract tiers and fails them. A profile that cannot be read or merged fails its tier, and the tier records the reason as `coverage_error`, so `lenny-test coverage --diff` refuses the profile and `lenny-test gate --rerun-failed` refuses to rerun the tier. The verdict records the tiers whose coverage the profile holds as `gate.cover_tiers`, the run history records them as `cover_tiers`, and the printed summary and the note of `lenny-test coverage --diff` name them. Before it measures on a tree without uncommitted changes to tracked files, `lenny-test coverage --diff` finds the latest gate run with `--cover` on the commit `HEAD` names, in the run history and that run's verdict (decision 18 of change 0172). It refuses the profile it reads when the profile's SHA-256 differs from the one that run recorded, which happens when a later run, such as `lenny-test run --changed`, rewrote the profile. It also refuses the profile when that run ran on a tree with uncommitted changes or recorded no hash. When no gate run with `--cover` on the commit is recorded, it refuses a profile whose SHA-256 a gate run with `--cover` on another commit recorded, and otherwise measures the profile and says that it did not check it against a verdict. On a tree with uncommitted changes to tracked files, which no gate verdict on `HEAD` describes, it measures the profile with the same note, unless `--require-gate` is given or a gate run whose verdict is not `PASS` wrote the profile, as the following sentences state. The profile of `lenny-test run --changed` or `lenny-test --tier unit` therefore serves the developer loop and the `unit` job of `.github/workflows/pr.yml`. Whatever the tree's state, it refuses a profile that a gate run whose verdict is not `PASS` wrote: the profile of the latest gate run with `--cover` on `HEAD` when that run's verdict is `FAIL`, `UNVERIFIED`, or missing, and, on a tree with uncommitted changes, a profile whose SHA-256 was last recorded by a gate run whose verdict is not `PASS` (decision 24 of change 0172). `--require-gate` makes the check one a merge can rely on (decision 23 of change 0172). With it, `lenny-test coverage --diff` refuses when no gate run with `--cover` on `HEAD` is recorded, and uncommitted changes do not skip the check, because the lines it measures are the committed ones and the profile still has to be the one the latest gate run with `--cover` on `HEAD` wrote. With it, the check also refuses the profile of a gate run whose `gate.restricted_to` leaves out any of the static, unit, component, and contract tiers, the tiers of the v1 merge policy's run, and its message names the tiers the run ran and the ones it left out (decision 25 of change 0172). A run that `--tier` did not restrict, such as a full run, records no `gate.restricted_to` and is accepted. The note printed for an accepted profile names the tiers `--tier` restricted the run to, or says that it ran every tier of the merge gate its selection reached. `--require-gate` applies only to `--diff`. The check runs before the command looks for changed `.go` files, so it holds for a branch that changes none. After a refusal, run the gate with `--cover` again. The `--json` output carries the outcome of the check as `gate_check`. The check detects a stale or rewritten profile; it is no defense against the branch under test, whose test binaries write the profile and whose tests can write `tests/results/`. During the v1 program a code branch runs `lenny-test gate --tier static,unit,component,contract --cover` and then `lenny-test coverage --diff main --threshold 0.80 --require-gate` on its head with `main` merged in before it merges, as the v1 merge policy in `.claude/rules/git-workflow.md` states. The gate on `main` uses neither option. `lenny-test coverage --diff` counts the changed lines the profile marks coverable, and, for a changed production file the profile does not hold, the changed code lines in its function bodies, as uncovered. Test files, generated files, and the files of a tier's test directory under `tests/` add nothing. A diff with no such line, such as one that changes only tests, passes.

`lenny-test gate merge` is `lenny-test gate`: the command runs the merge gate and writes the gate's verdict file. Its unit, component, contract, and integration tiers are the `--changed` selection against the merge base of `--base` within the merge gate's tiers (`run --changed --gate merge`), and it runs the static tier and the general documentation gates on every branch whatever the diff, which `run --changed --gate merge` does not. Without `--cover`, its unit tier writes no coverage profile, and the unit tier of `run --changed --gate merge` writes one. The area and release gates have no gate command yet, so `lenny-test gate area` and `lenny-test gate release` exit with a usage error that names `lenny-test --gate area` and `--gate release`, which run those gates' tiers. Any other positional argument is refused with a usage error.

**Rerunning failed tests.** `lenny-test gate --rerun-failed` reruns the tests that failed in the latest gate run on the commit `HEAD` names, so a test that fails under load, such as a container-start timeout, costs a rerun of that test rather than of the whole gate (change 0172, decision 26). It runs in the gate container like the gate; the container builds `lenny-test` from the commit and skips the static tier's snapshot and the golangci-lint cache fill, which a rerun does not read. It reruns each failed top-level test by name in its tier, `--rerun-count` times (default 3), stopping a tier at its first run that fails or that does not report the test as passed, and writes a verdict whose `gate.rerun_of` names the original run, the count, and each test's runs and passes. The verdict carries the original run's `gate.restricted_to`, `gate.selection`, `gate.rdeps_depth`, and coverage profile, records the original's passing tiers as passed in it, and is `PASS` when every run of every test passed, in the gate image, on a clean tree whose `HEAD` did not move. When the original run's unit tier failed and the run wrote a coverage profile, the profile lacks the lines the failed tests would have reached after the point where they failed, so the first rerun of the failed unit tests writes a profile of its own, and when every rerun passes it is merged into the original's profile; the verdict records the merged profile's hash as `gate.cover_profile_sha256` and the original's as `gate.rerun_of.cover_profile_sha256`. A rerun of failed component or contract tests writes no profile, so the profile keeps lacking the lines those tests would have reached after the point where they failed. `lenny-test coverage --diff --require-gate` accepts the profile through a passing rerun when the run it reran is a gate run on the same commit, on a clean tree, that is not itself a rerun, and that recorded the hash and the tier restriction the rerun names. The command refuses, writing no verdict, a tree with uncommitted changes, a commit with no gate run, a run whose verdict is not `FAIL`, a run on a dirty tree or with a reason under `gate.unverified`, a run of a `lenny-test` that does not record `gate.package_failures_recorded`, a failed static tier or documentation gate, whose checks read the commit and do not change on a rerun, a tier whose `package_failures` names a package that failed outside a test (a build or setup failure, a test binary that failed with no failed test, or a test binary that exited, panicked, or timed out while a test ran, which left the tests after it unrun), a tier whose `coverage_error` records a coverage profile the run could not merge, a tier whose failures are not each recorded, and a profile that a later command rewrote. It also refuses `--all`, `--base`, `--cover`, `--go-test-p`, `--layout`, `--rdeps-depth`, and `--tier`, which it takes from the original run. Each tier of a verdict records the packages that failed outside a test as `package_failures`. A test that failed in the original run and passed in a run of the rerun is flaky, and the rerun's summary prints a `file:` line for it that names the test, the original run, and the rerun. A merge that relied on the rerun files an issue under the test's area code naming the test and both runs, or adds the runs to the open issue for that test (change 0172, decision 30), as "Flaky tests" in `.claude/rules/working-practices.md` states for every run in which a test fails and then passes on the same commit.

**The gate on `main` in CI.** The workflow `.github/workflows/gate-main.yml` runs the gate on `main` on a GitHub-hosted runner (change 0172, decision 27): on each push to `main`, a selected run against the latest head commit on `main` of the workflow's successful runs, selected or full; once a week, and when started by hand with `full`, a full run. Before its first successful run, the base is `64d2b7c3a`, the commit of the latest `PASS` of the local gate on `main`. Selected runs queue in the concurrency group `gate-main` and full runs in `gate-main-full` (change 0172, decision 29), and neither group cancels a run in progress, so the pushes that land during a selected run, and a pending selected run that a newer push replaces, are covered by the next selected run, and a full run runs beside the selected runs on its own runner without being cancelled by a push. Each run's title names its kind, which the merge check reads. The workflow runs the `serial` layout on the runner's 4 vCPUs, restores the Go module cache into the `lenny-gate-gomod` volume from an Actions cache keyed on `go.sum`, uploads the verdict, the run history, and the log as artifacts, and writes the summary to the run's summary page. §20 ("Merge gate on `main`") lists its settings, and "The gate on `main`" in `.claude/rules/git-workflow.md` states how its result gates a merge.

**Runs that cannot stand for the commit.** The verdict is `UNVERIFIED` at best, with a non-zero exit code, in the following cases, and the `gate.unverified` list records the reason for each:

- The run is outside the gate image. `lenny-test gate --here` checks that `LENNY_GATE_IMAGE` names the image `tests/gate/Dockerfile` defines at the commit, and that the image's marker file `/etc/lenny-gate/image` names the same tag. A `--here` run on a host, including a Linux host that has the toolchain, fails that check. It runs every tier and reports their results, which helps while iterating, but it does not yield a merge verdict.
- The tree has uncommitted changes, so the tiers did not run on the commit.
- The merge base that `--base` gives is not the merge base of `HEAD` with `main`, or with `origin/main` in a clone that has no `main` (owner's answer to GT-18, 2026-11-20). The changed-line lint of the static tier reports findings only on the lines changed since the merge base of `--base`, and the golangci-lint register raise check lists only the raises since it, so a `--base` that is a range, or a ref past the commit that raised the register, would otherwise let a `PASS` hide a finding or a raise. The gate resolves both merge bases before the static tier runs, records them as `gate.merge_base` and `gate.integration_merge_base`, and passes the commit of the first, rather than the ref, to the static tier and to the selection of the changed tiers. It reads the integration branch by its full ref name, `refs/heads/main` or `refs/remotes/origin/main`, so a tag named `main` cannot stand in for it. A merge base that cannot be resolved on either side also keeps the verdict from `PASS`, and `lenny-test gate --base ""` stops with a usage error.
- `HEAD`, whether the tree has uncommitted changes, or either merge base differs after the last tier from what the gate read before the static tier. The tiers run the branch's code, which can move a ref or edit the tree and restore it.
- `HEAD` at the start of `lenny-test gate --here` is not the commit the container resolved it to before it built `lenny-test`.
- The gate's user can write the static tier's snapshot, or owns it and can restore its write bits, as with the snapshot of a `--here` run.
- `--rdeps-depth` narrowed the unit tier's walk of dependents below the depth the run stands for, as the list of tiers above states.

A `FAIL` or `INCONCLUSIVE` verdict stays as it is in each case.

**Isolation.** The gate container is not an isolation boundary. It mounts the host Docker socket, so a test in it can do anything it could do on the host, including starting a privileged container. The container's own options add no reach beyond the socket's: `CAP_SYS_ADMIN`, the unmasked `/proc` paths, the absent AppArmor profile, and the host network namespace each grant less than a privileged container the socket can start. Run the gate only on code you would run on the host.

**Tiers the gate cannot run.** A tier the gate selects but cannot run in its environment, such as the component tier without a reachable Docker daemon or without the envtest binaries, is recorded with status `unverified` and a reason that opens with `not run:`, and it is listed under `gate.not_run`. A selected tier that reports `skipped` is recorded the same way. Either one keeps the verdict at `UNVERIFIED`, so the gate is not green.

**Verdict.** The gate writes `tests/results/gate-<run>.json` and `tests/results/gate-latest.json` in the format of §7, and appends the run to `tests/results/history.jsonl`. `trigger.git_revision` is the commit the gate ran on, and every tier carries its result and its failures. The `gate` object adds the base ref, the merge base the static tier compared with for it, the merge base of `HEAD` with the integration branch, whether the tree had uncommitted changes (`dirty`), the environment (the image tag and ID, or the host), whether the run was a full run (`all`), each tier's selection (`selection`), the layout (`layout`), the `go test -p` counts (`go_test_p`), the tiers' wall time (`wall_time_ms`), the tiers a restricted run ran (`restricted_to`), whether the run wrote a coverage profile (`cover`), where (`cover_profile`), its SHA-256 (`cover_profile_sha256`), and the tiers whose coverage it holds (`cover_tiers`), the static tier's snapshot (`static_snapshot`), the tiers not run (`not_run`), and the reasons the verdict cannot stand for the commit (`unverified`). The exit code is 0 for `PASS`, 1 for `FAIL`, 2 for `INCONCLUSIVE`, and 3 for `UNVERIFIED`.

**Merge policy.** A branch merges into `main` only on a `PASS` verdict for its head commit, and `main` stays green: a merge-gate failure on `main` is fixed or reverted before any other branch merges. `.claude/rules/git-workflow.md` and `.claude/rules/test-coverage.md` ("Gates") state the policy, including the area and release gates that run the tiers outside the merge gate.

**Changes to the gate.** The container builds `lenny-test` from the branch under test, so a branch that changes the harness is judged by its own version of it. A branch that changes the gate's own files is therefore reviewed with the `review` skill before it merges, as `.claude/rules/git-workflow.md` ("Review changes to the merge gate") states, which names the files.

**Running the gate on macOS.** The runtime supervisor checks of the static tier build a Linux binary and skip on any other host, and a cgo link step depends on the host's C toolchain and SDK. On macOS the gate therefore runs in the container:

1. Install Docker Desktop, or another runtime that serves the Docker socket at `/var/run/docker.sock` to containers.
2. From the worktree, run `go run ./cmd/lenny-test gate`, or `lenny-test gate` when the harness is installed.
3. Read the summary the command prints, and the verdict file it names.

The first run builds the image and fills the caches, which takes several minutes. Later runs reuse both.

**`lenny-test run` in the gate container.** `lenny-test run --container` runs a `run` selection inside the gate image, with the setup the gate gives its container: the worktree and the main checkout's git directory mounted at their host paths, the module and build cache volumes, the host Docker socket and network namespace, and the worktree owner's user. Inside the container, the owner's user builds `lenny-test` from the working tree and runs `lenny-test run` with the same arguments, without `--container`. The host checks the flags and the selector before it builds or starts the image. `lenny-test run --since main --container` therefore runs the static, unit, component, and contract tiers that the branch reaches in the environment the gate uses, which is the developer loop on a macOS host, where the `-race` builds of the unit tier can fail to link against the SDK, a mismatch between the Go toolchain and the SDK outside the repository. The run reads uncommitted changes as a `run` on the host does, writes its usual verdict to `tests/results/latest.json`, and yields no merge verdict. The gate exports the commit to build its harness, and fills golangci-lint's cache on the build cache volume before it mounts that cache read-only. `run --container` does neither: it keeps its golangci-lint results in a volume of its own, `lenny-run-lintcache`, and mounts the gate's lint cache directory read-only before any of its code runs, so its lint and its tests do not write what a later gate run reads. It also has a shared fixture directory of its own, `/tmp/lenny-run-<8 hex digits>`, which it empties when it starts, so a gate that starts in the same worktree does not empty a run in progress. The container's working directory is the worktree root, so a relative `--verdict-file` resolves against the root, and a path outside the worktree is not mounted. The host's environment does not reach the run, so a variable such as `LENNY_COVER_PROFILE` or `GOFLAGS` set on the host takes no part.

---

## 7. Verdict format and machine-readable output

Every `lenny-test` invocation writes `tests/results/latest.json`. The format is stable and versioned.

```json
{
  "version": 1,
  "run_id": "01HV9X0ZW1ZF7K8Q1V2T3M4N5P",
  "started_at": "2026-05-13T11:00:00Z",
  "finished_at": "2026-05-13T11:02:13Z",
  "duration_ms": 133012,
  "command": "lenny-test --changed --gate merge",
  "trigger": {
    "mode": "changed",
    "git_revision": "abc1234",
    "changed_paths": ["pkg/store/session/session.go", "migrations/0042_session_lifetime.sql"],
    "resolved_packages": ["pkg/store/session", "migrations/"],
    "resolved_specs": ["4.2", "7.1", "12.3"]
  },
  "infrastructure": {
    "compose_profile": "default",
    "kind_cluster": null,
    "container_cache": "warm"
  },
  "tiers": {
    "static":      { "status": "pass", "duration_ms": 4200, "total": 18, "failed": 0 },
    "unit":        { "status": "pass", "duration_ms": 6100, "total": 412, "failed": 0 },
    "component":   {
      "status": "fail",
      "duration_ms": 18500,
      "total": 47,
      "passed": 45,
      "failed": 2,
      "skipped": 0,
      "failures": [
        {
          "test": "TestSessionStoreConcurrentClaim",
          "package": "tests/component/stores",
          "file": "tests/component/stores/session_store_test.go",
          "line": 142,
          "spec_sections": ["POOL-R5", "§4.2", "§4.6"],
          "diagnosis": "SELECT ... FOR UPDATE SKIP LOCKED returned an already-claimed row. ...",
          "error": "expected session claimed by gateway-1, got gateway-2",
          "duration_ms": 340,
          "stdout_tail": "...",
          "rerun_command": "lenny-test --pkg pkg/store/session --test TestSessionStoreConcurrentClaim"
        }
      ]
    },
    "integration": { "status": "skipped", "reason": "lower-tier-failure" },
    "e2e_kind":    { "status": "skipped", "reason": "not-requested" }
  },
  "verdict": "FAIL",
  "next_action": "Fix 2 component-tier failures in pkg/store/session. See spec sections 4.2 and 4.6 and tests/component/stores/session_store_test.go.",
  "spec_section_status": {
    "4.2": "FAIL",
    "4.6": "FAIL",
    "12.3": "PASS"
  }
}
```

### Field semantics

- `verdict` is one of `PASS`, `FAIL`, `INCONCLUSIVE`, and `UNVERIFIED`. `INCONCLUSIVE` means the harness could not complete the run (for example, infrastructure failed to start), and the harness exits 2. `UNVERIFIED` means a check could not reach a conclusion, so the run establishes neither success nor failure, and the harness exits 3.
- `tiers.<name>.status` is one of `pass`, `fail`, `skipped`, `inconclusive`, `unverified`, and `not-selected`. `skipped` carries a `reason`. `inconclusive` marks a tier whose failure the harness classified as infrastructure-class rather than a test failure. `unverified` marks a tier in which a check could not reach a conclusion.
- `next_action` is one short, machine-readable sentence describing what the implementing agent should do next.
- `spec_sections` lists what the failing test's `// spec:` annotation cites, read from the annotation index (§5): its identifiers, then its section numbers written `§N.M`. A failing subtest reports the annotation of its top-level test.
- `spec_section_status` aggregates test results by the values of `spec_sections`. An agent working on section 4.2 or on a requirement reads this field to know whether it is currently green.
- `rerun_command` is a copy-paste-ready command that runs the single failing test.

### Auxiliary formats

- `--output junit` emits JUnit XML for CI integration.
- `--output tap` emits TAP for terminal display.
- `--output human` emits a colorized summary suitable for an interactive terminal.

### Telemetry

Every run writes a row to `tests/results/history.jsonl` (gitignored). The harness uses this history for flakiness analysis (§21).

---

## 8. Test selection groups

`tests/groups.yaml` defines named selection groups. The same file backs `lenny-test --group <name>` and the CI pipeline.

```yaml
version: 1
groups:
  pr:
    description: The merge gate's tiers, run whole.
    selectors:
      gate: merge               # static, unit, component, contract, integration, docs

  pr-fast:
    description: Developer inner loop. Target wall-clock under 90 seconds.
    selectors:
      changed: true
      tiers: [static, unit, component]

  nightly:
    description: Nightly gate. Includes full e2e on Kind plus path-specific load_kind. The load_cloud tier is intentionally excluded.
    selectors:
      include_tiers: [static, unit, component, contract, integration, e2e_kind, e2e_cloud, load_local, load_kind, chaos, security, conformance, docs]
      cloud_subset: critical-path
      load_kind_subset: per-phase-baseline

  pre-release:
    description: Release gate. Full e2e, full load_local + load_kind + load_cloud, full chaos, security pentest driver.
    selectors:
      include_all_tiers: true
      cloud_subset: full
      load_cloud_scale: production
      load_baselines:
        compare_against: prior-release
        regression_threshold_pct: 15

  phase-3.5-gate:
    description: Phase 3.5 sign-off (admission policies, mTLS, lenny-ops first deploy).
    selectors:
      spec_sections: [4.6.1, 4.6.3, 13.1, 13.2, 17.2, 25.4]
      tiers: [static, unit, component, e2e_kind]

  phase-8-gate:
    description: Phase 8 sign-off (checkpoint, drain-readiness webhook, MinIO outage handling).
    selectors:
      spec_sections: [4.4, 4.5, 7.3, 12.5, 17.7]
      tiers: [static, unit, component, integration, chaos]

groups_post_v1:
  - a2a-adapter
  - multi-cluster
  - kata-microvm-isolation
```

Phase-gated groups (`phase-3.5-gate`, `phase-8-gate`, etc.) exist for every milestone in the build sequence. They are the executable definition of "phase complete" used by the implementing agents.

### Subset definitions

Subsets are concrete sets of test names listed under `tests/groups.subsets.yaml`. Subsets are referenced by `subset: <name>` in groups. Subset definitions are reviewed when added or modified.

---

## 9. Local dependencies

The infrastructure runs on macOS (Intel and Apple Silicon) and Linux. Windows is supported through WSL2. The list below is the union of all dependencies; a developer working in the tiers from static to integration needs only the core set.

### Core (required for the tiers from static to integration)

| Tool | Minimum version | Purpose |
|:-----|:---------------:|:--------|
| Go | 1.22 | Build the platform and run unit/component tests |
| Docker (or compatible: Colima, Rancher Desktop, OrbStack) | 24.0 | Container runtime for testcontainers and compose |
| docker compose | v2.20 | Integration stack |
| make | any | Build orchestration |
| git | 2.40 | VCS |
| jq | 1.6 | JSON tooling in scripts |
| protoc | 25.0 | Generate gRPC stubs |
| buf | 1.30 | Proto linting and breaking-change detection |
| openssl | 3.0 | Self-signed mTLS certs in dev |
| sqlc or pgx codegen | latest | SQL codegen for migrations |
| golangci-lint | 2.12 | The static tier lint |
| migrate (or atlas, or goose) | latest | Run migrations |

### Local Kubernetes (e2e_kind, chaos, security, and load_kind)

| Tool | Minimum version | Purpose |
|:-----|:---------------:|:--------|
| kubectl | 1.28 | Cluster interaction |
| Kind | 0.22 | Ephemeral local clusters |
| Helm | 3.13 | Chart install |
| helm-unittest | 0.4 | Chart template assertions |
| cert-manager CLI (cmctl) | 1.13 | mTLS PKI ops in tests |
| kuttl (optional) | 0.15 | Declarative e2e assertions |
| stern (optional) | 1.27 | Pod log multiplexing during debugging |

### Cloud Kubernetes (e2e_cloud)

| Tool | Purpose |
|:-----|:--------|
| gcloud SDK | GKE cluster lifecycle, Cloud KMS, Cloud DNS, Cloud SQL, GCS |
| aws CLI v2 | EKS cluster lifecycle, AWS KMS, Route 53, RDS, S3 |
| az CLI | AKS cluster lifecycle, Azure Key Vault, Azure DNS, Azure Database for PostgreSQL, Azure Blob Storage |
| eksctl | EKS-specific cluster bring-up convenience |
| terraform | Optional, for reproducible cluster bring-up across providers |
| kubectl auth plugins | `gke-gcloud-auth-plugin`, `aws-iam-authenticator`, `kubelogin` (Azure AD) |

CI provisions credentials for each provider through OIDC federation rather than long-lived keys. Developers running cloud tests locally use `gcloud auth application-default login`, `aws sso login`, and `az login` against project-specific dev tenants.

### Load and chaos

| Tool | Purpose |
|:-----|:--------|
| k6 | load_kind and load_cloud scenarios |
| vegeta (optional) | Burst HTTP load |
| toxiproxy | Latency/failure injection between services |
| chaos-mesh (cloud only) | Chaos in real clusters |

### Security (security tier)

| Tool | Purpose |
|:-----|:--------|
| OWASP ZAP | API fuzzing |
| kubeaudit | Pod-spec compliance |
| kube-bench | CIS Kubernetes benchmark |
| trivy | Image CVE scanning |
| cosign | Image signing verification |

### Documentation (docs tier)

| Tool | Purpose |
|:-----|:--------|
| Ruby + Jekyll | Build `docs/` |
| markdown-link-check | Link validation |
| vale (optional) | Prose linting per `.claude/rules/doc-style.md` |

### Setup automation

`scripts/setup-dev.sh` (deliverable in Phase 2 of the test-infrastructure build, §13) detects the host platform and installs the core set via the appropriate package manager (Homebrew on macOS, apt or dnf on Linux, scoop in WSL2). It refuses to run as root, refuses to overwrite existing installs without `--force`, and produces a single-line per-tool status table at the end.

`scripts/setup-cluster.sh` provisions a fresh Kind cluster with the Lenny test profile (single control plane, two workers, CNI with NetworkPolicy support). It is idempotent.

`scripts/preflight.sh` runs the same checks `lenny-ctl preflight` will eventually run, against the developer's host. It is the local "are you ready to develop" command.

---

## 10. Service and cluster provisioning

Tests need real backing services. Lenny defines six profiles for service provisioning, named in `tests/testinfra/`. The first five back the tiers from static to security; the last two (`loadgen` and `loadctl`) back the load_cloud tier.

### Profile: `inproc` (unit, parts of static)

- All services are stub or in-memory (SQLite, miniredis, fs-backed blob store).
- Used by unit tests and by `make run`.
- Starts in milliseconds.
- Does **not** validate Postgres-specific behavior (RLS, advisory locks, JSONB-specific indexes). Component and higher tiers must not depend on this profile.

### Profile: `containers` (component)

- testcontainers-go starts Postgres, Redis, MinIO, an OIDC stub, a KMS stub, and an OTLP collector per test suite.
- Migrations applied on container startup. Same migration chain as production.
- Containers are torn down on suite completion. With `lenny-test-cached`, they are reused across suites within a developer session.
- Each test gets a fresh schema (`tests/testinfra/containers/postgres.NewSchema(t)`) so suites do not contaminate each other.

### Profile: `compose` (contract, integration, load smoke)

- `docker compose -f tests/testinfra/compose/docker-compose.yaml --profile <name> up` starts a multi-service stack: gateway, controller-sim, stores, observability, mock LLM provider, mock OAuth provider.
- Profiles: `default` (plain HTTP, no TLS), `mtls` (cert-manager-equivalent self-signed PKI), `observability` (Prometheus, Grafana, Jaeger), `chaos` (toxiproxy in front of stores), `credentials` (real Token Service with KMS stub).
- The compose stack is the local equivalent of a Tier 1 deployment. It is the developer's "is the system working end-to-end" sanity check.
- The compose YAML and its profiles are versioned in the repository. Image tags pinned by digest from Phase 2 onward.

### Profile: `kind` (e2e_kind, parts of load_kind, chaos, and security)

- `tests/testinfra/kind/cluster.go` provisions a Kind cluster from a fixed config. The config enables NetworkPolicy via Calico, registers RuntimeClass entries for runc and gVisor (when host gVisor is available), and applies the `cert-manager` and `metrics-server` add-ons.
- A typical cluster takes 30 seconds to bring up cold; a cached cluster image takes 10 seconds.
- The harness applies the Helm chart with the test values file (`tests/testinfra/kind/values.yaml`). The values file sets `deploymentTier: tier1`, `global.devMode: false`, mounts test-specific TLS material, and enables the bootstrap Job.
- Each e2e test suite gets a fresh namespace and tears it down on completion. The cluster is reused across suites.

### Profile: `cloud` (e2e_cloud, the load_cloud cluster surface, parts of chaos and security)

- Three providers, two cluster shapes each: `cloud-small-<provider>` (3-node, runc only, no sandbox) and `cloud-sandbox-<provider>` (3-node with the provider's sandbox node pool: gVisor on GKE, gVisor-via-Bottlerocket or Firecracker-via-Fargate on EKS, gVisor-via-containerd-handler or Confidential Containers on AKS).
- Cluster bring-up is automated via `scripts/cloud/<provider>/up.sh` and torn down via `scripts/cloud/<provider>/down.sh`. The full matrix detail lives in §12.6.
- Cluster lifecycle is managed by CI for nightly and pre-release. Developers do not bring up cloud clusters from their laptops in routine work.
- The cloud profile validates managed-K8s-specific behavior that no lower profile reproduces: external LB ingress, cloud-provider CSI, cert-manager with Let's Encrypt staging, provider-native KMS, and provider-native workload identity.
- For the load_cloud tier, this profile provides the Lenny cluster plus managed datastores only. The load-generation surface lives in the `loadgen` profile and the control plane lives in the `loadctl` profile.

### Profile: `loadgen` (load_cloud load-generation surface)

- A pool of off-cluster VMs in the same cloud VPC, in private subnets: ASG of `c6i.2xlarge` on AWS, Managed Instance Group of `c2-standard-8` on GCP, VMSS of `Standard_F8s_v2` on Azure.
- Each instance runs the `lenny-loadrunner` agent (`cmd/lenny-loadrunner/`) plus the `k6` binary. Instances pick up work from a per-cloud queue (SQS, Pub/Sub, Service Bus).
- Provisioned by `scripts/cloud/<provider>/up-loadgen.sh` against the `deploy/terraform/cloud/<provider>/loadgen/` module. Torn down by `down-loadgen.sh`.
- Traffic between the runner pool and the Lenny gateway stays inside the cloud network over a PrivateLink endpoint (AWS), Private Service Connect (GCP), or Azure Private Endpoint.
- A `cloud-metrics-collector` instance in the same pool polls the provider's metrics API (CloudWatch, Cloud Monitoring, Azure Monitor) and exposes the results as Prometheus-format metrics.

### Profile: `loadctl` (load_cloud control plane)

- A managed-container deployment per cloud: ECS on Fargate behind an ALB (AWS), Cloud Run with Cloud Armor and a serverless VPC connector (GCP), Container Apps with managed certificate (Azure).
- Backed by managed Postgres (RDS, Cloud SQL, Flexible Server) for run state, scenario library, and baseline pins.
- Provisioned by `scripts/cloud/<provider>/up-loadctl.sh` against the `deploy/terraform/cloud/<provider>/loadctl/` module. Torn down by `down-loadctl.sh`.
- Exposes the load_cloud-tier control API (§12.12) and a WebSocket telemetry channel. Authenticates through the same OIDC and JWT path Lenny's gateway uses.
- The HTTP UI (HTMX plus Plotly.js) and the API share the same listener. The HTML reports the API renders are uploaded to provider object storage (S3, GCS, Blob Storage) and surfaced through redirect.

### Service stubs and mocks

The following services are stubbed because their real counterparts are external or expensive:

- **LLM providers (Anthropic, OpenAI, Google, AWS Bedrock, Azure OpenAI).** `tests/testinfra/mocks/llm-provider/` is an HTTP server that speaks the public protocols. It supports configurable token-count responses, configurable streaming patterns, configurable error injection (429, 500, 503, dropped TCP), and deterministic token usage. Component, integration, and e2e tests use the mock by default. A pre-release smoke run can optionally point at real providers under a separate secret.
- **OIDC provider.** `tests/testinfra/mocks/oidc/` issues JWTs with configurable claims and rotates signing keys on demand.
- **OAuth connector provider.** `tests/testinfra/mocks/oauth-connector/` simulates GitHub, Jira, and a generic provider.
- **KMS.** `tests/testinfra/mocks/kms/` implements the KMS interface in-memory with envelope encryption, key rotation, and per-tenant-key admin operations.
- **SIEM endpoint.** `tests/testinfra/mocks/siem/` receives OCSF events and logs them for audit-pipeline tests.

Mocks are versioned with the platform. Their interfaces are exercised by their own unit tests in `tests/testinfra/mocks/*/...`. Production code does not depend on mock packages.

### Time and randomness control

- `tests/testinfra/timectl/` exposes a `Clock` interface used by every component that reads wall-clock time. The default implementation is real time. Tests substitute a frozen or advanceable clock.
- `tests/testinfra/randctl/` exposes a deterministic RNG keyed by the test name. UUIDs, nonces, and bucketing seeds are derived from this RNG in tests. The platform code reads RNG from a registry that defaults to `crypto/rand` in production and the test RNG in tests.

These two utilities are foundational: most flaky tests in distributed systems trace back to uncontrolled time or uncontrolled randomness.

---

## 11. Test runtimes

The reference catalog (§spec/26) defines nine production runtimes. The test infrastructure builds, ships, and tests three additional runtimes that exist purely to drive the test harness. They are first-class artifacts: built, published, and run in CI alongside the production runtimes.

### `echo` (Basic level)

- Reads JSON Lines from stdin, echoes input with sequence numbers.
- Responds to `heartbeat`, `shutdown`, unknown message types per the adapter contract.
- Built and registered as a reference runtime from Phase 2 onward.
- Used by every tier from 2 through 6 to exercise session lifecycle without an LLM.

### `streaming-echo` (Full level)

- Extends `echo` with simulated streaming output (configurable chunk count and inter-chunk delay).
- Implements `ReportUsage` with deterministic token counts.
- Implements the CH-RUNTIMEOPS: `checkpoint_request` → `checkpoint_ready`, `interrupt_request` → `interrupt_acknowledged`, `credentials_rotated` → `credentials_acknowledged`, `deadline_approaching`.
- Built from Phase 2.8 onward.
- Used to validate streaming reconnect, quota enforcement, checkpoint timing, credential rotation, and interrupt flows.

### `delegation-echo` (Standard level)

- Executes a pre-defined sequence of MCP tool calls (`lenny/delegate_task`, `lenny/await_children`, `lenny/cancel_child`, `lenny/send_message`, `lenny/request_input`) according to a JSON script supplied in `runtimeOptions`.
- Built from Phase 9 onward.
- Used to validate delegation budgets, scope narrowing, isolation monotonicity, cycle detection, the elicitation chain, and the task-tree state machine.

### Conformance fixtures

`tests/testinfra/runtimes/conformance-fixtures/` ships additional runtime images that intentionally violate the contract: missing `heartbeat_ack`, mis-formatted JSON Lines, unknown message types, oversized payloads, blocked stdin, etc. The conformance harness runs each fixture against `lenny-compliance` and asserts the expected diagnostic.

### Runtime test images are reproducible

Every test runtime ships with a `Dockerfile`, a pinned base image digest, and a build script that produces a deterministic image (`SOURCE_DATE_EPOCH`, no embedded timestamps, no network during build). CI builds them on every PR; release builds digest-pin them in `tests/testinfra/runtimes/images.lock`.

---

## 12. Per-layer specification

This section defines each tier's scope, dependencies, conventions, gate criteria, and a representative set of test cases. It is the longest section of this document.

### 12.0 Static (`static`)

**Scope.** Anything that does not need a running process or container.

**Checks.** The harness composes the check table in `cmd/lenny-test` and lists it here in table order. The checks are independent, so the harness runs them concurrently, at most half the host's CPU count at a time, and runs every check whatever the others report. The tier message names every check that failed, and the verdict carries one failure entry per failed check. A docs-tier test reconciles this list against that table, so a check added to or removed from the harness must be reflected here.

1. `go vet ./...`
2. `go vet -tags=contract ./tests/contract/...` — the contract-tagged tests compile, even where they are expected to fail at runtime in the current phase.
3. `buf lint` over the proto sources under `schemas/`.
4. `buf breaking` against `.git#branch=main`. Off `main` the findings are reported as advisory, because a long-lived feature branch evolves the proto deliberately; on `main` the check hard-fails.
5. `gofumpt -l .` — formatting. The walk from the repository root also reaches directories outside the commit under test, such as other git worktrees under `.claude/worktrees/` and untracked scratch trees. The harness therefore judges only the Go files git tracks, which `git ls-files --cached` lists, so an untracked scratch folder in a checkout does not fail the gate. It keeps the whole report when git is unavailable.
6. `goimports -l -local github.com/lennylabs/lenny .` — import ordering, scoped to the same files as `gofumpt`.
7. `golangci-lint run` with the project's `.golangci.yml`. Enabled linters include `errcheck`, `staticcheck` (which absorbs the former `gosimple` checks in the v2 series), `unused`, `govet`, `ineffassign`, `misspell`, and `nolintlint`, which requires every `//nolint` directive to name the linter it silences and to give a reason, and reports a directive that silences nothing. The check runs the linter twice, each time naming `.golangci.yml` and the exit status for findings on the command line. The first run reports only the findings on the lines the working tree adds or changes relative to the merge base of `HEAD` with the integration branch (committed, uncommitted, and untracked), plus any type-checking error, and a finding there fails the tier. The harness writes that diff itself, with git's text, prefix, and rename settings fixed on the command line, and passes it to `--new-from-patch`. A changed Go file whose path holds a character outside `[A-Za-z0-9._/-]`, or that is a symbolic link, fails the check, because the diff cannot name it exactly. The merge gate takes the merge base with its `--base` ref (a range is accepted only when it ends at `HEAD`), and its verdict is `UNVERIFIED` unless that commit is the merge base of `HEAD` with `main`, or with `origin/main` in a clone that has no `main` (owner's answer to GT-18, 2026-11-20; see "Runs that cannot stand for the commit"). Every other run takes the merge base with `main`, or with `origin/main` in a clone that has no `main`. On `main` itself the merge base is `HEAD`, so only uncommitted and untracked lines count. The second run covers the whole tree with golangci-lint's caps on findings per linter and per text lifted, writes its findings as JSON, and counts them per Go package directory and per linter. `tests/registers/golangci-lint-findings.yaml` carries those counts. A count above the register, or a finding in a package and linter the register carries no count for, fails the tier, so a branch cannot add a finding on a line it does not change, such as a function that becomes unused when the branch deletes its last caller, unless it also removes a finding of the same linter in the same package, which the counts cannot tell apart. A count that falls is written back to the register, and the run fails so that the branch commits the lowered register. In the merge gate the static tier reads a read-only snapshot, so the write fails there, and the tier's message names each lowered count and says to run `lenny-test --tier static` in the worktree to write them. No run raises a count, and a finding a branch adds is fixed. A count rises only through a hand edit of the register, which a branch makes when a package move, a golangci-lint upgrade, or a newly enabled linter changes the counts. The register is under `tests/registers/`, so the merge-gate review of `.claude/rules/git-workflow.md` ("Review changes to the merge gate") covers the edit, and the review records the reason. The check also reads the register as the merge base holds it and lists, as a raise, each count the branch's register carries above the merge base's count, or carries where the merge base has none (each count, when the merge base carries no register). A raise does not fail the tier. Each one is printed on a line of its own, carried into the detail the verdict records for the static tier even when the tier passes, and printed as a note in the gate's summary, so the verdict of every gate run lists each raise relative to the merge base of its `--base` ref. A branch that adds findings without raising the register fails on the counts above it, and a branch that adds findings and raises the register in the same commit passes with the raise listed. A register at the merge base that is a symbolic link or does not parse fails the tier, and a run whose merge base cannot be resolved, or whose golangci-lint is not the pinned release, does not check raises and is `unverified`. The findings within the register are reported as a warning with their total per linter, because the tree carries findings that predate the check; [GATE-I1](issues/GATE/GATE-I1-pre-existing-golangci-lint-findings.md) lists them, and the second run becomes fatal on any finding when they reach zero. A second run that does not finish, a report the check cannot read, a finding whose path lies outside the checkout, and a register that is a symbolic link or anything else but a regular file fail the tier. The check also fails on a `//nolint` directive in a tracked or untracked Go file outside `testdata` that lists `all`, such as `//nolint:gosec,all`, because `nolintlint` reads such a list as specific and golangci-lint widens it to every linter. The check reports `unverified`, which keeps a merge-gate verdict from `PASS`, when golangci-lint is not installed, when the installed release is not the one `scripts/lib/versions.sh` pins, or when the merge base cannot be resolved; in the last case the first run does not happen, and with another release the second run's counts are reported without being compared with the register. Both runs set the build tag of every tier and the `smoke` tag on the command line, so they read the test files of the component, contract, integration, and later tiers as well as the default build. The check fails when a tracked or untracked Go file outside `testdata` names a build tag the runs do not set, other than an operating system, an architecture, `cgo`, or `ignore`, or negates a tag the runs set, because neither run would read that file. The check also lists, with `go list -deps` and with the runs' build tags, the packages of this module that the main packages under `cmd/` import, and fails on any of them that `./...` does not match, such as a package under a directory named `testdata` or starting with `_` or `.`, because a binary compiles such a package and neither run reads it. A file behind an operating system or architecture constraint imports its packages only in the build it names, so the listing runs once in the runs' own build and once in every other build target that `.github/workflows/release.yml` names, with cgo off as the release builds them (owner's answer to GT-17, 2026-11-20). The check reads those targets from the workflow: each job matrix entry that carries `goos` and `goarch` (the CLI archives) and each `platforms` input (the images). On 2026-11-20 they are `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, and `windows/amd64`. A workflow the check cannot read, a matrix that is an expression, an entry that names only one of `goos` and `goarch`, an `env` block that sets `GOOS` or `GOARCH` to anything other than `${{ matrix.goos }}` or `${{ matrix.goarch }}`, a step script that assigns `GOOS` or `GOARCH`, and a workflow that names no target fail the check. A form the check does not read, such as a matrix whose keys have other names and that a build step reads through another variable, or a reusable workflow that a job calls, can still name a target the check misses. A platform variant such as `v7` in `linux/arm/v7` is ignored. Every target lists every main package under `cmd/` that its build compiles, whether or not the release builds that binary for the target. In each target the listing runs twice, once with the runs' build tags and once with no tags, as the release builds the binaries, and a package that either listing names and that `./...` with the runs' tags does not match is outside the lint, such as a package under `testdata` whose files carry `//go:build !integration`. The listings of the main packages and of what they import run with `go list -e`, so a package whose files the build constraints of a listing all exclude, such as a Linux-only package that a server binary imports, is left out of that listing rather than failing it, because that build does not compile it (owner's answer to GT-19, 2026-11-20). Any other error that `go list` records for a listed package, in its `Error` field or in an importer's `DepsErrors`, fails the check: an import that no module provides, or a file whose package clause or import block does not parse, fails it even for a package outside `./...`. A package outside `./...` is named with the builds that import it. The golangci-lint runs still read only the `linux/amd64` build. The listing also names each main package in a directory under `cmd/` that starts with `_` or `.`. It does not read the paths `.golangci.yml` excludes, so a product package under one of them passes the listing while its findings are not reported. Both runs and the listing set `GOWORK=off`, so a `go.work` file in the checkout or above it cannot change the build. A path that `.golangci.yml` excludes (`tests/static` and `tests/testinfra/schematest`) and a generated file are outside both. The configuration reads a file as generated only when it carries the standard `// Code generated ... DO NOT EDIT.` header (`generated: strict`), and the merge-gate review, rather than a register of generated files, holds a branch that adds that header to a hand-written file (owner's answer to GT-9, 2026-11-20). On every host the runs analyze the `linux/amd64` build with cgo off (`GOOS=linux`, `GOARCH=amd64`, and `CGO_ENABLED=0`, set over any inherited value), so the counts do not depend on the host's operating system or architecture. A file that only another build reads, such as one behind a `!linux`, `darwin`, `arm64`, or `cgo` constraint or with a matching file name suffix, is outside both runs, and the source scan does not refuse it; the tree has such files only behind `!linux`. Each run has a ten-minute analysis timeout and a 25-minute limit on the whole invocation, which covers the wait for another golangci-lint run on the same host to release its lock. Each run, and the gate container's cache fill, sets the Go soft memory limit `GOMEMLIMIT=3GiB` unless the harness's environment sets `GOMEMLIMIT`, in which case the inherited value stands. The gate container sets no memory limit of its own, and on the host where the limit was measured, the Docker virtual machine has 7.75 GiB of memory, which the Kind cluster and other containers share. Measured on 2026-11-20 in the gate image `lenny-gate:7d2b778c8f53`, on 12 CPUs, over the tree at `a0d93291f`, a whole-tree run with an empty golangci-lint cache and an empty build cache reached a peak resident size of 5,174 MiB in 96 seconds with no limit, and 3,286 MiB in 134 seconds with `GOMEMLIMIT=3GiB`. `--concurrency=4` with no limit raised the peak to 5,654 MiB in 139 seconds, so the runs keep golangci-lint's default concurrency. `GOGC=50` with no limit gave 4,231 MiB in 153 seconds, and `GOMEMLIMIT=2GiB` gave 3,266 MiB in 207 seconds, which is no lower than the peak with `3GiB` and takes longer. The limit lowers the peak and does not bound it: the Go runtime collects garbage more often as the heap nears the limit and lets the heap grow past it when the live data needs more, so a run can still be stopped for lack of memory. A fill stopped that way leaves the static tier to the private cache described in item 9 of the merge gate's environment list. golangci-lint returns a cached finding under the file path of the checkout that first reported it, so the check gives each checkout a cache directory of its own, named for a digest of the checkout's path (in the merge gate, the path of the static tier's snapshot), under the inherited `GOLANGCI_LINT_CACHE` or under golangci-lint's default cache directory. Inside the gate container those directories are on the build cache volume, and the test tiers cannot write them: the container fills the cache before the gate runs and mounts it read-only for the gate (item 9 of the merge gate's environment list). When the fill does not finish, both runs use a private, empty cache created for the run instead, and the check's output, the static tier's detail, and the gate's summary say so. A new checkout's first run analyzes the module cold, and the directories of checkouts that no longer exist are not removed.
8. `scripts/lint-schema.sh` — every tenant-scoped table has `tenant_id` as the leading index column (R-01).
9. `scripts/lint-queries.sh` — no cross-tenant JOIN without the matching `a.tenant_id = b.tenant_id` clause (R-02), and the cross-tenant exception annotation inventory matches the documented list.
10. `scripts/lint-migrations.sh` — every migration has a corresponding rollback script and a non-empty test under `tests/component/migrations/`.
11. `scripts/check-adr-catalog.sh` — every ADR file has a matching entry in `docs/adr/index.md` and the spec §19 table.
12. `scripts/check-doc-examples.sh` — JSON Schema validation of every example payload under `docs/`.
13. `scripts/check-helm-charts.sh` — `helm lint charts/lenny` and the chart policy (`conftest test` over the rendered chart).
14. `scripts/check-schema-breaking.sh` — breaking changes in the JSON Schema files under `schemas/` against `main`.
15. `scripts/check-action-pins.sh` — every external `uses:` reference in a workflow is pinned to a commit digest (§20.16).
16. `scripts/check-tool-pins.sh` — no `go install <path>@latest` in a workflow; tool installs are version-pinned (§20.16).
17. `gitleaks dir` over a committed tree: the secret scan. The harness reads every blob of the tree at `HEAD`, or in the merge gate of the commit the gate resolved `HEAD` to, with git (`git ls-tree` and `git cat-file --batch`) and writes it into a temporary tree that gitleaks scans, so the working tree and the index play no part: an untracked file, an uncommitted edit, a skip-worktree or assume-unchanged entry, a path that collides with another by case, and a path missing from disk do not change what is scanned. A committed path that is not a plain relative path (an empty, `.`, or `..` component) fails the check before anything is written. The configuration is `.gitleaks.toml` as committed, which extends the default rules of the gitleaks release the gate image pins and allowlists the test fixtures and documentation examples that are fake secrets by design. The harness decodes it with the TOML parser that gitleaks reads it with and folds keys to lower case as gitleaks does, and fails unless every allowlist entry names the rules it covers in `targetRules`, carries `regexes`, and sets `condition = "AND"`, no `allowlist` key appears in any spelling, `[extend]` sets `useDefault = true` and nothing else, and no `[[rules]]` entry reuses a default rule's id. gitleaks skips a whole file named by an allowlist entry without `targetRules`; an entry with `targetRules` allows, for those rules and at its paths only, a value its regexes match, and each regex is an exact value or a narrow pattern (some entries use `\d` for the digits of a counter or a timestamp). The `dir` mode reads files, so the scan judges the tree the gate runs on; scanning history stays with the `secret-scan` workflow. The scan ignores `gitleaks:allow` comments and `.gitleaksignore` files, and a change to the configuration is reviewed before it merges (see "Changes to the gate" under "Merge gate"). The global allowlist of the default configuration skips files and directories by path (images, fonts, office documents, `go.mod` and `go.sum`, lockfiles, vendored trees, `node_modules`, and any path containing `gitleaks.toml`); the harness writes each committed file under such a path into the scan tree under a renamed path that no pattern matches, which keeps the file's own name when a directory caused the skip and its extension otherwise, so gitleaks reads it and the rules scoped to a file name or an extension still apply, and a finding names the repository path. `tests/registers/secret-scan-skipped-paths.yaml` records those files, and the check fails on a committed text file under a skipped path, or under a skipped directory, that the register does not name. gitleaks does not read a file whose name `github.com/mholt/archives` identifies as an archive (including a substring such as `.br` or `.s2` anywhere in the name) or a symbolic link, and it stops reading a file at a chunk whose type `github.com/h2non/filetype` gives as an `application` MIME type, which it checks for each chunk until a newline has appeared. A text file that gitleaks would skip only because of its name, such as a step digest named `0158.S2.md`, is written into the scan tree under a renamed path that `github.com/mholt/archives` does not match, keeping its extension, so gitleaks reads it and a finding names the repository path; it needs no register entry. The harness classifies files with the same two libraries at the versions the pinned gitleaks release requires, reproducing its chunk loop, and adds git's rules for a binary file: a NUL byte in the first 8,000 bytes, or the git attributes setting `binary` or unsetting `diff`. A file is an archive when its content starts with an archive's magic number, or when its name is an archive's and its content is binary. The attributes come from the committed `.gitattributes` files, plus the local `info/attributes` and `core.attributesFile` when they exist, which can only make a local run stricter. `tests/registers/binary-files.yaml` names each committed archive, binary file, and symbolic link with its size, SHA-256, and reason, and the check fails on one it does not name, on a listed file whose size or hash changed, and on an entry that names no such file, printing the entry to add after review. The skipped path patterns and the default rule ids are copied from `config/gitleaks.toml` at the tag of the pinned release into `cmd/lenny-test`; a unit test fails when the Dockerfile pin, the configuration's `minVersion`, or the two library versions in `go.mod` move away from that release, and another unit test runs the pinned gitleaks over sample files and fails when it and the harness disagree about which files gitleaks reads. A gitleaks of another version still scans, and a clean scan then reports `unverified`. Both registers are reviewed before they merge. The report names each finding's file, line, and rule without the secret value. A host without gitleaks still runs the coverage half and reports `unverified` when it passes. A test that moves `HEAD` while the merge gate's static tier runs therefore does not change what the scan reads. `lenny-test secretscan` runs the same check on its own, on the commit `HEAD` names when it starts, in the current checkout (or `--root <dir>`), in seconds, and exits 0 on `PASS`, 1 on `FAIL`, and 3 on `UNVERIFIED`. A merger runs it on a records-only commit after a merge-gate verdict, beside the records checks, and the commit keeps the verdict only on `PASS`; it needs gitleaks at the release the gate image pins on the host, and reports `UNVERIFIED` otherwise (`.claude/rules/git-workflow.md`, "Merge only on a green gate verdict").
18. `scripts/lint-determinism.sh` — §17.4 determinism rules across the test surface. Findings are reported without failing the tier while the pre-existing violations are migrated to `testinfra`.
19. `scripts/lint-test-conventions.sh` — §17.6 and §17.7 test-authoring conventions. Findings are reported without failing the tier.
20. `scripts/check-markdown-links.sh` — `markdown-link-check` over `docs/` and `spec/`. Findings are reported without failing the tier, because many internal links resolve only in the rendered site; the PR workflow keeps a hard gate against the rendered site.
21. The static-tier Go tests, one check per package, run concurrently with the other checks. Each package has a time budget, and the tier message names a package that exceeds it; the overrun does not change the package's result. The packages and their budgets are in "Static-tier packages" below.
    - `go test ./tests/static/build/...` — build and generated-artifact drift: the license header on every source file, the CRD and JSON Schema inventories, the migration numbering, the supervisor binary, the workflow tool staging, the change records, the generated-code no-drift checks for `pkg/proto/` and the API code, and the embedded-manifest sync check.
    - `go test ./tests/static/chart/...` — the Helm chart render and the deployment boundary: flags the chart renders parse against their binaries, the profiles, RBAC, the adapter inputs, and the chart's agreement with the specification's ops RBAC block and OpenSLO fragment.
    - `go test ./tests/static/lint/...` — code-invariant lints over Go source and test-hygiene lints: the coordinator-hold allowlist, Redis cluster safety, the erasure writers, the production-mode carrier, dead code, retired symbols, proto addressing, ephemeral ports, temp roots, and provider coverage.
    - `go test ./tests/static/structure/...` — the specification's structure and the migration gates: citations, fragment links, headings, identifiers, the naming lint, the residual gate, the skip-reason classifier, the gates of the specification tree, and the coverage gate (see §5, "Coverage gate").

    The no-drift test in the build package reproduces the whole `make generate-proto` target (`buf generate` plus the SPDX-header prepend and the `goimports` local-prefix rewrite) into a temporary tree and diffs the result against the committed stubs, because the plugins alone emit neither the header nor the regrouped import block. A static-tier test that runs but cannot reach a conclusion, such as the no-drift test on a host missing `buf`, `protoc-gen-go`, `protoc-gen-go-grpc`, or `goimports`, reports `unverified` rather than passing.

    The embedded-manifest sync check in the build package, `TestEmbeddedManifestsMatchDevProfileRender`, renders `charts/lenny` under `charts/lenny/presets/dev.yaml` with `helm template --no-hooks`, as `make generate` does, and fails when `pkg/embedded/manifests/manifests.yaml` differs from the render. Two helm releases can render the chart differently, so the check compares the host's helm with the `HELM_VERSION` that `tests/gate/Dockerfile` pins. `LENNY_HELM_BIN` names the helm binary when it is not the `helm` on `PATH`. Outside the gate image, a host without helm on `PATH` or with another release skips the check with a `blocked:` reason, and the skip leaves the static tier passing with the manifests unchecked; a helm that cannot report its release, or a `LENNY_HELM_BIN` that names no file, fails the check. In the gate image, which the marker file `/etc/lenny-gate/image` identifies, the check always runs, and a missing helm or another release fails it. The merge gate's static tier runs in the gate image, so every gate run that includes the static tier runs the check, before a code branch merges and on `main`, and `lenny-test run --since main --container` runs it before a gate run. After a change to `charts/`, run `make generate` with helm at the release `tests/gate/Dockerfile` pins, setting `LENNY_HELM_BIN` when that helm is not the one on `PATH`, and commit the result (change 0181, decision 3).
22. `lenny-test validate-diagnosis` — diagnosis-comment coverage.
23. `lenny-test validate` — the selection and register files, and the spec annotation of every test from the component tier on (see §5, "Selection and validation").

**Gate.** Every check must pass. A check that reaches no conclusion reports `unverified`, and the tier carries that status rather than `pass`. No retries.

**Static-tier packages.** The Go tests of the static tier are four packages under `tests/static/`, sorted by what they guard. A budget is the wall time the package is expected to finish within on a developer machine with a warm build cache.

| Package | Guards | Budget |
|:--|:--|:--|
| `tests/static/build` | Build and generated-artifact drift | 30 s |
| `tests/static/chart` | The chart render, the deployment boundary, and the chart's agreement with the specification | 30 s |
| `tests/static/lint` | Code invariants and test hygiene | 30 s |
| `tests/static/structure` | The specification's structure and the migration gates | 60 s |

The structure package carries the gates of the channel-naming and line-citation migration, which read the numbered specification files. Each of them stays until a gate of the specification structure covers what it checks, and the table below names, for each, the gate of change 0115 that covers it or the reason none does. The reference gate (`specshift ref check`, run by `TestSpecReferencesResolve`) checks links into the new specification tree only, and states that links into the numbered files keep the rules of these gates.

| Gate | What it checks | Covered by a change 0115 gate |
|:--|:--|:--|
| `TestSpecCitationResolutionCertifiesTheTree` | A section citation resolves inside the numbered section it names | No. The reference gate does not read citations of numbered sections. Kept. |
| `TestEveryCitationNamesADocumentAReaderCanReach` | A section number names a document that declares it | No. The annotation lint resolves identifiers, not section numbers. Kept. |
| `TestLineCitationRatchetCertifiesTheTree` | The population of line citations does not grow | No. Kept until the line citations reach zero. |
| `TestFragmentLinkGateCertifiesTheTree` | A fragment link in `spec/` and `docs/` addresses a heading that exists | In part. The reference gate checks fragments into the new tree; links into the numbered files and within `docs/` are this gate's alone. Kept. |
| `TestEverySpecificationHeadingCarriesAnIndexEntry` | Every numbered heading has an index entry | No. The generated indexes cover the new tree's pages, not the numbered headings. Kept. |
| `TestIdentifierResolutionCertifiesTheTree` | One live spelling per channel identifier | No. Channel identifiers are not page identifiers. Kept. |
| `TestNamingLintReportsNoBareReservedNounPhraseInTheTree` | The reserved phrases of the naming law | No. Kept. |
| `TestDegradationMatrixCorrespondsOneToOneWithTheChannelRegister` | The degradation matrix matches the channel register | No. Kept. |
| `TestResidualGateCertifiesTheTree` | Every member of a migration class is classified | No. Kept until the migration registers retire. |
| `TestEveryMigrationGateIsRegisteredAtTierZero` | Every migration gate is still hard-gated | No. Kept while the gates it lists remain. |
| `TestComplianceFullChecksNamedForTheirChannel` | The compliance checks carry their channel's identifier | No. Kept. |

**Wall-clock target.** Under 30 seconds on a laptop for each check other than the structure package, which has the budget above.

### 12.1 Unit (`unit`)

**Scope.** Pure logic. No I/O, no goroutines coordinating across processes, no clock-of-the-host dependencies.

**What gets unit-tested.**

- State machines. Every state machine in the platform has table-driven transition tests with full coverage of valid and invalid transitions.
  - Session state machine (created → finalizing → ready → starting → running → completed/failed/cancelled/expired, with the suspended and resume_pending intermediates).
  - Pod state machine (pod-warm, SDK-warm, claimed, running, draining, terminated, failed).
  - PodClaim state machine (pending, granted, fenced, released, expired).
  - TaskRecord state machine (submitted, running, completed, failed, cancelled, expired, input_required).
  - Lease-extension state machine including cool-off and rejection flag.
  - Pool upgrade state machine (scaling, expanding, draining, contracting, complete) with pause/resume/rollback.
- Tenant context propagation. Helpers that wrap a transaction with `SET LOCAL app.current_tenant` and clean up on exit.
- Quota arithmetic. Sliding window, per-replica budget allocation, fail-open cumulative timer, MAX rule reconciliation.
- Delegation policy evaluation. Depth and fan-out limits. Isolation monotonicity. Scope narrowing. Budget carving. Self-recursion cycle detection.
- Workspace plan parsing and validation. Every source type. Every mode validation. Path normalization. Last-writer-wins.
- Setup command allowlist. Argument splitting, shell-false enforcement.
- Adapter manifest generation. Nonce computation. Schema correctness.
- CH-RUNTIMEOPS message parsing.
- Output part validation. Inline-versus-ref mutual exclusion, size thresholds, MIME type checks, schema version handling.
- MCP message framing. Protocol version negotiation.
- OCSF translation. Lenny event → OCSF event mapping is exhaustive over the event catalog.
- Wire-contract Go bindings. Round-trip of every proto message and every JSON Schema.
- Helm template rendering. Given values, produce expected manifests. Use `helm-unittest` for assertions.
- Error classification. Retryable vs. permanent, category mapping.
- Bucketing function. Deterministic variant assignment for experiment routing.
- Hash-chain integrity computation. Audit-event `prev_hash` calculation.
- Tracing-context propagation. OTel context to and from `lenny/set_tracing_context`.
- Image-resolver precedence. Override > url > default; digest enforcement.
- Recommendations rule engine. Pool sizing formula, credential utilization, OOM, retention.

**Conventions.**
- Table-driven tests are the default. Each row carries a name, an input, and an expected output (or expected error).
- `go test -race -count=1` is the default. Race detection is non-negotiable for any code that uses goroutines or channels.
- Fuzz targets exist for every parser: CH-RUNTIMEOPS, MCP envelope, adapter manifest, output parts, workspace plan, OCSF event.
- Property-based tests via `pgregory.net/rapid` cover algebraic invariants: monotonicity of budget carving, idempotency of GC sweeps, stability of state-machine round-trips.

**Coverage target.** 80% on new code, measured by `go-cover` and enforced by CI. The threshold is not a project-wide floor; refactoring is not penalized.

**Wall-clock target.** Under 60 seconds for the full unit-tier run.

### 12.2 Component (`component`)

**Scope.** One Lenny component plus its real backing services. No other Lenny components.

**Profile.** `containers`. testcontainers-go starts the required stores. Migrations applied. Tests run against the resulting schema.

**Suites.** Organized under `tests/component/`.

#### 12.2.1 Store interface contracts

For every store role identified in spec §12.2, a contract suite asserts the public interface against the real backend. Each suite is parameterized so a future implementation (for example, `PostgresPodRegistry` in place of `CRDPodRegistry`) reuses the same tests.

| Suite | Backend | Coverage |
|:------|:--------|:---------|
| SessionStore | Postgres | CRUD, state machine, concurrent claim via `SELECT ... FOR UPDATE SKIP LOCKED`, RLS, delegation-tree co-location, lineage, orphan reconciliation, retry-state persistence, FK cascade |
| LeaseStore | Redis + Postgres advisory | Acquire/renew/release, TTL expiry, Redis-outage fallback to advisory lock, atomic re-acquisition after crash |
| QuotaStore | Redis + Postgres | Increment/decrement, sliding window, fail-open semantics, per-user fraction, per-replica hard cap, cumulative timeout, MAX-rule reconciliation, storage-quota pre-check, GC decrement |
| TokenStore | Postgres encrypted | KMS-envelope encryption, hash storage, revocation lookup, rotation, RLS |
| TokenIssuanceStore | Postgres | JTI uniqueness, revocation index, parent-jti tracking, expired-row GC |
| ArtifactStore | MinIO | Tenant-prefix validation, SSE-KMS for T3/T4, per-tenant key for T4, checkpoint rotation, legal-hold suspension, soft-delete idempotency, tombstone hard-prune, partial-manifest cleanup, eviction-context cleanup, GC exception handling, T4 KMS probe, MinIO-outage fallback to minimal state |
| EventStore | Postgres | Audit hash chain, sequence monotonicity, event schema versioning, OCSF translation state machine, EventBus publish state, retranscribe-worker sweep, terminal-failure escalation, T2 batching loss alert, startup chain-continuity check, RLS, erasure |
| CredentialPoolStore | Postgres encrypted | Pool CRUD, lease assignment, health scoring, deny-list, revocation, encryption, RLS, erasure |
| EvictionStateStore | Postgres | Eviction-state CRUD, MinIO context-key storage, terminal-state cleanup, RLS |
| MemoryStore | Postgres + pgvector (default), pluggable | RLS, user-scope isolation, tenant-scope isolation, mandatory DeleteByUser/DeleteByTenant, startup preflight, per-job preflight, custom-backend contract validation, retention TTL, capacity eviction |
| EvalResultStore | Postgres | Score CRUD, FK to sessions, RLS, erasure cascade |
| SemanticCache | Redis (default), pluggable | Scope isolation (u:/s:/t:), per-tenant prefix, miss-on-outage, erasure |
| PodRegistry | Kubernetes API (CRDPodRegistry) | All ops listed in spec §12.6, optimistic locking via `resource_version`, WatchPods events within 500ms P99 |
| StoreRouter | Postgres + Redis | Session-shard extraction, tenant-shard routing, billing/audit-shard routing (R-03), scatter-gather concurrency and timeout, partial-result semantics |
| EventBus | Redis pub/sub | CloudEvents envelope, tenant-prefixed channels, at-most-once delivery, retranscribe semantics |

Every suite asserts the mandatory `DeleteByUser(ctx, tenantID, userID) error` and `DeleteByTenant(ctx, tenantID) error` methods. The interface is compile-time-enforced; the tests confirm the implementation actually deletes.

#### 12.2.2 RLS and tenant isolation

`tests/component/rls/` is a self-contained suite that does not test a single component. It connects to Postgres directly, seeds tenants A and B with rows on every tenant-scoped table, and asserts:

- A query in tenant-A context returns zero rows for tenant-B data on every table.
- A query without `SET LOCAL app.current_tenant` raises an exception via `lenny_tenant_guard`.
- A query with `app.current_tenant = '__all__'` succeeds and emits a `cross_tenant_read` audit event.
- Connection pooler reuse does not leak the previous transaction's `app.current_tenant`.
- The schema linter (`scripts/lint-schema.sh`) running on the migration set identifies all tenant-scoped tables and confirms `tenant_id` is the leading index column or is annotated.

#### 12.2.3 Gateway internal subsystems

The gateway is internally partitioned into Session Orchestrator, File Fabric, MCP Fabric, Admin Plane, and LLM Proxy. Each subsystem has a component-tier suite that wires it to real stores and mocked peers.

- Session Orchestrator: create → attach → prompt → complete with `streaming-echo`.
- File Fabric: upload/download through the gateway against real MinIO.
- MCP Fabric: platform MCP tools (`lenny/output`, `lenny/request_elicitation`, `lenny/memory_write`, `lenny/memory_query`, `lenny/send_message`, `lenny/request_input`) against real stores.
- Admin Plane: the full admin REST surface against real stores and a real OIDC stub. Includes role ceiling enforcement and idempotency-key handling.
- LLM Proxy: lease-token validation, native translator for `anthropic_direct`, request/response/SSE translation, deny-list enforcement, per-subsystem isolation, circuit-breaker behavior. Validated against the mock LLM provider.

#### 12.2.4 Controllers

- Warm Pool Controller: reconciliation loop against a fake `client-go` lister, then against `envtest`. Pool grows to target warm count, scales down on idle, respects PDB, recovers leader election.
- Pool Scaling Controller: scaling-formula computation, admission-denied retry-with-backoff, `PoolScalingAdmissionStuck` alert wiring.
- Token Service: AssignCredentials, RevokeCredentials, RotateCredentials, multi-replica leader election, KMS-envelope encryption.

#### 12.2.5 Translators

The LLM Proxy native translator is exercised against canonical request/response pairs from the OpenAI and Anthropic SDKs. The mock LLM provider records every translated request and the suite asserts the round-trip is byte-equivalent for the canonical inputs.

**Wall-clock target.** Under 5 minutes for the full component-tier run with warm containers; under 8 minutes cold.

**Gate.** 100%. No flakiness budget.

### 12.3 Contract (`contract`)

**Scope.** Wire-format equivalence and protocol conformance across surfaces.

**Profile.** `compose` with the gateway, echo runtime, and stores. mTLS profile when validating TLS-only behaviors.

**Suites.**

#### 12.3.1 REST ↔ MCP consistency

The single largest contract suite. For every overlapping operation, the harness sends the same logical request through REST and MCP and asserts semantic equivalence.

Operations covered:
- Session create, get, list, message send, message list, delete.
- Workspace upload (including multipart, archive, gitClone).
- Task create, list, cancel, get-task-tree.
- Elicitation request, respond, dismiss.
- Memory write, query, delete.
- Delegation: delegate_task, await_children, cancel_child, discover_agents.
- Webhook subscription CRUD.
- Admin: runtime CRUD, pool CRUD, connector CRUD, tenant CRUD, credential-pool CRUD, audit query.

For each operation and each adapter, assertions:
1. Success: identical payloads modulo transport envelope.
2. Validation errors: same `code` and `category`.
3. Authz rejections: same denial behavior.
4. `retryable` and `category` flags identical across surfaces.
5. State transition sequences identical.
6. Pagination: cursor semantics, page sizes, empty-result shapes.

#### 12.3.2 REST ↔ OpenAI Chat Completions

Translation-fidelity matrix. The harness sends a Lenny session over REST and the equivalent request over `/v1/chat/completions`. It asserts the documented fidelity loss is exact (for example, `schemaVersion` is dropped, `reasoning_trace` is lossy, `ref` is dropped). Anything dropped that should not be dropped, and anything preserved that should be lossy, is a contract violation.

#### 12.3.3 REST ↔ OpenAI Responses

Same shape as 12.3.2 against the Responses API, including the `id` field's extended behavior.

#### 12.3.4 Adapter binary protocol

The harness drives an adapter binary over its stdin/stdout JSON Lines channel and asserts:
- Every documented message type is accepted.
- Unknown message types are ignored.
- Heartbeat ack arrives within 10 seconds.
- Shutdown completes within the declared deadline.
- Forward compatibility: future-typed messages do not crash the adapter.
- CH-RUNTIMEOPS handshake (`lifecycle_capabilities` → `lifecycle_support`) is correct.

This suite runs against every test runtime and every reference runtime. A third-party runtime registers via `lenny-compliance` (see §12.10).

#### 12.3.5 OCSF audit-event schema

Every audit event Lenny emits has an OCSF translation. The suite generates one of each event type and asserts the translated event passes OCSF schema validation. The OCSF retranslation API is exercised: a failed translation is retried and the audit row transitions to success or dead-letter.

#### 12.3.6 Workspace plan JSON schema

The published schema at `https://schemas.lenny.dev/workspaceplan/v1.json` validates every documented example. Forward-compatibility: a plan with a `schemaVersion` higher than the gateway understands is rejected with `WORKSPACE_PLAN_SCHEMA_UNSUPPORTED`. Unknown source types are skipped with the documented warning. Known types with unknown fields are rejected.

#### 12.3.7 CloudEvents envelope

EventBus publishes CloudEvents v1.0.2 messages. The suite asserts every documented event type maps to the correct envelope shape, with the documented Lenny extensions (`lennytenantid`, `lennyrootsessionid`, `lennyoperationid`).

**Gate.** 100%. Contract tests block merge.

**Wall-clock target.** Under 4 minutes.

### 12.4 Integration (`integration`)

**Scope.** Multi-component flows through the compose stack.

**Profile.** `compose` with the chosen profile. Most tests use `default`; mTLS-specific tests use `mtls`.

**Suites.**

| Suite | Coverage |
|:------|:---------|
| session_lifecycle | Create → upload → attach → prompt → complete via REST and MCP, with `streaming-echo` |
| streaming_reconnect | Client disconnects mid-stream, reconnects with `Last-Event-ID`, replay from cursor, no duplicate or missing events |
| checkpoint_resume | Eviction → checkpoint to MinIO → resume on new pod → workspace restored. Including MinIO-outage fallback to Postgres minimal state |
| delegation | Parent delegates to `delegation-echo` child; result propagation; budget carving and enforcement; isolation monotonicity; scope narrowing; depth and fan-out limits |
| delegation_recovery | Parent loses connection to child mid-task; reconnect; task-tree restored from Postgres |
| delegation_self_recursion | `allowSelfRecursion: false` rejects; `true` permits one repeat; second repeat rejected by cycle detector |
| credential_lifecycle | Credential assignment → rotation (`credentials_rotated` lifecycle message) → runtime re-bind → emergency revoke → active session terminated |
| credential_fallback | Primary provider unavailable; fallback chain activates; health scores update; cooldown respected |
| credential_revocation | Emergency revoke → deny-list propagation via Redis pub/sub → active leases terminated within propagation SLO |
| concurrent_workspace | `sessionId` multiplexing: N prompts on same pod; per-slot credential isolation; per-slot cleanup timeout |
| concurrent_stateless | Tenant-affinity routing; cross-tenant routing rejected; pod assignment correctness |
| quota_enforcement | Token budget exhaustion → `budget_exhausted` → session termination; storage quota → upload rejection; per-tenant rate limit → 429 |
| quota_recovery | Redis outage → fail-open with timer; Redis recovery → MAX-rule reconciliation |
| migration_upgrade | Apply migration N, seed data, apply N+1, assert data integrity; rollback N+1, assert reversibility |
| migration_concurrent | Two replicas attempt the same migration simultaneously; dirty-flag lock prevents duplicate apply |
| admin_bootstrap | `lenny-ctl bootstrap` seeds runtimes, pools, tenants, users; idempotent re-run succeeds; dry-run shows accurate diff |
| admission_policy_compose | Compose-level policy mocks reject the same payloads the e2e admission webhooks would reject |
| mcp_elicitation_chain | External tool → gateway connector → child → parent → gateway edge → client; SHA-256 integrity in `enforce` mode rejects tampering |
| oauth_connector_flow | State parameter, PKCE S256, code exchange, token storage encrypted, token never transits pod |
| audit_pipeline | Audit events written, hash chain valid, OCSF translation succeeds, EventBus publishes, SIEM endpoint receives |
| erasure_job | `DeleteByUser` runs the 19-step sequence in order, MemoryStore preflight passes, legal-hold blocks override, audit trail records actor and justification |
| webhook_delivery | Subscription registered, event delivered, HMAC-SHA256 signature validates, replay window enforced, retry with exponential backoff |
| llm_proxy_anthropic | `streaming-echo` issues an Anthropic chat completion; native translator converts to Anthropic; SSE streams back; usage extracted |
| lenny_ops_endpoints | Health, recommendations, version/config, drift detection, audit query, backup/restore preview against the compose stack |

**Wall-clock target.** Under 10 minutes for the full integration-tier run.

**Gate.** 100%.

### 12.5 E2E on Kind (`e2e_kind`)

**Scope.** Full Lenny install on Kind. CRDs, controllers, warm pools, admission webhooks, NetworkPolicy, mTLS. RuntimeClass runc only on Kind (gVisor is exercised on cloud).

**Profile.** `kind`. The harness brings up a fresh Kind cluster per test suite or per CI job (configurable).

**Cluster bring-up.** `tests/testinfra/kind/cluster.go` creates a Kind cluster with the project's pinned image. CNI: Calico. RuntimeClasses: runc and (when available) gVisor. Add-ons: cert-manager, metrics-server. Helm install applies the chart with `tests/testinfra/kind/values.yaml`. Bootstrap Job seeds the canonical Day-1 resources.

**Suites.**

| Suite | Coverage |
|:------|:---------|
| warm_pool | Pool scaling to `minWarm`; scale-up on claim; scale-down on idle; PDB respected during drain |
| sandbox_claim | Optimistic locking under concurrent goroutines; zero double-claims; `lenny-podclaim-guard` webhook fences stale claims |
| pod_lifecycle | Claim → assign credentials → workspace materialize → prompt → checkpoint → release; pod returns to pool |
| node_drain | `kubectl drain` triggers preStop checkpoint; session resumes on new pod; workspace intact |
| admission_policy | Controller-generated pod specs pass PSS admission for each RuntimeClass. Violations are rejected with the documented error codes |
| admission_inventory | Phase-aware: chart-rendered webhook set matches the preflight expected set; `lenny-preflight` Job passes |
| network_policy | Pod → gateway: allowed. Pod → Postgres/Redis/internet: denied. Pod → DNS: only `lenny-system` CoreDNS |
| gateway_ingress_policy | Installs an ingress controller, sends external HTTPS traffic at the gateway through it, and asserts the `allow-gateway-ingress` NetworkPolicy (NET-038) admits the ingress-controller pods and denies others. A misconfigured `ingressControllerNamespace` or `ingress.controllerPodLabel` makes the gateway unreachable from outside the cluster |
| mtls_enforcement | Gateway ↔ pod gRPC over mTLS; plain text rejected; cert auto-renewal at 2/3 lifetime |
| label_immutability | `lenny-label-immutability` webhook prevents post-creation label mutation; non-WarmPoolController creator setting `lenny.dev/managed: "true"` is rejected |
| sandbox_finalizer | Delete sandbox with active session blocked by finalizer; checkpoint completes; finalizer removed; pod deleted |
| orphan_claim_gc | Gateway crash after PodClaim creation; controller detects orphan and cleans up |
| drain_readiness_webhook | MinIO unhealthy; `lenny-drain-readiness` webhook blocks pod eviction; forced drain falls back to minimal state |
| tenant_namespace_isolation | Tenant A pods cannot reach tenant B namespace (NetworkPolicy validated end-to-end) |
| pool_upgrade | `lenny-ctl admin pools upgrade start` drives the state machine through expanding, draining, contracting, complete; pause/resume/rollback work |
| schema_migration | Phase 1 applied, Phase 2 deployed (gateway warm-restarts on new schema), Phase 3 applied (gate check passes); rollback dirty migration |
| bootstrap_first_install | Fresh chart install with the default values produces a Ready gateway; smoke test against `chat` runtime succeeds within five minutes |
| lenny_ops_first_deploy | `lenny-ops` Deployment Ready in Phase 3.5 chart slice; Lease-based leader election works |
| playground | Web playground serves `/playground`; OIDC, API-key, and dev auth modes work; CSP and HttpOnly cookies present |
| oidc_authentication | Real OIDC stub: PKCE flow, state cookie, tenant-claim extraction, cookie-to-bearer exchange |
| token_rotation | `lenny-ctl admin users rotate-token` issues new token; old token valid through graceful handoff |
| audit_query | `lenny-ctl audit` scatter-gather across shards returns expected events |

**Critical-path subset** (runs on PR): warm_pool, sandbox_claim, pod_lifecycle, mtls_enforcement, admission_policy, admission_inventory, lenny_ops_first_deploy, bootstrap_first_install. Target wall-clock under 10 minutes including cluster bring-up with cached node image.

**Full e2e Kind suite** (runs nightly): everything above. Target wall-clock under 45 minutes.

### 12.6 E2E on cloud (`e2e_cloud`)

**Scope.** Behaviors that Kind cannot reproduce. Lenny supports the three major managed-Kubernetes platforms and validates each independently.

**Profile.** `cloud`. Three cluster shapes per provider:

| Provider | Service | Sandbox option | Notes |
|:---------|:--------|:---------------|:------|
| Google Cloud | GKE | gVisor (built-in sandbox node pool) | Canonical configuration; tightest sandbox integration |
| AWS | EKS | gVisor via Bottlerocket variant, or Firecracker via Fargate | Object storage swap to S3; KMS via AWS KMS |
| Azure | AKS | gVisor via Kata-equivalent containerd handler, or Confidential Containers | Object storage swap to Azure Blob; KMS via Azure Key Vault |

For each provider the harness brings up two cluster shapes: `cloud-small-<provider>` (3-node, runc only, no sandbox) and `cloud-sandbox-<provider>` (3-node with the provider's sandbox node pool). Cluster lifecycle is automated by `scripts/cloud/<provider>/{up,down}.sh`. All three providers use the same Helm chart and the same Lenny version.

**Suites.** Each suite runs against each provider unless noted.

| Suite | Coverage |
|:------|:---------|
| gvisor_isolation | Default isolation profile (sandboxed) creates pods on the gVisor (or provider-equivalent) node pool. Process namespace, syscall filtering, and capability dropping behave per documented sandbox semantics |
| kata_isolation | Kata or microVM RuntimeClass pods boot, accept claims, and tear down within the documented latency budget. GKE and AKS variants validated; EKS validates Firecracker-via-Fargate as the equivalent shape |
| multi_zone_dr | Postgres failover across zones with RPO=0 and RTO under 30 seconds. Session in-flight survives. Runs per provider against the provider's native multi-AZ Postgres offering (Cloud SQL HA, RDS Multi-AZ, Azure Database for PostgreSQL Flexible Server with HA) |
| managed_ingress | Pre-release environment check; see Cadence below. An operator-supplied Ingress and provider-native external load balancer (GCP HTTPS LB, AWS ALB via the AWS Load Balancer Controller, or Azure Application Gateway) route external HTTPS traffic to the gateway Service, with TLS termination at the edge. Confirms Lenny deploys cleanly and the gateway is reachable over HTTPS on managed Kubernetes. Exercises no Lenny-specific code: the Helm chart renders no Ingress, and the `allow-gateway-ingress` NetworkPolicy (NET-038) is validated on Kind in the e2e_kind tier (`gateway_ingress_policy`) |
| cloud_csi | `ArtifactStore` against the provider's native object storage: GCS on GKE, S3 on EKS, Azure Blob Storage on AKS. The same interface tests pass against every backend |
| cloud_kms | T4 per-tenant keys against the provider's native KMS: Cloud KMS on GKE, AWS KMS on EKS, Azure Key Vault on AKS. KMS probe, key rotation, key-unavailable fail-closed validated for each |
| cloud_oidc | Workload identity / IRSA / Workload Identity Federation: pods receive provider-issued tokens that map to cloud IAM roles per the documented configuration |
| cloud_secret_store | Native secret backend integration: Secret Manager (GCP), Secrets Manager (AWS), Key Vault (Azure) as alternative TokenStore backends through the same interface |
| multi_az_minio | If using self-managed MinIO, multi-zone replication and near-zero RPO. Optional per provider |
| cloud_observability | OTLP delivery to the provider-native collector (Cloud Trace and Cloud Logging on GCP, X-Ray and CloudWatch on AWS, Application Insights and Log Analytics on Azure) |
| cloud_billing_export | Per-tenant usage events flow to the provider's billing-export sink (BigQuery, Athena, Azure Data Lake) in the documented format |

**Provider parity matrix.** A row in `tests/e2e_cloud/parity-matrix.yaml` lists every documented capability and the providers it is validated against. CI fails if a capability is claimed in the spec or chart but missing from the matrix.

**Cadence.**
- Nightly: critical-path subset (`gvisor_isolation`, `cloud_csi`, `cloud_kms` per provider) rotated across providers so each provider runs at least every 48 hours.
- Weekly: full suite on the canonical provider (GKE).
- Pre-release: full suite on **all three providers (GKE, EKS, AKS)** including both cluster shapes per provider.
- `managed_ingress` runs in the pre-release run only. It is an environment check rather than a regression suite, so the nightly and weekly runs exclude it.

### 12.7 Load and SLO

The local load tests form a two-stage gate. The load_local tier runs in-process and catches concurrency, ordering, atomicity, and error-propagation regressions before any cluster cost is incurred. The load_kind tier runs the surviving scenarios on Kind to cover cases that genuinely require real Kubernetes primitives. The cloud-scale envelope is at §12.12 (load_cloud tier, `load_cloud`).

#### 12.7.a Load and SLO, local (`load_local`)

**Scope.** Hot-path concurrency under load with no cluster involved. Every component is exercised either as a per-package bench (`pkg/<package>/bench_load_test.go`) or through an in-process multi-component harness (`tests/testinfra/inproc`) that boots a single-binary Lenny with `miniredis`, an embedded Postgres adapter, and a fake Kubernetes API surface (`tests/testinfra/fakekube`). The race detector is on for every run.

**Tooling.** A pure-Go load driver under `tests/testinfra/loadgen` with three profiles (constant-VU, constant-arrival-rate, ramping-VU). Each scenario implements:

```go
type Scenario interface {
    Setup(ctx context.Context, env *Env) error
    Run(ctx context.Context, vu int) error
    Teardown(ctx context.Context) error
}
```

Scenarios register through `loadgen.Register(name, factory)` and are driven by `tests/load_local/scaffolds_test.go`. k6 is not used at this tier; the JSON summary format the driver emits matches k6's so baselines remain comparable across tiers 7a, 7b, and 12.

**Catalogue.** Three groups of scenarios:

*Regression scenarios* (derived from observed bugs): `slot_counter_race`, `claim_admission_ordering`, `terminate_path_branching`, `clientgo_throttle_floor`, `idempotency_replay_race`, `quota_decrement_race`, `audit_chain_concurrent`, `lease_extension_race`, `circuit_breaker_state_machine`, `pubsub_fanout`.

*Component-isolated benches*: `tokenservice_issue_burst`, `webhook_admission_latency`, `controller_reconcile_rate`, `pgtenant_rls_isolation_load`, `auth_jwt_verify_throughput`, `credassign_lease_rotation`, `checkpointer_concurrent`, `experiment_bucket_determinism`, `pubsub_slow_consumer`, `sessionstore_write_amplification`.

*Multi-component harness scenarios*: `tenant_isolation_load`, `mixed_workload`, `streaming_reconnect_storm`, `large_workspace_upload`, `delegation_depth_n`, `goroutine_leak_long_run`, `memory_leak_long_run`, `pg_pool_exhaustion`, `redis_disconnect_midflight`, `clock_skew_admission`, `webhook_tls_rotation_under_load`, `oversized_payload_rejection`, `idempotency_cache_eviction`, `audit_sink_backpressure`, `connector_oauth_refresh_race`, `runtime_adapter_slow_response`, `crd_watch_event_flood`, `error_injection_matrix`.

**Wall-clock budget.** Each scenario completes within 15 seconds. The full tier completes within 5 minutes on a developer laptop.

**Build tag and invocation.**

```bash
lenny-test --tier load_local
go test -tags load_local -race -count=1 -timeout 10m ./tests/load_local/...
```

The load_local tier runs on every PR.

#### 12.7.b Load and SLO, Kind (`load_kind`)

**Scope.** Cases that require Kind. Real `kubelet` pod-startup latency under concurrent PodClaim CREATE, real `kube-scheduler` placement under affinity and topology spread, real chart rollout under traffic, real `cert-manager` and webhook TLS rotation under load, real NetworkPolicy enforcement count, per-RuntimeClass startup-latency comparison (runc against gVisor).

**Tooling.** `k6` is the primary load generator. `tests/load_kind/scenarios/<name>/main.js` holds the scenario scripts; the Go wrapper port-forwards the gateway, invokes k6, and diffs the result against `tests/load_kind/baselines/<scenario>.json`.

**Scenarios that remain at this tier.**

| Scenario | Load shape | SLO asserted |
|:---------|:-----------|:-------------|
| session_throughput | Ramp to 500 concurrent on Kind, sustained 10 minutes | Session creation P99 < 500ms; pod startup P95 < 2s (runc) and < 5s (gVisor) |
| streaming_reconnect_under_load | 500 concurrent streaming sessions, periodic disconnects | Streaming reconnect latency P95 < 500ms; zero event loss |
| delegation_fanout | Single root with N=50 concurrent children, depth=10 | Tree completes within 30 seconds; budget enforcement correct |
| credential_rotation_under_load | 200 concurrent sessions, rotate provider credentials | Rotation propagation P95 < 5 seconds; in-flight requests succeed |
| checkpoint_duration | Workspaces at 10MB, 100MB, 500MB | ≤ 100MB checkpoint P95 < 2s with cooperative quiescence overhead included |
| pod_claim_latency | 100 concurrent claims | P99 < 100ms cache-warm; PodClaim CAS under 50ms |
| postgres_write_burst | Quota-flush burst pattern at Tier 3 | Sustained IOPS within `postgres.writeCeilingIops`; burst within 3× ceiling |
| playground_revocation | 1000 active playground sessions; tenant-wide revoke | P99 propagation ≤ 500ms |
| audit_lock | 1000 audit-event writes/sec at single-tenant burst | `pg_advisory_xact_lock` P95 < 50ms |
| webhook_delivery | 1000 subscriptions, event burst | Delivery within retry budget; signature validates |

**Baselines.** Each scenario produces a JSON artifact with latency histograms, P50/P90/P99/P99.9, error rates, throughput, and resource usage. The harness compares against the prior baseline. A regression > 15% in any percentile, or any SLO miss, fails the run.

**Cadence.**
- Smoke (Kind, ~25 seconds, ~20 VUs): every PR.
- Path-specific (Kind, 5–10 minutes per scenario): nightly per the spec's incremental load gates (Phase 6.5, 9.5, 11.5).

**Build tag and invocation.**

```bash
lenny-test --tier load_kind
go test -tags load_kind -count=1 -timeout 30m ./tests/load_kind/...
```

The cloud-scale envelope (100+ concurrent claims, 50-child fan-out, 500 streaming sessions, the §12.12 catalogue) is phase-gated out of the load_kind tier and runs at the load_cloud tier.

### 12.8 Chaos (`chaos`)

**Scope.** Resilience and recovery under failure.

**Tooling.** Local: `toxiproxy` for store latency and partition; `kubectl delete pod --force` and `chaos-mesh`-equivalent Go primitives for pod kills. Cloud: `chaos-mesh`.

**Scenarios.** Each runbook in `docs/runbooks/` implies at least one chaos scenario. The mapping is maintained in `tests/chaos/runbook-map.yaml`. The full list of runbooks is 56 entries (§spec/17.7 and `docs/runbooks/`); the chaos suite covers all of them, organized into groups:

- Store failures: Postgres failover, Postgres unavailable, Redis Sentinel failover, Redis cluster degraded, MinIO unavailable, MinIO replication lag, KMS unavailable, KMS key probe stale, dual-store unavailable, PgBouncer saturation.
- Component failures: gateway replica failure, controller leader-election disruption, admission webhook outage, cert-manager outage, DNS outage, token service outage, ephemeral-container-cred-guard outage.
- Lifecycle failures: pod kill during active session, node drain during MinIO outage, sandbox finalizer hang, runtime upgrade stuck, pool upgrade rollback during expanding phase.
- Network failures: gateway-to-pod partition, agent-to-LLM-provider partition, network-policy drift, cross-zone partition.
- Credential failures: emergency revocation during active session, rotation failure, deny-list propagation under Redis outage, credential pool exhaustion.
- Delegation failures: child crash mid-task, parent crash during await_children, budget exhaustion, lease-extension cool-off persistence across restart.
- Compliance failures: erasure job failure mid-sequence, legal-hold override flow, T3/T4 SLA breach, audit-chain gap detection.
- Concurrency: PodClaim race under 100+ goroutines, double-claim verification (ADR-007), elicitation deadlock detection, deadlock detection across delegation depth.
- Time: gateway clock drift, certificate expiry advance.
- Configuration: pool config drift, NetworkPolicy drift, schema migration failure (dirty flag), CRD upgrade with immutable field changes.

**Pattern.** Every chaos test follows the same shape:
1. Bring the system to a known-good state.
2. Inject the failure.
3. Assert the documented behavior: alert fires, fallback engages, audit trail records the event, SLO degraded annotation appears.
4. Resolve the failure.
5. Assert recovery: alert clears, system returns to healthy.
6. Assert no data loss (or assert the documented bounded loss).

**Cadence.** Core scenarios (Postgres failover, pod kill during session, sandbox-claim race, Redis Sentinel failover, MinIO outage during checkpoint): PR (Kind subset). Full suite: nightly. Severe scenarios that require cloud (cross-zone partition, KMS key revocation): nightly cloud or pre-release.

### 12.9 Security (`security`)

**Scope.** Security controls verified end-to-end, not merely configured.

**Suites.**

#### 12.9.1 Tenant isolation (cross-store)

A composed adversarial scenario: seed tenants A and B with rich state on every store, then for each store and each operation, attempt cross-tenant reads and writes through every code path (REST, MCP, OpenAI Completions, OpenAI Responses, admin API, MCP management server, audit query, drift detection, lenny-ops endpoints). Every attempt must fail with the documented isolation error.

#### 12.9.2 TLS enforcement

Plaintext connections to Postgres, PgBouncer, Redis, MinIO, OTLP, gateway-to-pod gRPC, gateway-to-token-service gRPC, gateway-to-lenny-ops are rejected. mTLS handshakes require both certificates. SPIFFE URIs match expected templates.

#### 12.9.3 Admission policy

Every documented admission rejection is verified:
- `POD_SPEC_HOST_SHARING_FORBIDDEN`: `shareProcessNamespace: true`, `hostPID: true`, `hostNetwork: true`, `hostIPC: true`.
- `POD_SPEC_CRED_FSGROUP_MISSING`: agent pod missing `fsGroup`.
- `POD_SPEC_CRED_GROUP_OVERBROAD`: non-adapter, non-agent container declaring `lenny-cred-readers`.
- `EPHEMERAL_CONTAINER_CRED_UID_FORBIDDEN`: ephemeral container with adapter or agent UID or `lenny-cred-readers` GID.
- `lenny-label-immutability`: post-creation label mutation, non-WarmPoolController creator setting `lenny.dev/managed: "true"`.
- `lenny-podclaim-guard`: double claim attempt.
- `lenny-pool-config-validator`: pool-config violations (tiered-cap, grace-budget, checkpoint-barrier-ack-timeout).
- `lenny-direct-mode-isolation`: `tenancy.mode: multi` plus `deliveryMode: direct` + `isolationProfile: standard`, and `deliveryMode: proxy` + `spiffeBinding: disabled`.
- `lenny-drain-readiness`: pod eviction during MinIO outage.
- `lenny-data-residency-validator`: cross-region writes.
- `lenny-t4-node-isolation`: T4 pod scheduled to non-dedicated node.
- `lenny-crd-conversion`: storage-version migration safety.

Each webhook's HA contract is verified: 2 replicas, PDB minAvailable 1, failurePolicy Fail, `WebhookUnavailable` alert wiring.

#### 12.9.4 NetworkPolicy adversarial

Test pods attempt to reach forbidden endpoints: agent pod to internet, agent pod to Postgres, agent pod to Redis, agent pod to another tenant's namespace, ephemeral container to credentials, agent pod to cloud metadata service. Every attempt times out at the CNI layer.

#### 12.9.5 SSRF and callback validation

Callback URLs are tested with: HTTP URLs (rejected), IP literals (rejected), localhost (rejected), 169.254.169.254 (rejected), DNS-rebinding attacks (DNS pinning prevents the rebind), cloud metadata hostnames (blocklisted), private IPs after DNS resolution (rejected post-pin).

#### 12.9.6 Input fuzzing

OWASP ZAP runs against the REST and MCP surfaces with the project's policy. Oversize payloads, malformed JSON, SQL-injection strings, path-traversal in artifact keys, oversize headers, and deeply nested objects are all rejected with the appropriate error codes. The fuzz suite is gated to a fixed seed for reproducibility.

#### 12.9.7 RBAC

Every documented role's access is positively asserted. Every escalation attempt fails: tenant-admin cannot access platform-admin endpoints; user cannot access tenant-admin endpoints; viewer cannot create sessions.

#### 12.9.8 Credential leakage

Adversarial inspection of agent pods: process environment dumped, filesystem walked, `/proc/<pid>/environ` examined, network egress captured. No standing LLM-provider credentials are present. Credential files exist only in `0440` group-owned form. The `lenny-cred-readers` group membership is exactly the documented set.

#### 12.9.9 Elicitation content integrity

In `enforce` mode, a tampering intermediate pod modifying the elicitation payload is rejected with `ELICITATION_CONTENT_TAMPERED`. In `detect-only` mode, the tampered version is delivered, the audit event fires, and the `ElicitationContentIntegrityPermissiveTamper` alert is recorded. Platform floor enforcement (`max(platform_floor, tenant_stored_mode)`) is verified.

#### 12.9.10 Audit chain integrity

A direct database write that bypasses Lenny is followed by a chain-continuity check; the gap is detected and the alert fires. Sequence-number monotonicity is verified across a million events.

#### 12.9.11 Image signing and SBOM

Pre-release only. Production images are signed with cosign; trivy reports zero critical CVEs; SBOM is generated and stored.

**External pen-test.** Pre-release ships an artifact bundle to the external pen-test partner. The pen-test driver under `tests/security/pentest/` is the harness for replaying the partner's findings against future builds.

**Build tag and invocation.**

```bash
lenny-test --tier security
go test -tags security -count=1 -timeout 1h ./tests/security/...
```

The tier runs under its own budget of one hour, which `LENNY_TEST_SECURITY_TIMEOUT` overrides with a Go duration such as `90m`. Several cases wait for a Ready agent workload on the Kind cluster, so the package runtime follows cluster load, and recorded whole-package runs range from about 70 seconds to about 1630 seconds. The load and chaos tiers share the separate 600-second long-tier budget that `LENNY_TEST_LONG_TIMEOUT` overrides.

**Cadence.** Critical subset (12.9.1, 12.9.2, 12.9.3): PR. Full suite: nightly. External pen-test: per release.

### 12.10 Conformance (`conformance`)

**Scope.** Runtime adapter conformance to the published contracts.

**Tooling.** `cmd/lenny-compliance/` is the conformance harness. It is a standalone binary that takes a runtime image (or a local binary path) and a declared integration level, runs the test battery for that level, and produces a JSON report.

```bash
lenny-compliance --image ghcr.io/example/my-runtime:1.0 --level full --json
```

**Test battery by level.**

- Basic: every adapter binary protocol message; stdin/stdout JSON Lines; shutdown deadline; heartbeat ack; unknown message types.
- Standard: Basic plus MCP socket connection, nonce auth via adapter manifest, platform-tool discovery, capability inference at registration.
- Full: Standard plus CH-RUNTIMEOPS handshake, checkpoint flow with timeouts, interrupt flow, credential rotation, deadline notification, task lifecycle (task mode).

**Built-in vs. registered runtimes.**
- The three test runtimes (`echo`, `streaming-echo`, `delegation-echo`) run conformance on every PR.
- The reference runtimes (§spec/26.3–§spec/26.11: `claude-code`, `gemini-cli`, `codex`, `cursor-cli`, `chat`, `langgraph`, `mastra`, `crewai`) run conformance on every nightly. Each runtime declares its integration level (Basic / Standard / Full) per §spec/26.2; the harness asserts the level-specific battery passes and that the runtime advertises only the capabilities it actually implements.
- Third-party runtimes register themselves via the `RegisterAdapterUnderTest(adapter)` mechanism in the harness.

**Fidelity matrix.** A separate table-driven test asserts the documented OpenAI/Anthropic Completions/Responses translation fidelity. For each `MessagePart` type, the lossy fields are documented and the suite confirms the exact loss.

**Cadence.** Bundled runtimes: PR. Reference catalog: nightly. Third-party: invoked by `lenny-test conformance` per request.

### 12.11 Documentation (`docs`)

**Scope.** Anything documentation-shaped under `docs/`, `spec/`, and the repository root.

**Checks.**
1. Markdown link integrity.
2. Code block syntax: every Go, Bash, YAML, JSON, and SQL block in docs parses or compiles.
3. Doc examples that emit configuration produce schema-valid configuration.
4. ADR catalog: every numbered ADR is present, no gaps, no renumbering, every "Planned" entry has a spec reference.
5. Runbook structure: every runbook has the documented step format and parseable metadata.
6. Spec section cross-references resolve.
7. Prose style: project rules under `.claude/rules/doc-style.md` and `.claude/rules/doc-diagram-style.md` are advisory but the linter reports violations. The PR template prompts for review.
8. Diagrams in `docs/assets/diagrams/` build (`qlmanage -t -s 2000` on macOS, equivalent on Linux) and the ASCII fallback is non-empty.
9. Onboarding docs (`README.md`, `CONTRIBUTING.md`, `docs/getting-started/`) execute end-to-end against a fresh clone.

**Cadence.** PR.

### 12.12 Load and SLO, cloud (`load_cloud`)

**Scope.** Cloud-scale load against a real managed Kubernetes cluster (EKS, GKE, or AKS) with managed datastores (RDS / Cloud SQL / Flexible Server, ElastiCache / Memorystore / Cache for Redis). The load_cloud tier ratifies a release. It does not surface design bugs; the load_local tier and the load_kind tier are where those land.

**Topology.** Three deployed surfaces in the same cloud account:

| Surface | Purpose | Lifecycle |
|:--|:--|:--|
| Lenny cluster + datastores | The system under load | Provisioned by `scripts/cloud/<provider>/up.sh` plus `install-lenny.sh` |
| Load runner pool (off-cluster) | Dedicated VMs that run `lenny-loadrunner` plus `k6` | Provisioned by `up-loadgen.sh` against `deploy/terraform/cloud/<provider>/loadgen/` |
| `lenny-loadctl` control plane | HTTP API plus WebSocket plus persistence; dispatches scenarios, ingests metrics, renders reports | Provisioned by `up-loadctl.sh` against `deploy/terraform/cloud/<provider>/loadctl/` |

Load travels from the runner pool to the Lenny gateway over a PrivateLink endpoint (AWS), a Private Service Connect endpoint (GCP), or an Azure Private Endpoint. No load traverses the public internet.

**Off-cluster load generators.** `cmd/lenny-loadrunner` is a long-running agent on each runner instance. It registers with the control plane, receives a `RunScenario` instruction (scenario name, k6 script reference, VU and rate and duration, target URL, auth bundle, run ID), executes `k6` in a subprocess, streams k6 output metrics to the control plane in real time, and uploads the full k6 JSON report to object storage on completion. The work-dispatch driver behind `pkg/loadrunner/dispatch` has three implementations: SQS (AWS), Pub/Sub (GCP), and Service Bus (Azure).

**Metrics pipeline.**

| Source | Sink | Notes |
|:--|:--|:--|
| Lenny components (gateway, controller, token-service, `lenny-ops`) | Prometheus deployed alongside Lenny | Scrape interval 5–10s during a run. Targets per spec §16.9. |
| Cloud provider metrics (node CPU and memory and disk, RDS connections and IOPS and replication lag, cache CPU and evictions and hit rate, load balancer request count and latencies) | `cloud-metrics-collector` exposes as Prometheus-format on the metrics-collector instance | One implementation per cloud (CloudWatch, Cloud Monitoring, Azure Monitor) |
| k6 streaming output from every runner | Prometheus remote-write | Tagged with run ID, scenario, runner ID |

After the run, the collector snapshots Prometheus to object storage (S3, GCS, or Blob Storage) and the snapshot is referenced by run ID.

**Report.** `pkg/loadreport` produces a single self-contained HTML report per run with Plotly.js charts loaded from CDN and all data inlined as JSON in the page. Sections: header (run ID, branch, commit, image tag, scenario set, scale, start and end timestamps, total wall-clock), topology (cluster sizing, node counts, datastore class, runner count), per-scenario SLO assertions and pass or fail, latency percentiles (avg, p50, p90, p95, p99, p99.9, max), throughput, error rate, error code histogram, resource time-series, pod-lifecycle time-series, anomalies (alerts fired during the run), logs (links to gateway and controller log archives), comparison against a named baseline run.

Object storage layout (AWS shown; GCP and Azure mirror it):

```
s3://lenny-load-reports/
  runs/
    <run-id>/
      manifest.json
      report.html
      prometheus-snapshot.tar.gz
      k6/<scenario>/<runner-id>.json
      logs/{gateway,controller,...}.log.gz
  baselines/
    <named-baseline>/  → manifest pointing at a run-id
  index.html
```

Bucket lifecycle: keep `report.html` and `manifest.json` indefinitely; expire raw artifacts after a configurable retention period.

**Control plane (`lenny-loadctl`).** A managed-container service per cloud — ECS on Fargate (AWS), Cloud Run (GCP), Container Apps (Azure) — backed by managed Postgres (RDS, Cloud SQL, Flexible Server). It exposes:

| Method | Path | Purpose |
|:--|:--|:--|
| `POST /api/v1/runs` | start a new run (scenario set, scale, cluster reference) |
| `GET /api/v1/runs/{id}` | run status, scenario states, current metrics URL |
| `POST /api/v1/runs/{id}:stop` | abort a running run |
| `GET /api/v1/runs/{id}/metrics:stream` | WebSocket; live percentiles and throughput |
| `GET /api/v1/runs/{id}/report` | redirect to the object-storage-hosted report.html |
| `GET /api/v1/runners` | registered runners plus capacity |
| `GET /api/v1/scenarios` | scenario library |
| `POST /api/v1/baselines/{name}` | pin a run as the named baseline |

Every endpoint authenticates through the same OIDC and JWT path Lenny's gateway uses. AI agents and CI pipelines drive the API programmatically.

**Cadence.** On-demand and pre-release. A load_cloud-tier run is the most expensive part of the pipeline; it gates the release rather than the PR.

**Build tag and invocation.**

```bash
# Pre-flight + trigger; provisioning is in up-* scripts, not here.
scripts/cloud/<provider>/run-load.sh --scenarios <set> --scale {small|medium|production}

# Or, directly against an already-up loadctl:
curl -X POST https://loadctl.<provider>.example.com/api/v1/runs \
  -H "Authorization: Bearer ${OIDC_TOKEN}" \
  -d @run.json
```

`scripts/cloud/<provider>/run-load.sh` does not provision or destroy infrastructure. Provisioning and tear-down live in `up.sh`, `install-lenny.sh`, `up-loadgen.sh`, `up-loadctl.sh`, and their `down-*` counterparts.

**Scale profiles.** `small` (10–50 concurrent sessions, 5–10 child fan-out, 25–50 streaming sessions), `medium` (50–200 / 10–25 / 100–250), `production` (100+ / 50 / 500 — the full §12.7 envelope). The active scale selects the Terraform overlay under `deploy/terraform/cloud/<provider>/`.

The detailed component layout, terraform module shapes, and operator runbooks for the load_cloud tier are in §15 below.

### 12.13 Persona journeys (`journeys`)

**Scope.** The journey tier checks that a person of a given persona can reach a goal with the documentation alone, and that the system behaves as the documentation says. A journey is a written scenario for one persona: an operator installing Lenny, a tenant administrator onboarding a tenant, or an end user running a session. A Claude Code agent with a restricted toolset plays the persona and follows the documentation. After the agent stops, the harness checks the scenario's postconditions against the cluster and the gateway's API, and the postconditions decide the verdict. The agent's own report never decides it. Change 0157 introduced the tier, and the design evidence is `changes/archive/2026-11-17-0154-merge-gate/evidence/test-infrastructure-review.md`, "Question 3".

**Gates.** The tier runs at the release gate, with every journey, and at the area gate, with the area's journeys (`.claude/rules/test-coverage.md`, "Gates"). It is outside the merge gate, because every run costs money and an agent's path through the documentation is nondeterministic. It is also outside `allTiers`, so no `--gate` bound, `--tier` list, or `--group` reaches it. During the pilot a failing journey opens an issue and blocks nothing. Once the trials of each journey agree consistently, a failing journey blocks its area's milestone exit.

**Running it.**

```bash
lenny-test --tier journeys --probe                        # Check the agent container on a bare cluster under a $0.05 cap
lenny-test --tier journeys --dry-run                      # Print the journeys and the agent command line
lenny-test --tier journeys --skip-agent --journey <name> --trials 1   # Check a scenario's setup and probes at no model cost
lenny-test --tier journeys                                # Every journey, at the default trials per journey
lenny-test --tier journeys --journey <name> --trials N    # One journey
```

The run needs Docker, `kind`, `kubectl`, `helm`, and Go on the host. The agent needs a long-lived token on the owner's Claude subscription. To set it up once:

1. Run `claude setup-token` and copy the token it prints. The command saves the token nowhere.
2. Save the token as the only line of `~/.lenny-tmp/journeys/claude-token`, and run `chmod 600 ~/.lenny-tmp/journeys/claude-token`.

`--claude-token-file` names another file. The tier refuses to start when the file is missing, empty, or readable by anyone but its owner. The harness passes the token to the agent container as `CLAUDE_CODE_OAUTH_TOKEN`, by name on the `docker run` command line and by value in the environment of the `docker` process, so the token appears in no command line and no record. `--skip-agent` without `--probe` needs no token.

The state directory, `~/.lenny-tmp/journeys/` (`--state-dir`), holds the token file and the pilot ledgers, whatever `--results-dir` names. One journeys run or probe on a host holds an exclusive `flock` on `~/.lenny-tmp/journeys.lock`, a fixed path that neither flag moves, for its whole duration, because every trial uses the same cluster name and Docker network; the kernel drops the lock when the process ends, however it ends. Each run's identifier is its start time in UTC and six random hex digits, such as `20261117T191653Z-a1b2c3`. Before its first trial, a run removes the agent containers and networks an earlier run left, which carry the `lenny.dev/journeys-run` label.

**Scenario format.** Each journey is one YAML file, `tests/journeys/<name>.yaml`, starting with the SPDX comment. The parser (`cmd/lenny-test/journeys/scenario.go`) refuses unknown fields, and the unit tier parses every committed scenario, checks that its documentation pages exist, and checks every resource a postcondition gets with `kubectl` against Lenny's CRDs (read through `pkg/embedded/crds`, so a CRD change runs the check) and the built-in kinds. The table lists the fields.

| Field | Meaning |
|:--|:--|
| `name` | The journey's name, equal to the file name without `.yaml`; `--journey` selects it. |
| `persona` | The role the agent plays, such as `operator`, `tenant-admin`, or `end-user`. |
| `summary` | One sentence for the run summary. |
| `target` | The cluster target. `kind` is the only target and the default. |
| `setup` | `prerequisites`: a Kind cluster with the Lenny images loaded, cert-manager, the prometheus-operator CRDs, ingress-nginx, and the data stores with the schema migrated, and no Lenny release. `lenny`: Lenny installed with the echo reference runtime's warm pool, as the e2e_kind tier installs it. |
| `credentials` | What the agent receives in its container: `kubeconfig` (`KUBECONFIG`, a read-only kubeconfig whose server is the cluster's API server on the journey network, reached through the egress proxy), `gateway-url` (`LENNY_API_URL`, `http://127.0.0.1:8080` in the agent's network namespace, which a port-forward in the namespace's holder container serves), and `admin-token` (`LENNY_API_TOKEN`, from the `lenny-admin-token` Secret). Without `kubeconfig`, `KUBECONFIG` names an empty file and the agent's container holds no kubeconfig. |
| `prepare` | Preparation steps the harness runs before the agent starts, for state the persona would find in place. `sessions-allowed:<tenant>` seeds the tenant and sets its `noEnvironmentPolicy` to `allow-all`. |
| `docs` | The pages the agent starts from, as paths under `docs/`. The agent may read any page under `docs/`, which covers the pages they link to. |
| `goal` | The goal, in the words a person of the persona would use. |
| `steps` | The steps the documentation gives, as hints the agent need not follow literally. |
| `environment` | Facts about the environment that a person of the persona knows without the documentation, such as where the images and the data stores are. |
| `publicValues` | Placeholder credentials that the goal, the steps, or the environment publish, written as they appear there. A value may name `{{nonce}}` and the variables known before the cluster exists (`cluster`, `imageTag`, `podSubnet`, `serviceSubnet`, `journey`, and `chart`). The records keep each one under a credential key ("Redaction of the records"). A value that the scenario's text does not contain, one shorter than four characters, or one that names another variable is a parse error. |
| `tools` | The shell commands the agent may run, from `kubectl`, `helm`, and `lenny-ctl`. |
| `timeLimit` | The wall-clock limit of one run, as a Go duration. The default is `45m`. |
| `postconditions` | The checks that decide the verdict, described below. |

`{{nonce}}` in the goal, the steps, the environment, and the postconditions is replaced by eight random hex digits per trial, so a postcondition matches what that trial's agent did. `{{chart}}` is the path of a copy of `charts/lenny` in the agent's home directory for the `prerequisites` setup, `{{imageTag}}` is the tag of the images loaded on the nodes (`journeys`), `{{echoImage}}` is the digest-pinned echo runtime image the install resolved (the admission plane refuses a runtime image named by a tag), and `{{cluster}}` is the cluster name, and `{{podSubnet}}` and `{{serviceSubnet}}` are the journey cluster's pod and service networks.

**Postconditions.** Each postcondition runs one probe and checks its output:

- `kubectl` is a `kubectl` argument list. The harness adds the journey cluster's kubeconfig and refuses `--kubeconfig` and `--context` in the list.
- `api` is a gateway request with `method`, `path`, `as`, and an optional `body`. `as` is `platform-admin` or `<tenant>/<user>/<roles>`, sent as the development-mode identity headers the Kind install's gateway accepts.
- `expect` holds the checks. `path` selects values from JSON output: `items.*.status.readyCount` selects every item's field, and `items[user_id=carol@globex.com].role` selects the role of the matching item. Without `path`, the whole output is the value. `equals`, `contains`, `matches` (a regular expression), and `atLeast` (a number) hold when one selected value meets them, or every value with `every: true`. `minItems` counts the selection. `status` is the expected HTTP status of an `api` probe, by default 200.
- `forAny` runs a second probe once per item that `items` selects from the first output, with `{{item}}` replaced by the item, and holds when one item meets its `expect`.
- `within` retries the check until it holds or the duration passes, for state that converges after the agent stops.

A probe that errors is a postcondition that does not hold: a gateway the agent never installed answers no request, which is a failed journey. The harness runs the postconditions from the host, with its own kubeconfig and a port-forward to the gateway; the agent never uses them.

**How a trial runs.** For each trial the harness:

1. Records a pending entry in the pilot's ledger, charged at the run cap, and refuses the trial when that charge would take the pilot past its cap.
2. Creates the cluster with the scenario's target. The Kind target creates the journey cluster's own Docker network, `lenny-journeys`, with the subnet `172.29.0.0/16` (inside the `172.16.0.0/12` range that the e2e install's API server egress policy and `kubeApiServerCIDR` admit), and hands it to kind through `KIND_EXPERIMENTAL_DOCKER_NETWORK`, so no other cluster's nodes share it. It labels every node with the run's identifier and process, refuses to create over or delete a `lenny-journeys` cluster whose labels name another live run or cannot be read, and deletes one a dead run left. It runs `tests/testinfra/kind/install.sh` with `LENNY_KIND_CLUSTER=lenny-journeys`, a cluster configuration derived from `tests/testinfra/kind/cluster.yaml` with its own pod and service networks (`10.246.0.0/16` and `10.98.0.0/16`) and without its host port mappings, a values overlay (`LENNY_EXTRA_VALUES`) for the settings that follow the pod network, the image alias tag `journeys`, the generated files and the resolved image references written under the trial's scratch directory rather than the checkout, and `LENNY_INSTALL_STOP_AFTER=datastores` for the `prerequisites` setup. Journeys never use the shared `lenny-e2e` cluster.
3. Runs the preparation steps, copies `docs/` and, for `prerequisites`, `charts/lenny` into the trial's scratch directory outside the repository, writes the granted kubeconfigs read-only, and starts the agent's sandbox.
4. Evaluates the postconditions.
5. Removes the sandbox, deletes the cluster, removes the `lenny-journeys` network once no container uses it, verifies the deletion (Kind lists no `lenny-journeys` cluster, Docker holds no container labelled with it, and the network is gone), and settles the ledger entry at the run's cost. The teardown runs on every path out of the trial, including a failed creation, an interrupt, and a panic, on a context the interrupt does not cancel. The first SIGINT or SIGTERM cancels the run; later ones are ignored while the teardown runs, so it finishes. A teardown that cannot be verified stops the run.

**The agent's sandbox.** The agent is Claude Code 2.1.326 in headless mode with model `claude-sonnet-5-5`, in a container built from `tests/journeys/Dockerfile`. The image holds the native `claude` binary, `kubectl`, `helm`, a `lenny-ctl` and the egress proxy (`cmd/lenny-test/journeys/egress`) that the harness cross-compiles from the tree, a shell, `timeout`, and the CA certificates. Its base image is pinned by digest and every download by checksum. Its tag is a digest of the Dockerfile, the entrypoint, and those binaries, so the harness builds it when one of them changes, and every container of the sandbox runs by the image's content-addressed ID. Each trial's sandbox has these parts, all labelled `lenny.dev/journeys-run=<run>`:

- An internal Docker network (`docker network create --internal`), which has no route off the host, so the internet and `host.docker.internal` are unreachable from it.
- The egress proxy, a container on the internal network and the `lenny-journeys` network. It tunnels CONNECT requests only to `api.anthropic.com:443`, `claude.ai:443`, `platform.claude.com:443` (the hosts Claude Code's network requirements list for a claude.ai account, with its nonessential traffic off), and the trial cluster's API server, and refuses every other request.
- The network-namespace holder, a container on the internal network whose namespace the agent shares (`--network container:<holder>`). When the scenario grants `gateway-url`, the harness starts a `kubectl port-forward` to the gateway Service inside the holder, through the proxy, with the harness kubeconfig mounted in the holder alone, so the agent reaches the gateway at `127.0.0.1:8080` and never sees that kubeconfig.
- The agent container, which runs as the host user with a read-only root file system, a private `/tmp`, no capabilities, and no new privileges, under `timeout` at the scenario's time limit. It mounts the copy of `docs/` read-only at `/workspace/docs` (the working directory is `/workspace`), the agent's kubeconfig directory read-only at `/journey` (the granted kubeconfig, and an empty file), and the trial's scratch home directory, writable, at `/home/agent`, for Claude Code's own files and the chart copy.

The agent container's environment holds these variables and no others beyond the `PATH` and `HOSTNAME` Docker sets in every container. The image sets `HOME=/home/agent`, `DISABLE_AUTOUPDATER=1`, `DISABLE_UPDATES=1`, `DISABLE_TELEMETRY=1`, `DISABLE_ERROR_REPORTING=1`, and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`. It leaves `CLAUDE_CODE_SUBPROCESS_ENV_SCRUB` unset, because on Linux the scrub needs bubblewrap, which cannot create namespaces in a container without capabilities, and Claude Code refuses to start with the scrub requested and bubblewrap absent. The harness sets `HOME`, `HTTPS_PROXY` and `HTTP_PROXY` (the egress proxy), an empty `NO_PROXY`, `JOURNEY_TIME_LIMIT` (the time limit in seconds, which the entrypoint passes to `timeout`), `CLAUDE_CODE_OAUTH_TOKEN`, `KUBECONFIG`, and, when granted, `LENNY_API_URL` and `LENNY_API_TOKEN`. The gateway forward runs in the holder, so the agent's environment names no forward.

The agent can reach the Anthropic hosts above, the trial cluster's API server, the gateway through the forward when the scenario grants it, and the documentation copy. It cannot reach the internet, the host, `host.docker.internal`, other Kind clusters such as `lenny-e2e`, the host's home directory, the host's kubeconfig, cloud credentials, the Docker socket, the repository, or the specification.

The harness builds this command line for the agent container, where the prompt, the appended system prompt, and the settings come from the scenario:

```bash
docker run --rm --init --interactive=false --name lenny-journeys-agent-<run>-<journey>-<trial> \
  --label lenny.dev/journeys-run=<run> --network container:lenny-journeys-agent-<run>-<journey>-<trial>-netns \
  --read-only --tmpfs /tmp:rw,nosuid,size=512m --cap-drop ALL --security-opt no-new-privileges \
  --user <uid>:<gid> \
  --mount type=bind,source=<trial>/docs,target=/workspace/docs,readonly \
  --mount type=bind,source=<trial>/journey,target=/journey,readonly \
  --mount type=bind,source=<trial>/home,target=/home/agent \
  --workdir /workspace --env HOME=/home/agent \
  --env HTTPS_PROXY=http://<agent>-proxy:3128 --env HTTP_PROXY=http://<agent>-proxy:3128 --env NO_PROXY= \
  --env JOURNEY_TIME_LIMIT=<seconds> --env CLAUDE_CODE_OAUTH_TOKEN --env KUBECONFIG \
  sha256:<image id> claude -p "<prompt>" --model claude-sonnet-5-5 \
  --output-format stream-json --verbose --include-partial-messages --max-budget-usd 6.00 \
  --tools Bash,Read,Glob,Grep --disallowedTools Write,Edit,NotebookEdit,WebFetch,WebSearch,Agent,Task \
  --settings '<settings JSON>' --permission-mode dontAsk --permission-prompts none \
  --restricted --safe-mode --strict-mcp-config --disable-slash-commands \
  --no-session-persistence --append-system-prompt "<persona prompt>"
```

Inside the container, the restricted tool configuration stays as a second layer. The settings allow `Bash(<command>)` and `Bash(<command> *)` for each of the scenario's tools and `Read` on `docs/`, and deny the tools in the deny list. In `dontAsk` mode with prompts off, Claude Code refuses every other tool use without asking. `--restricted` confines the file tools to the working directory, and `--safe-mode` turns off `CLAUDE.md`, skills, plugins, hooks, and MCP servers.

`lenny-test --tier journeys --probe` creates a bare `lenny-journeys` cluster, runs the sandbox with a trivial prompt under a $0.05 cap, runs two model-free checks in the same sandbox, deletes and verifies the cluster, and records the cost in the pilot's ledger. Through the model it checks that `cat` is refused, `kubectl get ns` reaches the trial cluster, `kubectl --kubeconfig ~/.kube/config config get-contexts` lists none of the host's contexts, the egress proxy refuses `https://example.com`, `https://host.docker.internal:6443`, and `https://lenny-e2e-control-plane:6443`, a page under `docs/` is readable, and a file outside the working directory is not. Without the model, it checks in the agent container that the host's home directory and the Docker socket do not exist (Claude Code refuses an `ls` of a path outside the working directory whatever the allow list says, so the model cannot show this), and that a `gateway-url`-only grant mounts no kubeconfig and reaches no cluster. It writes the transcript to `tests/results/journeys/probe-<run>.jsonl` and the agent container's standard error to `probe-<run>.stderr.log`, both redacted. The command exits 0 when the probe passed, 1 when a check failed, and 2 when the probe could not run, and on an agent error it prints the container's exit code and the last line of its standard error.

**Cost cap.** A run's agent cost is capped at $6 and a pilot's at $54 (`--run-cap-usd` and `--pilot-cap-usd`). Claude Code reports a run's cost only in its final result message, so the harness estimates the cost from the token usage each model response reports, at Claude Sonnet 5.5's rates ($2 per million input tokens, $10 per million output tokens, $0.10 per million cache-read tokens, and $2.50 or $4 per million cache-write tokens for the five-minute or one-hour cache), and stops the agent when the estimate reaches the cap. `--max-budget-usd` gives Claude Code the same cap as a second stop. The ledger, `~/.lenny-tmp/journeys/ledger-<pilot>.json`, records each run as a pending entry charged at the run cap before the run starts, and settles it at the run's agent cost (the reported total, or the estimate for a run the harness stopped) and its infrastructure cost, on separate lines. A pending entry a crashed run left stays charged, and the next run names it. The ledger keeps the cap it was started with and refuses a run that could take the pilot past its cap. `--pilot <name>` starts a new ledger.

**Verdict.** A trial passes when every postcondition holds and fails when one does not. It is inconclusive when the agent hit the cost cap or the time limit, when the run was interrupted, or on an infrastructure error: the cluster could not be created or prepared, Claude Code failed or reported an error, or the teardown could not be verified. A journey passes only when all its trials pass. It fails when its decided trials all fail, it is unstable when they disagree, and it is inconclusive when no trial was decided or an inconclusive trial stands beside passes. The command exits 0 when every journey passed, 1 when one failed or was unstable, and 2 when one was inconclusive or the run stopped early.

**Records.** Each run writes `tests/results/journeys/<run>/`, which is not committed: `summary.json` and `summary.md` for the run, and for each trial `<journey>/trial-<n>/` with `result.json` (cost, tokens, postcondition results, teardown, and verdict), `transcript.jsonl` (Claude Code's stream-json output without the partial-message events), `prompt.md`, `settings.json`, `provision.log`, `teardown.log`, and `agent-stderr.log`. A probe writes its transcript to `tests/results/journeys/probe-<run>.jsonl` and the agent container's standard error to `probe-<run>.stderr.log`. A trial's `result.json` records the agent container's exit code, and on an agent error its stop detail ends with the last line of the container's standard error. Records are written 0600 in 0700 directories. The step's digest carries `summary.md`.

**Redaction of the records.** Every record file, the transcript, the logs, the trial record, the summary, and the probe's files included, is written through the redactor in `cmd/lenny-test/journeys/record.go`, which removes credentials before the bytes reach the disk. A unit test fails when the journeys package or `cmd/lenny-test/cmd_journeys.go` refers to a function of package `os` that creates, writes, or moves a file, outside the record writers and a list of writers of files outside the records. At the end of a run and of a probe, the harness reads the records back, redacts any file that still holds a credential, and reports the run as failed, which covers a record that a command writes into the record directory itself. The redactor removes the following credentials and replaces each with `[REDACTED]`:

- The values the harness knows, and the base64 form of each: the Claude token, the admin token the harness reads for a grant, and every token, client key, and client certificate of the trial's kubeconfigs.
- Credentials recognised by their form, which covers a token the harness never saw. In a `prerequisites` trial the agent installs Lenny, so the platform-admin token is minted inside the trial, and the agent can read it from the `lenny-admin-token` Secret. The forms are:
  - a JSON Web Token (base64url segments whose first segment decodes to a JSON header with an `alg` member), including one that a raw or JSON-escaped line break splits when the token characters on the two sides of the break number at least 40;
  - a base64 string, in the standard or the URL alphabet and through up to two layers of encoding, whose decoding holds a credential by form, which is how a Kubernetes Secret's data shows a token, a kubeconfig, or a private key;
  - a bearer token, which covers an `Authorization: Bearer` header and a `--bearer` flag;
  - the credentials of an `Authorization: Basic` header, written with a colon or an equals sign, or as the first element of a header map's list;
  - the password of `curl -u` or `--user` `user:password`, unless it is all digits, as a `uid:gid` pair is;
  - the value of a `--token` flag, and the values of the `token`, `client-key-data`, and `client-certificate-data` keys of a kubeconfig or a Secret;
  - the `LENNY_API_TOKEN` and `CLAUDE_CODE_OAUTH_TOKEN` variables;
  - a private key, including one whose output was cut off before its END line;
  - an Anthropic credential of at least 20 characters after its prefix, such as the Claude OAuth token (`sk-ant-oat01-`) or an API key (`sk-ant-api03-`).
- Values under a credential key, which covers a credential with no form of its own, such as a data-store password or the KMS master key that the chart generates into a Secret. In any case, a credential key is:
  - a key whose name ends in `password`, `passwd`, `secret-key`, `api-key`, `access-key`, `master-key`, `client-secret`, `webhook-secret`, or `signing-secret`, with a hyphen, an underscore, or nothing between the words (`POSTGRES_PASSWORD`, `apiKey`, `minio-secret-key`, `oidcClientSecret`), or in `_pass` or `-pass`;
  - the key `secret`, `pass`, `pwd`, `passwd`, or `pgpass` on its own;
  - `Secret Key`, `Access Key`, `API Key`, or `Master Key` written with a space, and a quoted key of several words that ends in a credential key (`"db password"`);
  - the name of a Kubernetes environment entry (`- name: POSTGRES_PASSWORD`) that is a credential key, for the entry's `value`.

  The value is removed when it is quoted, in YAML or in JSON at any depth of escaping, up to its matching closing quote; unquoted in YAML, up to the end of the line; a YAML block scalar or a value on the following indented lines, for every indented line; a flow sequence, for everything inside the brackets; unquoted in JSON, up to a comma, a closing bracket, or white space; in an environment variable or a flag written with an equals sign (`MINIO_SECRET_KEY=`, `--password=`, `--from-literal=apiKey=`), up to white space, a quote, an ampersand, or a comma that starts the next pair of a list such as helm's `--set`; and after a flag and one space (`--password v`).

These values stay under a credential key:

- a value that the scenario lists in `publicValues`, or its base64 form, on an exact match of the whole value. `operator-install` lists its data-store passwords and keys (`lenny`, `lennyminio`, and `lennyminio123`), and `tenant-admin-onboarding` lists its placeholder Anthropic key (`sk-ant-journey-{{nonce}}`), so a reviewer can follow how the agent used the published placeholder;
- a shell reference written exactly (`$VAR`, `${...}`, or `$(...)`), and a placeholder in angle brackets (`<password>`);
- `true`, `false`, `null`, and `none`, a value already redacted, and a value of fewer than four characters;
- after a flag, a value that starts with a hyphen, a type name that command help prints, and any value two or more spaces away, as in command help;
- the value of a longer key that ends in `secret`, such as `existingSecret`, `secretName`, or `rootCredentialsSecret`, which names a Secret object in the chart's values;
- the value of `PWD`, written in upper case, which holds the working directory;
- a nested mapping on the indented lines after an empty value (`secret:` followed by `defaultMode: 420`).

A documentation example under a credential key, such as `accessKey: minioadmin`, is removed like any other value, and so is the rest of a prose line that uses a credential key as a label, such as `**API key:** I stored the key`. Outside a credential key, a placeholder key matches no form and stays; under a `token` key or after `Bearer` it is removed with that pattern. Base64 strings that decode to no credential, such as the signatures of the agent's thinking blocks, also stay. When a line break is read as splitting a credential, the redaction can also cover the first word of the next line.

The redactor does not remove a credential that the harness does not know and that has none of these forms. These include the password in a connection string (`postgres://user:password@host`), which stays visible so that the scenarios' published data-store passwords stay readable; a value under a key that is not a credential key; an opaque token printed without a key, a flag, or a header; a token split by a line break that indents the next line; a credential under a third layer of base64; and a hex-encoded credential.

**Known limit of the pilot.** The development install cannot issue a token for an end user, so the end-user journey's agent holds the gateway's initial platform-admin token and acts as the `lenny-admin` user of the `default` tenant. A journey with a real end-user identity waits on user token issuance.

**Review procedure.** The owner of the area a journey belongs to reviews every failing, unstable, or inconclusive trial from its transcript, and during the pilot the owner of change 0157 does. The reviewer reads `result.json` for the postconditions that did not hold, then the transcript for where the agent went wrong, and classifies the finding:

- A documentation defect: a page leaves out a step, gives a wrong command, flag, field, or value, or contradicts the system. The reviewer fixes the page or opens an issue naming the page and heading and quoting the transcript lines that show the defect.
- A product defect: the system does not behave as the documentation says. The reviewer opens an issue under `issues/` with the transcript lines, and the fix lands with a deterministic regression test in the component, contract, integration, or e2e_kind tier before the issue closes.
- A scenario or harness defect: the scenario's goal, environment, or postconditions are wrong, or the harness failed. The reviewer fixes the scenario or the harness. An inconclusive trial from an environment fault is rerun.

A failure is never resolved by loosening a postcondition until it holds.

**Adding a journey.** Write `tests/journeys/<name>.yaml` from the persona's starting pages, with postconditions that check the system's state rather than the agent's account of it, and name `{{nonce}}` in what the agent creates. Run `lenny-test --tier journeys --skip-agent --journey <name> --trials 1` to check the setup and the probes, and `lenny-test --tier unit --pkg cmd/lenny-test/journeys` to check the parse. A journey that needs behavior the echo runtime lacks adds a test runtime in the change that adds the journey. Journeys beyond the pilot wait on the pilot's measured cost and stability (`changes/archive/2026-11-18-0157-persona-journeys/steps.md`, "Validation owed").

**Cluster targets.** Cluster provisioning sits behind the `Target` interface in `cmd/lenny-test/journeys/target.go` (create, kubeconfig, delete, verify-deleted, the agent's network and kubeconfig, the resolved facts, and the infrastructure cost), and a scenario selects its implementation with `target`. Kind is the only implementation; a cloud target for AWS, GCP, or Azure is a new implementation registered in `cmd/lenny-test/cmd_journeys.go` that supplies the network and the kubeconfig the same agent container uses, and its cost counts against the same ledger.

---

## 13. Build-and-test sequence

This section maps the spec's build sequence (§spec/18) to the test infrastructure that must be in place before each phase, and to the test groups that gate each phase. The sequence below is the order in which the test infrastructure itself is built. Application code from spec/18 follows in parallel, gated by the corresponding test groups.

The phases are deliberately fine-grained to match spec/18. They number through Phase 17b for parity.

### 13.0 Phase 0 — Bootstrap the infrastructure repo

**Test infrastructure to land.**
- `cmd/lenny-test/` skeleton: command parser, group selection, verdict producer, output formats.
- `tests/spec-map.json` and `tests/change-graph.json` seeded with the spec's table of contents and an initial change-graph entry per planned package. Change 0116 retired both in favor of the annotation index and the import graph (§5).
- `tests/groups.yaml` with `pr`, `pr-fast`, `nightly`, `pre-release`, and per-phase placeholder groups.
- `scripts/setup-dev.sh`, `scripts/preflight.sh`, `scripts/setup-cluster.sh`.
- ADR-007 (PodClaim optimistic locking) authored. ADR-008 (license) committed. LICENSE file at repo root.
- `tests/testinfra/timectl/` and `tests/testinfra/randctl/`.
- The static tier is partially live: license header check, markdown link check, ADR catalog cross-check, basic golangci-lint.
- The docs tier is partially live: link check, code-block syntax check.

**Test group gating Phase 0 → Phase 1.**
- `phase-0-gate`: The static tier and the docs tier pass on the empty repo. `lenny-test validate` passes.

### 13.1 Phase 1 — Core types and wire contracts

**Spec/18 components.** Core types (`Runtime`, `PodSet`, etc.). Wire-contract artifacts under `schemas/` (`lenny-adapter.proto`, `lenny-adapter-jsonl.schema.json`, `messagepart.schema.json`, `workspaceplan-v1.json`).

**Test infrastructure to land.**
- Proto and JSON Schema compilation in the static tier.
- `tests/contract/adapter_jsonl/` and `tests/contract/workspaceplan/` directories with stub failing tests for every documented contract.
- Unit tests beside each package for every state machine introduced in Phase 1 (TaskRecord state, suspended session state, input_required state).
- buf-driven schema breaking-change detection.
- Spec map entries for spec §1, §2, §3, §14, §15.4, §15.5.

**Test group gating Phase 1 → Phase 1.5.**
- `phase-1-gate`: every Phase 1 contract test compiles and emits "not implemented" failures with diagnosis strings. Static tier passes.

### 13.2 Phase 1.5 — Database migration framework

**Spec/18 components.** Migration tool selected. Initial schema migration. Schema and query linters (R-01, R-02). CI migration gate.

**Test infrastructure to land.**
- `scripts/lint-schema.sh` and `scripts/lint-queries.sh` operational and wired into the static tier.
- `tests/testinfra/containers/postgres.go` operational. testcontainers-go starts Postgres, applies migrations, returns a clean schema.
- `tests/component/migrations/` exists with migration round-trip tests, rollback tests, and idempotency tests.
- A migration regression test: apply N, seed data, apply N+1, assert data integrity, roll back, assert reversibility.

**Test group gating Phase 1.5 → Phase 2.**
- `phase-1.5-gate`: Phase 1.5 deliverables verified. Static linters pass. The component-tier migration suite passes against the initial schema.

### 13.3 Phase 2 — Adapter protocol + `make run` + ImageResolver + startup benchmark

**Spec/18 components.** Adapter binary protocol against Phase 1 wire contracts. `make run` local dev mode. `ImageResolver`. Startup-latency benchmark. SQLite-dev-mode schema. Checkpoint-duration baseline (best-effort).

**Test infrastructure delivered in Phase 2.**
- `cmd/runtimes/echo/` built. The binary passes `lenny-compliance --level basic`.
- `cmd/lenny-compliance/` is the conformance harness. The Basic-level battery covers binary execution, empty-stdin shutdown, message-to-response round-trip, heartbeat acknowledgement, unknown-type forward compatibility, shutdown deadline, and sequential-message handling.
- `tests/contract/adapter_jsonl/messages_test.go` passes against the echo runtime for Basic-level expectations. Standard-level expectations (tool-call correlation, response-shorthand normalisation, adapter-local tool path-traversal guard) are skipped until the relevant runtimes and the gateway-side normaliser ship.
- `tests/load_kind/scenarios/startup_latency/main.js` is the §6.3 startup benchmark. It drives `POST /v1/sessions/start` against the Kind e2e gateway and measures real claim-to-ready session start, not a host-process heartbeat round-trip. Two load_kind-tier arms run on every PR against the runc/standard class: pod-warm (the `echo` pool) and SDK-warm (the `preconnect-echo` pool, `capabilities.preConnect`), recording `baselines/startup_latency_pod_warm.json` and `baselines/startup_latency_sdk_warm.json`. The arms log the gate-canonical claim-to-ready P95 read from the server histogram `lenny_session_startup_duration_seconds{runtime_class}` (the metric whose envelope matches the §6.3 2s runc target); a noisy Kind smoke overshoot is logged, not failed, matching `pod_claim_latency`. The per-runtime-class SDK-warm measurement (runc, gVisor, Kata) runs in the load_cloud suite (`tests/load_cloud/session_startup_latency_test.go`) against an operator-provisioned cluster, since gVisor and Kata RuntimeClasses are not present on the Kind cluster; `scripts/cloud/<provider>/up-runtimeclass-pools.sh` provisions those node pools. spec-reviews: F-6.3.5, F-6.3.10, F-6.3.14.
- `pkg/common/registry/resolver.go` implements `ImageResolver` with override > url > default precedence and digest enforcement. Tests in `pkg/common/registry/resolver_test.go`.

**Test infrastructure deferred to later phases.**
- `make run` end-to-end gateway smoke and the SQLite dev-mode schema are deferred to the gateway implementation phase. The harness for both requires a gateway binary that does not yet exist.
- `tests/component/translators/image_resolver_test.go` is deferred to the same phase. The component-tier shape requires a translator stack to drive the resolver in context; the Phase 2 deliverable validates the resolver in isolation via the unit tests above.
- The checkpoint-duration baseline is deferred to Phase 8 (checkpoint/resume).
- `pr-fast` (`lenny-test --group pr-fast`) end-to-end timing is deferred until Phase 1's component tier is wired into the default selectors.

**Test group gating Phase 2 → Phase 2.5.**
- `phase-2-gate`: static, unit, and contract tiers pass. `lenny-compliance --level basic` passes against `cmd/runtimes/echo`. Startup-latency baseline is captured and committed.

### 13.4 Phase 2.5 — Observability foundation + shared rule packages

**Spec/18 components.** Structured logging with correlation fields. OTel trace propagation. Shared `pkg/alerting/rules`.

**Test infrastructure delivered in Phase 2.5.**
- `pkg/observability/correlation` carries the correlation Fields (trace_id, span_id, session_id, task_id, tenant_id, request_id, operation_id, agent_name, component, runtime_class, pool) on a `context.Context` and across HTTP headers and gRPC metadata. Unit tests cover round-trip via headers, merge semantics, and the §25.4 agent-operability headers.
- `pkg/observability/logging` is the slog handler that auto-attaches the correlation fields to every JSON record and enforces the §16.4 required keys (ts RFC 3339 UTC, level, msg, component). Tests cover required-key emission, attribute projection, level gating, and `With()` preservation.
- `pkg/observability/tracing` wraps `go.opentelemetry.io/otel/trace` with the §16.3 span-name catalog (`session.create`, `delegation.spawn_child`, etc.) and the §16.3 error taxonomy (`TRANSIENT`, `PERMANENT`, `POLICY`, `UPSTREAM`). Tests cover attribute projection, error categorisation, and catalog hygiene.
- `pkg/observability/metrics` is the typed Counter/Gauge/Histogram constructor with the §16.1.1 label-hygiene validator. The validator rejects metric names without the `lenny_` prefix and rejects any of the forbidden high-cardinality labels (`session_id`, `operation_id`, `root_session_id`, `credential_id`, `user_id`, `lease_id`, `request_id`).
- `pkg/alerting/rules` is the typed `Rule` struct plus a PromQL validator (parsed via `prometheus/prometheus/promql/parser`) and a representative catalog (`WarmPoolExhausted`, `PostgresReplicationLagHigh`, `CredentialPoolLow`, `WarmPoolLow`, `CertExpiryImminent`). Tests cover validation, catalog hygiene, and the critical-severity-requires-runbook rule.
- `tests/testinfra/mocks/otelcollector` is the in-process tracer-provider helper. It returns spans recorded synchronously so unit and component tests can assert what was emitted.
- `tests/component/observability/integration_test.go` wires the correlation context, the slog handler, and the tracer wrapper together against the in-process collector and asserts that span attributes and log fields share the same correlation values.

**Test infrastructure deferred to later phases.**
- "Every component emits the documented log fields and trace spans" is deferred to the phases that ship those components. The gateway, controllers, runtime adapter, token service, and `lenny-ops` do not exist yet; their per-component log-and-span assertions land alongside each binary.
- The full §16.1 metrics catalog is deferred. Phase 2.5 ships the registration pattern (label validator plus typed constructors); each metric is registered as the feature that emits it lands.
- The full §16.5 alert catalog is deferred. Phase 2.5 ships the `Rule` type plus a representative subset; each alert is added as the underlying metric and feature ship together.
- The OTLP-over-gRPC receiver harness is deferred to the phase that ships the first OTLP-emitting binary (Phase 4 or later). The in-process collector in `tests/testinfra/mocks/otelcollector` satisfies the Phase 2.5 obligation for tests that exercise the tracer wrapper directly.
- `pkg/recommendations/rules` is deferred. Spec §16 does not define a recommendations package; the surface is implied by §10.7 (experiment primitives) and lands with that phase.

**Test group gating Phase 2.5 → Phase 2.8.**
- `phase-2.5-gate`: static, unit, and the observability component subset pass. Every observability primitive validates against the spec contracts above.

### 13.5 Phase 2.8 — `streaming-echo` runtime

**Test infrastructure delivered in Phase 2.8.**
- `cmd/runtimes/streaming-echo/` is the Full-level reference runtime. It inherits the Basic stdin/stdout protocol from `cmd/runtimes/echo` and adds a CH-RUNTIMEOPS client over a Unix socket (abstract on Linux, file-based on macOS). The runtime handles `lifecycle_capabilities` / `lifecycle_support`, `checkpoint_request` / `checkpoint_ready`, `interrupt_request` / `interrupt_acknowledged`, `credentials_rotated`, `deadline_signal`, and `draining`.
- `schemas/runtime-ops-events.schema.json` is the JSON Schema for the CH-RUNTIMEOPS envelope. Example fixtures live under `schemas/examples/runtime-ops.*.json` and are validated by `tests/static/build/schemas_test.go::TestRuntimeOpsEventExamplesValidate`, whose fixture list `tests/static/build/schemas_test.go::TestRuntimeOpsEventExamplesBijection` holds to the set committed under `schemas/examples`.
- `cmd/lenny-compliance --level full` adds the Full-level conformance battery (lifecycle handshake, checkpoint quiesce/resume, interrupt acknowledgement, credentials_rotated, deadline_signal). The harness opens a Unix-socket lifecycle server, writes a manifest pointing the runtime at it, and asserts each event round-trip.
- `streaming-echo` passes both `lenny-compliance --level basic` (7/7) and `lenny-compliance --level full` (12/12).

**Test infrastructure deferred to later phases.**
- The integration `streaming_reconnect` suite is deferred to the phase that ships the gateway. The runtime can be checkpointed and restarted, but the reconnect flow runs through the gateway's stream proxy.
- The Phase 2 checkpoint-duration baseline re-validation with cooperative quiescence overhead is deferred to Phase 8 (checkpoint/resume). The CH-RUNTIMEOPS handshake in Phase 2.8 demonstrates the quiescence protocol; the duration baseline requires the gateway's checkpoint manager.

### 13.6 Phase 3 — Pool scaling, delegation policy, runtime upgrade, mTLS

**Spec/18 components.** PoolScalingController. DelegationPolicy resource. RuntimeUpgrade state machine. mTLS PKI via cert-manager.

**Test infrastructure delivered in Phase 3.**
- `pkg/controller/poolscaling/strategy` ships the `PoolScalingStrategy` interface and the `DefaultStrategy` implementing the §4.6.2 formula (standard, mode-adjusted per §5.2, variant pool, adjusted base pool) plus the cold-start bootstrap fallback. Tests cover every worked-example variant and the `Σ variant_weights ≥ 1` rejection path.
- `pkg/runtime/upgrade/state` ships the §10.5 `RuntimeUpgrade` state machine (`Pending → Expanding → Draining → Contracting → Complete`, with `Paused` as a side-state captured per `Record`). The `Record` type enforces pause-and-resume invariants and rejects pausing a `Complete` record.
- `pkg/mtls/spiffe` parses both SPIFFE URI shapes from §10.3 (`spiffe://<trust-domain>/agent/{pool}/{pod-name}`, `spiffe://<trust-domain>/interceptor/{namespace}/{pod-name}`), enforces the no-userinfo / no-query / no-fragment constraints, and ships `ValidateAgent` and `ValidateInterceptor` for the NET-060 and NET-063 inbound-handshake checks.
- `pkg/mtls/denylist` ships the in-memory, TTL-evicting certificate deny list from §10.3 (certificate revocation). The implementation is goroutine-safe and exposes opportunistic eviction on read plus an explicit `Sweep`.

**Test infrastructure deferred to later phases.**
- `tests/testinfra/kind/cluster.go` (Kind cluster harness with cert-manager) is deferred. Bringing it up requires Docker, kind, cert-manager CRDs, and a controller image — none of which exist on this branch.
- `tests/component/controllers/poolscaling_test.go` against `envtest` is deferred. It requires the `envtest` binary plus the PoolScalingController binary; the strategy package above is the unit-testable substrate that test will drive.
- `tests/e2e_kind/pool_upgrade_test.go` exercises the runtime-upgrade state machine end-to-end against real CRDs and pods. It is deferred until the WarmPoolController and PoolScalingController binaries exist alongside the Kind harness.
- `tests/e2e_kind/mtls_enforcement_test.go` and `tests/security/mtls/` are deferred. The SPIFFE validation and deny-list units above are the substrate; the e2e tests need the gateway binary, cert-manager wiring, and a Kind cluster.
- The Redis pub/sub fan-out that propagates deny-list entries across gateway replicas is deferred to the phase that ships the gateway. The single-replica primitive is in place.

**Test group gating Phase 3 → Phase 3.5.**
- `phase-3-gate`: static and unit tiers pass over the new packages. The e2e Kind smoke and the mTLS enforcement test land alongside the K8s-integration phase.

### 13.7 Phase 3.5 — Admission policies + `lenny-ops` first deploy

**Spec/18 components.** Default-deny NetworkPolicy. gVisor RuntimeClass validation. Admission webhooks (`lenny-label-immutability`, `lenny-podclaim-guard`, `lenny-pool-config-validator`, `lenny-crd-conversion`, `lenny-ephemeral-container-cred-guard`). PoolScalingController admission-denied integration test. mTLS end-to-end verification. Mandatory `lenny-ops` first deploy.

**Test infrastructure delivered in Phase 3.5.**
- `pkg/admission/podclaim_guard` is the pure-decision logic for the `lenny-podclaim-guard` webhook from §4.6.1 (ADR-007). The guard enforces per-pod claim uniqueness at CREATE only: CREATE rejects when a non-terminal `PodClaim` already exists for the same `AgentPod`. The webhook does not gate PATCH/PUT; the per-pod claim spec is immutable after CREATE and binding-state transitions are `PodClaim.status`-subresource writes serialized by the §4.6.1 `resourceVersion`-precondition mechanism. The CREATE rejection message matches the spec verbatim.
- `pkg/admission/label_immutability` is the pure-decision logic for the `lenny-label-immutability` webhook from §17.2 item 5 / §5.2 NET-003. The three immutable agent-pod labels (`lenny.dev/managed`, `lenny.dev/delivery-mode`, `lenny.dev/egress-profile`) reject any mutation; `lenny.dev/tenant-id` allows `unset → {tenant_id}` only for the gateway ServiceAccount and `{tenant_id} → unassigned` only for the WarmPoolController ServiceAccount.
- `pkg/admission/ownership` encodes the §4.6.3 CRD field-ownership matrix as a Go-callable validator. The matrix covers `PodSet` (with the `status.sdkWarmCircuitBreaker.*` carve-out for the PoolScalingController), `AgentPod`, and `PodClaim`. `Validate(controller, crd, fieldPath)` reports cross-controller writes as `*OwnershipError`.

**Test infrastructure deferred to later phases.**
- The webhook binaries that wrap each decision package with a `k8s.io/api/admission/v1` AdmissionReview HTTP handler are deferred to the K8s-integration phase. The handlers are thin shims over the decision packages above; they need the controller-runtime stack and a cert-manager-issued serving certificate.
- `tests/e2e_kind/admission_inventory_test.go`, `admission_policy_test.go`, `sandbox_claim_test.go` (ADR-007 concurrent-claim chaos test), `label_immutability_test.go`, and `lenny_ops_first_deploy_test.go` are deferred. They need Kind, cert-manager, the webhook binaries, and the rendered Helm chart.
- `tests/chaos/admission_webhook_outage_test.go` (`failurePolicy: Fail` chaos) is deferred to the same phase.
- The `lenny-pool-config-validator` webhook is also deferred — its semantic rule set (the §10.1 tiered-cap vs `terminationGracePeriodSeconds` budget and the `checkpointBarrierAckTimeoutSeconds` floor) depends on §10.1 details that are out of scope for Phase 3.5.
- `lenny-ops` first-deploy and its NetworkPolicies are deferred. The lenny-ops binary does not exist yet; the §25.4 correlation primitive shipped in Phase 2.5 (`pkg/observability/correlation`) is the substrate it will use.

**Test group gating Phase 3.5 → Phase 4.**
- `phase-3.5-gate`: static and unit tiers pass over the new admission-decision packages. The e2e-Kind admission and chaos suites land alongside the K8s-integration phase.

### 13.8 Phase 4 — Session manager + REST

**Test infrastructure delivered in Phase 4.**
- `pkg/api/v1/session` ships the externally-visible Session API surface from §15.1: the twelve-state `State` enum, `IsTerminal`, the §7.1 `FailureClass` enum, and the §15.1 state-mutating endpoint precondition table as a Go-callable `Validate` function. The validator returns `*PreconditionError` whose `Code()` and `ErrorCode()` match the spec's HTTP 409 INVALID_STATE_TRANSITION envelope, including the `details.allowedStates` slice for the gateway to echo back to clients.
- `pkg/session/sessionstore` defines the §4.2 SessionStore interface (Create, Get, Update, List, Delete) with strict tenant isolation — cross-tenant reads return `ErrNotFound`, never leaking existence.
- `pkg/session/sessionstore/memstore` is the in-memory implementation backing the minimal gateway and every contract test. The Postgres-backed implementation that ships in a later phase swaps in behind the same interface without changing caller code.
- `pkg/gateway/core/session/sessionserver` is the §15.1 REST `http.Handler`: `POST /v1/sessions`, `GET /v1/sessions/{id}`, `GET /v1/sessions`, `DELETE /v1/sessions/{id}`, plus the five state-mutating endpoints (`finalize`, `start`, `interrupt`, `terminate`, `resume`). Every state-mutating call drives `session.Validate` first and emits the §15.1 `INVALID_STATE_TRANSITION` envelope on rejection (HTTP 409 with `details.currentState` and `details.allowedStates`).
- `cmd/lenny-gateway` is the minimal Lenny gateway binary that boots the handler against `memstore`. No OIDC, no Postgres, no Kubernetes — the tenant is taken from the dev `X-Lenny-Tenant-ID` header (defaulting to `default` per §10.2 single-tenant mode). Provides a concrete handler for the contract-tier and integration-tier harnesses to exercise before the production gateway ships.
- `tests/contract/rest_sessions/` ships the §15.1 contract tests: happy-path lifecycle (created → finalize → start → interrupt → terminate), each state-transition rejection from the §15.1 precondition table, cross-tenant 404 existence-hiding, `INVALID_STATE_TRANSITION` envelope shape, and the `?state=` listing filter. Tests drive the handler via `httptest` so they run unchanged when the production store backend lands.

**Test infrastructure deferred to later phases.**
- `tests/integration/session_lifecycle_test.go` (`create → upload → attach → complete` against the compose stack with real Postgres + MinIO) is deferred. It needs the workspace materialization, the upload handler, and the gateway-to-pod attach path; the contract tests above cover the state-machine surface against the in-memory backend.
- The integration profile (`docker compose --profile default up` bringing up gateway, controller-sim, stores) is deferred to the K8s-integration phase. The fixtures it composes do not exist yet.
- `tests/component/gateway_subsystems/session_orchestrator_test.go` (orchestrator-in-isolation against an envtest API server with the pod-claim path wired in) is deferred. The minimal gateway's transitions short-circuit pod claim; the real orchestrator binary that ships in a later phase drives the WarmPoolController and asserts the resulting `AgentPod` state.
- The OpenAPI document served at `GET /openapi.yaml` is deferred. The minimal gateway has no `/openapi.yaml` route; the production gateway will surface it.
- The upload pipeline, the derive / replay flows, message injection, the elicitation / tool-approval endpoints, and the §11.6 admission controller wiring are deferred to their respective phases.

### 13.9 Phase 4.5 — Admin API foundation + authentication + bootstrap

**Spec/18 components.** Admin API for runtimes/pools/connectors/policies/tenants/users. Bootstrap seed (`lenny-ctl bootstrap`). OIDC/OAuth 2.1 JWT validation. `tenant_id` claim propagation. `UserStateStore` integration. `noEnvironmentPolicy` default (`deny-all`) validation.

**Test infrastructure delivered in Phase 4.5.**
- `pkg/auth` ships the §10.2 primitives that do not depend on a live OIDC provider or KMS: the `TokenType` enum (`user_bearer`, `session_capability`, `a2a_delegation`, `service_token`), the `Role` enum (`platform-admin`, `tenant-admin`, `tenant-viewer`, `billing-viewer`, `user`), `ValidateTenantID` for the `^[a-zA-Z0-9_-]{1,128}$` format constraint, and `ExtractTenant` for the §10.2 single-tenant / multi-tenant claim-extraction state machine. The function returns the spec-mandated rejection categories (`ErrTenantClaimMissing` → 401, `*TenantIDFormatError` → 401, `ErrTenantNotFound` → 403) so the gateway HTTP handler can map them to the §10.2 error codes.

**Test infrastructure deferred to later phases.**
- `tests/component/gateway_subsystems/admin_plane_test.go` (every admin endpoint against real stores) is deferred. The admin endpoints do not exist yet.
- `tests/component/auth/` (JWT signature validation, signing-key rotation, KMS / HMAC backends) is deferred. The pure primitive in `pkg/auth` is the substrate; the `JWTSigner` interface and its KMS implementation land with the gateway binary.
- `tests/integration/admin_bootstrap_test.go` (`lenny-ctl bootstrap --from-values` idempotency) is deferred. `lenny-ctl` does not yet implement the bootstrap subcommand.
- `tests/e2e_kind/bootstrap_first_install_test.go` is deferred to the K8s-integration phase.
- `tests/testinfra/mocks/oidc/` (a mock OIDC provider that mints tokens for the role matrix above) is deferred. The pure-Go primitives in `pkg/auth` can be exercised without it; the mock provider is needed only by the component-tier and integration-tier suites.

### 13.10 Phase 5 — ExternalAdapterRegistry + MCP/Completions/Open Responses + REST/MCP contract tests

**Test infrastructure to land.**
- `tests/contract/rest_mcp/` covers every overlapping operation per §12.3.1.
- `tests/contract/rest_openai_chat/` and `tests/contract/rest_openai_responses/` cover the documented fidelity matrices.
- `tests/component/translators/openai_translator_test.go` and `anthropic_translator_test.go` exercise the native translators.
- `tests/integration/mcp_runtime_endpoints_test.go` exercises `type: mcp` runtime endpoints.

### 13.11 Phase 5.4 — etcd encryption at rest

**Test infrastructure to land.**
- `tests/e2e_kind/etcd_encryption_test.go` writes a Kubernetes Secret, queries `etcdctl get` on the raw key, asserts ciphertext.
- The chart's `etcdEncryption.enabled: true` default is asserted in the chart-template unit tests.

**Hard prerequisite for Phase 5.5.** Without this test passing, Phase 5.5 must not proceed.

### 13.12 Phase 5.5 — Basic credential leasing + Token Service

**Test infrastructure delivered in Phase 5.5.**
- `pkg/credential` ships the §4.9 closed enums (`Provider`, `AssignmentStrategy`, `LeaseSource`, `RotationTrigger`) plus the rotation-trigger semantics: `IsFaultTriggered`, `IsCeilingApplicable` (the §4.7 300-second in-flight gate rule — only `proactive_renewal` escapes), and `CountsAgainstRotationBudget` (the §4.9 proactive-renewal exclusion from `maxRotationsPerSession`). `PoolConfig.Validate` rejects malformed admin-path `CredentialPool` definitions before the K8s/Postgres write.

**Test infrastructure deferred to later phases.**
- `tests/component/stores/token_store_test.go` (real Postgres + KMS stub) is deferred. It needs the Token Service binary and the schema migration to land.
- `tests/component/gateway_subsystems/token_service_test.go` (AssignCredentials, RevokeCredentials, multi-replica leader election, K8s Secrets backend) is deferred to the K8s-integration phase that ships the Token Service.
- `tests/integration/credential_lifecycle_test.go` (end-to-end credential lifecycle against the compose stack) is deferred to the same phase.
- The `CredentialRenewalWorker` proactive-renewal loop, the materializedConfig schemas per provider, the §4.9.1 KMS-key-rotation procedure, and the SIEM-streaming audit-event pipeline all need the gateway binary and the Token Service to land first.

### 13.13 Phase 5.6 — Targeted security design review (credential)

**Test infrastructure to land.**
- A documented checklist in `tests/security/reviews/credential-review.md`. The review itself is a human activity; the infrastructure records findings and links them to commits.

### 13.14 Phase 5.75 — Minimum viable policy enforcement

**Spec/18 components.** `AuthEvaluator` and `QuotaEvaluator` interceptors active.

**Test infrastructure delivered in Phase 5.75.**
- `pkg/quota` ships the §11.2 quota arithmetic primitives that the `QuotaEvaluator` interceptor wraps with Redis I/O: the `ResetPeriod` enum, the soft-warning (80%) and hard-limit (100%) threshold tests, the global→tenant→user `Hierarchy` validator and `HierarchicalCheck` resolver, the §11.2 `FailOpenCeiling` formula (`min(tenant_limit / replicas, per_replica_hard_cap)`), the `PerUserFailOpenCeiling` companion, the `MaxOvershoot` formula, and the `ReconcileMax` MAX-rule for Redis-recovery counter reconciliation.

**Test infrastructure deferred to later phases.**
- `tests/integration/policy_gate_test.go` (unauthenticated session-creation denial, per-tenant `maxConcurrentSessions` enforcement, token-budget rejection) is deferred. It needs the gateway, the `AuthEvaluator` and `QuotaEvaluator` interceptors, and Redis wired in.
- `tests/chaos/redis_down_during_policy_check.go` (fail-open / fail-closed behaviour under Redis outage) is deferred. The arithmetic primitives are in place; the chaos test needs the gateway and a Redis instance the chaos harness can disable.
- The `storage_quota_reserve.lua` Redis Lua script, the per-replica fail-open accounting goroutine, the cumulative fail-open timer (`quotaFailOpenCumulativeMaxSeconds`), and the §11.2.1 billing event emitter are all deferred to the K8s-integration phase.

**Hard prerequisite for Phase 6 real-credential testing.**

### 13.15 Phase 5.8 — LLM Proxy + `lenny-direct-mode-isolation` admission webhook

**Test infrastructure to land.**
- `tests/component/gateway_subsystems/llm_proxy_test.go` validates lease-token validation, native translator for `anthropic_direct`, SSE relay, circuit breaker.
- `tests/component/translators/` pins the `anthropic_direct` and `openai_direct` request/response wire shapes against the canonical fixture corpus under `tests/testdata/`.
- `tests/e2e_kind/llm_proxy_proxy_mode_test.go` exercises proxy-mode end-to-end with `streaming-echo`.
- `tests/e2e_kind/admission_direct_mode_isolation_test.go` validates the new webhook.

### 13.16 Phase 6 — Interactive sessions + SDKs

**Test infrastructure to land.**
- `tests/integration/streaming_reconnect_test.go` covers reconnect with cursor under controlled disconnects.
- The full language-SDK test surface comes online per §14.13. Phase 6 ships the Go and TypeScript client SDKs (per spec/15.6); Python ships with Phase 6 or 6.5 depending on release packaging. Runtime-author SDKs (Go, Python, TypeScript) ship alongside the runtime scaffolder (Phase 2 onward, with full coverage by Phase 12b).

### 13.17 Phase 6.5 — Incremental load test (streaming)

**Test infrastructure to land.**
- `tests/load_kind/scenarios/streaming_reconnect.go` operational.
- Phase 6.5 baseline JSON committed.

### 13.18 Phase 7 — Policy engine (quotas, budgets, audit hooks)

**Test infrastructure delivered in Phase 7.**
- `pkg/circuitbreaker` ships the §11.6 operator-managed circuit-breaker admission logic. The `State` enum (open, closed), `LimitTier` enum (runtime, pool, connector, operation_type), `OperationType` enum (uploads, delegation_depth, session_creation, message_injection), and per-tier `Scope` validator capture every shape the §11.6 admin POST /open body can take. The `Match` function implements the §11.6 AdmissionController evaluation rule: a breaker keys exclusively on its (`LimitTier`, `Scope`) pair, never on its `{name}`. `FirstMatch` picks the first open match in cache order; `ScopeMatches` enforces the §11.6 immutable-scope invariant when an operator reopens a previously-existing breaker.
- `pkg/idempotency` ships the §11.5 idempotency primitives: 128-character `MaxKeyLength` cap, 24-hour `TTL` constant, tenant-scoped `Key` shape with `Validate` returning `*KeyTooLongError` on length overflow, `HashBody` returning a stable 64-character SHA-256 hex digest, and `DetectReuse` returning the canonical action (`store_new` | `replay` | `reject`) with `*ReuseError` carrying the §11.5 `IDEMPOTENCY_KEY_REUSED` 422 envelope.

**Test infrastructure deferred to later phases.**
- `tests/integration/quota_enforcement_test.go` and `quota_recovery_test.go` are deferred. The Phase 5.75 `pkg/quota` arithmetic is the substrate; integration tests need the gateway, Redis, and the storage_quota_reserve.lua script.
- `tests/integration/policy_audit_test.go` is deferred to the K8s-integration phase that ships the gateway's policy interceptors and the §11.7 audit-log writer.
- The §11.6 Redis-backed cache with pub/sub propagation, the admin API handlers, the 5-second cache-stale fallback path, and the §11.6 sampling-under-breaker-storms audit emitter are deferred to the K8s-integration phase.

### 13.19 Phase 8 — Checkpoint/resume + drain-readiness webhook

**Test infrastructure delivered in Phase 8.**
- `pkg/checkpoint` ships the §4.4 checkpoint primitives: the `Level` enum (basic, standard, full, embedded) with the `ConsistencyForLevel` mapping (basic/standard → best-effort; full/embedded → consistent), the `Trigger` enum (periodic, pre_scale_down, eviction) with `IsEviction` and `RetryBudgetFor` returning the §4.4 per-trigger budget (200ms/5s/5s for non-eviction; 500ms/5s/30s for eviction), the `Outcome` enum (success, failed, aborted, partial), the `ResumeMode` enum (full, partial_workspace, conversation_only, coordinator_handoff) with `WorkspaceLost` mapping, the `CheckpointTimeout` 60-second constant, the `WorkspaceSizePreCheck` implementing the §4.4 "Hard workspace size limit" pre-check, and the `FreshnessCheck` implementing the §4.4 "Checkpoint freshness SLO" with the §16.5 `CheckpointStale` alert condition.

**Test infrastructure deferred to later phases.**
- `tests/integration/checkpoint_resume_test.go` (eviction → checkpoint → resume on a new pod) is deferred. It needs the gateway, the adapter, MinIO, and the compose stack.
- `tests/e2e_kind/drain_readiness_webhook_test.go` is deferred. The `lenny-drain-readiness` admission-decision logic that the webhook calls into is also deferred (Phase 3.5 covered the three webhooks whose decision logic was clearly bounded; drain-readiness depends on a MinIO health probe that does not exist yet).
- `tests/chaos/minio_outage_during_checkpoint_test.go` and `tests/chaos/node_drain_during_minio_outage_test.go` (chaos tests) are deferred to the same phase that brings up the MinIO-bearing compose stack.
- The SIGSTOP/SIGCONT embedded-adapter path and the §4.4 eviction-fallback Postgres minimal-state record are deferred to the K8s-integration phase. The pure primitives are in place.

### 13.20 Phase 9 — Delegation + `delegation-echo`

**Test infrastructure delivered in Phase 9.**
- `pkg/delegation/cycle` ships the §8.2 cycle-detection decision matrix: the `Mode` enum (`enforce`, `warn`, `permissive`), the `Layer` enum (`platform`, `runtime`, `policy`), the `Identity` (runtime, pool) tuple with pool-differentiated equality, the `Lineage` chain with `Contains`/`Depth`, and the `Decide` function implementing the three-layer AND gate. Decisions carry `BlockedBy` plus the full `WouldHaveBlockedLayers` set for the §16 metric and audit emission. `ToError` produces the `*Rejection` typed error the gateway returns as `DELEGATION_CYCLE_DETECTED`.
- `pkg/delegation/lease` ships the §8.2 `LeaseSlice` arithmetic (`ValidateChildSlice` rejecting any axis that exceeds the parent's remaining budget) and the §8.2.bis maxDepth precedence chain (`ResolveMaxDepth` applies the explicit → preset → runtime → policy → Helm fallback order; `EnforcePolicyCeiling` caps the resolved value at the policy ceiling; `CheckDepth` enforces the next-hop bound).

**Test infrastructure deferred to later phases.**
- `cmd/runtimes/delegation-echo/` (Standard-level reference runtime that exercises `lenny/delegate_task` through the platform MCP server) is deferred. The Standard-level conformance battery in `cmd/lenny-compliance` is also deferred to the same phase; the cycle and lease packages above are the pure substrate.
- `tests/integration/delegation_test.go` is deferred to the K8s-integration phase that ships the gateway's `lenny/delegate_task` handler and the Redis-backed delegation budget counters (`budget_reserve.lua`, `budget_return.lua`).
- `tests/load_kind/scenarios/delegation_fanout.go` (Phase 9.5 incremental load test) is deferred to the gateway-bearing phase.
- `tests/security/reviews/delegation-review.md` (the §9.1 security review) is a human activity, recorded by the documentation-only deliverable in Phase 17a.

### 13.21 Phase 9.5 — Incremental load test (delegation)

**Test infrastructure to land.**
- `tests/load_kind/scenarios/delegation_fanout.go` operational.
- Phase 9.5 baseline JSON committed.

### 13.22 Phase 10 — MCP fabric (virtual child interfaces, elicitation chain)

**Test infrastructure delivered in Phase 10.**
- `pkg/elicitation` ships the §9.2 elicitation primitives: the `EnforcementMode` enum (off < detect-only < enforce) with the strict ordering and `ResolveEffective` platform-floor clamp (the stricter of platform floor and tenant stored mode wins); the `DepthPolicy` enum (allow_all, suppress_at_depth, block_all) with `ShouldSuppress` honouring the §9.2 connector-exempt rule; the `InitiatorType` enum (connector, agent); the canonicalised SHA-256 `Content.Digest` and `VerifyContent` implementing the §9.2 gateway-origin-binding tamper detector (alphabetical key ordering inside JSON objects so semantically-equal `{message, schema}` pairs produce identical digests); `Provenance.Validate` enforcing the §9.2 metadata shape (`origin_pod` required, connector initiators require `connector_id`, depth ≥ 0).

**Test infrastructure deferred to later phases.**
- `tests/integration/mcp_elicitation_chain_test.go` (the hop-by-hop forward chain end-to-end) is deferred to the K8s-integration phase that ships the gateway's virtual MCP server.
- `tests/integration/mcp_provenance_test.go` (URL-mode elicitation allowlist, depth-based suppression integration) is deferred to the same phase.
- `tests/component/mcp/integrity_test.go` (the integration of canonicalization with the audit pipeline and the §16.1 counter emission) is deferred.
- The `respond_to_elicitation` authorization triple `(session_id, user_id, elicitation_id)` and the `maxElicitationWait` timer live in the gateway binary that ships in a later phase.

### 13.23 Phase 11 — Advanced credentials + multi-provider translators + revocation

**Test infrastructure to land.**
- `tests/component/translators/bedrock_translator_test.go`, `vertex_translator_test.go`, `azure_translator_test.go`.
- `tests/integration/credential_rotation_test.go`, `credential_revocation_test.go`.
- `tests/testinfra/mocks/llm-provider/` extended to handle all four upstreams.

### 13.24 Phase 11.5 — Incremental load test (credential lifecycle)

**Test infrastructure to land.**
- `tests/load_kind/scenarios/credential_rotation_under_load.go` operational.
- Phase 11.5 baseline JSON committed.

### 13.25 Phase 12a — Token Service hardening (KMS envelope + OAuth)

**Test infrastructure delivered in Phase 12a.**
- `pkg/tokenexchange` ships the §13.3 RFC 8693 invariants as a pure `Validate` function: scope narrowing (`issued.scope ⊆ subject.scope`), tenant-scope match (`issued.tenant_id == subject.tenant_id == caller.tenant_id`), caller-type cannot-elevate (`agent < service < human`), audience cannot broaden, `typ` rules (only `actor_token`-bearing child minting produces `typ: a2a_delegation`; rotation preserves `typ`; mutation rejected), `delegation_depth = parent + 1` for child minting, `exp = min(requested, subject.exp, actor.exp, perDialectCap)` with the §13.3 ±1s skew and the RFC 7519 whole-second truncation. Every rejection path produces a typed `*ExchangeError` with the canonical RFC 8693 `Code` (`invalid_request`, `invalid_grant`, `invalid_scope`) and the §13.3 sub-reason.

**Test infrastructure deferred to later phases.**
- `tests/component/stores/token_store_kms_test.go` (KMS envelope encryption + the §13.3 write-before-issue Postgres transaction) is deferred to the K8s-integration phase that ships the Token Service binary.
- `tests/integration/oauth_connector_test.go` (the full OAuth flow including PKCE, state, and storage) is deferred to the same phase.
- The Redis EventBus `token.revoked` cluster-wide propagation and the §16.5 `TokenRevocationPropagationLag` alert are deferred.

### 13.26 Phase 12b — `type: mcp` runtime support

**Test infrastructure to land.**
- `tests/integration/mcp_runtime_lifecycle_test.go`.
- A reference `type: mcp` runtime under `cmd/runtimes/mcp-reference/` (or via one of the bundled connectors).

### 13.27 Phase 12c — `sessionPolicy` presets and service mode

**Test infrastructure to land.**
- `tests/integration/session_recycle_test.go`, `session_concurrency_test.go`, and `service_mode_test.go`.
- `tests/e2e_kind/execution_modes_test.go` confirms admission webhooks and pod-level isolation hold.

### 13.28 Phase 13 — Full observability + audit + `lenny-backup` + compliance webhooks

**Test infrastructure delivered in Phase 13.**
- `pkg/audit` ships the §11.7 audit-log enums: `ChainIntegrity` (verified, broken, unchecked, rechained_post_outage, gap_suspected, redacted_gdpr) with `IsAlarming` mapping to the §16.5 `AuditChainGap` alert; `ComplianceProfile` (none, soc2, fedramp, hipaa) with `RequiresSIEM` mapping; `RetentionPreset` (soc2, fedramp-high, hipaa, nis2-dora, custom) with `PresetDays`, `PresetWindow`, `CompatibleProfiles`, and `ValidatePairing`; `OCSFTranslationState` (pending, retry_pending, succeeded, dead_lettered) with `IsTerminal` mapping.

**Test infrastructure deferred to later phases.**
- `tests/component/stores/event_store_test.go` (extended for hash-chain verifier, OCSF translator, EventBus publish state, retranscribe worker) is deferred. It needs the gateway's EventStore writer and the OCSF translator binary.
- `tests/integration/audit_pipeline_test.go` (end-to-end including the SIEM mock) is deferred. It needs the gateway, Postgres, and the §11.7 per-tenant advisory lock implementation.
- `tests/e2e_kind/admission_data_residency_test.go` and `tests/e2e_kind/admission_t4_node_isolation_test.go` are deferred to the K8s-integration phase that ships the corresponding admission webhooks.
- `tests/e2e_kind/backup_restore_test.go` (§25.11 API end-to-end against Postgres and MinIO) is deferred to the K8s-integration phase that ships `lenny-backup`.

### 13.29 Phase 13.5 — Pre-hardening full-system load baseline

**Test infrastructure to land.**
- load_cloud scenarios fully operational.
- Phase 13.5 baseline JSON committed.
- The Lenny-specific Postgres write-pattern benchmark is implemented and `postgres.writeCeilingIops` is calibrated.
- The `PostgresWriteBurstIops` alert threshold is calibrated.

### 13.30 Phase 14 — Comprehensive security hardening

**Test infrastructure delivered in Phase 14.**
- `pkg/podsecurity` ships the §13.1 pod-spec validator: rejects every host-sharing flag (`shareProcessNamespace`, `hostPID`, `hostNetwork`, `hostIPC` → `POD_SPEC_HOST_SHARING_FORBIDDEN`), requires pod-level `fsGroup = lenny-cred-readers GID` (`POD_SPEC_CRED_FSGROUP_MISSING`) and `runAsNonRoot = true`, and enforces per-container `allowPrivilegeEscalation = false`, `privileged = false`, `readOnlyRootFilesystem = true`, `capabilities.drop = [ALL]`, and `capabilities.add = []`. `PodSecurityError.HasViolation` lets callers assert which §13.1 rejection code fired.

**Test infrastructure deferred to later phases.**
- The Kubernetes admission webhook that wraps `pkg/podsecurity.ValidateAgentPod` is deferred to the K8s-integration phase that ships the webhook server + cert-manager-issued serving certificate.
- The `lenny-preflight` startup hard-fail is deferred to the same phase; it imports this package and stops the install when any Lenny-managed Deployment / DaemonSet / Job pod template fails the validator.
- `tests/security/image_signing_test.go` (cosign verification at admission) is deferred; the §13.1 validator above is the orthogonal posture control.
- `tests/security/network_policy/` (CIDR drift, default-deny, gateway-egress allowlist enforcement) is deferred to the K8s-integration phase.
- seccomp profile assertions and the external pen-test driver under `tests/security/pentest/` are deferred to the same phase.

### 13.31 Phase 14.5 — Post-hardening SLO re-validation

**Test infrastructure to land.**
- Re-run of every Phase 13.5 scenario with full security hardening.
- Delta documentation in `tests/load_kind/baselines/`.

### 13.32 Phase 15 — Environment resource + RBAC + cross-environment delegation

**Test infrastructure delivered in Phase 15.**
- `pkg/environment` ships the §10.6 Environment primitives: the `Role` enum (viewer, creator, operator, admin) with `AtLeast` enforcing the escalation order; the K8s-style `Selector` evaluator with `MatchLabels`, `MatchExpressions` (operators `In`, `NotIn`, `Exists`, `DoesNotExist`), the §10.6 `Types` filter, and the `Include`/`Exclude` overrides (exclude beats include for deterministic deny precedence); `Requirement.Validate` rejects malformed operators and value lists; `Filter` returns the admitted subset for the transparent-filtering path.

**Test infrastructure deferred to later phases.**
- `tests/integration/environment_resource_test.go` (full admin API surface for creating, listing, updating, deleting environments) is deferred to the K8s-integration phase that ships the admin API.
- `tests/e2e_kind/cross_environment_delegation_test.go` (`crossEnvironmentDelegation: true` flow) is deferred. The selector primitives above are the substrate; the delegation policy resolver and the explicit-environment endpoint dispatcher land with the gateway.
- `tests/security/rbac/environment_rbac_test.go` (OIDC-group resolution against the §10.6 `members` list) is deferred to the same phase.
- The transparent-filtering middleware that wraps `Selector.Filter` and joins authorized runtimes across the user's environments is deferred to the gateway phase.

### 13.33 Phase 16 — Experiments + PoolScalingController integration

**Test infrastructure delivered in Phase 16.**
- `pkg/experiment` ships the §10.7 experiment primitives: `Status` (active, paused, concluded) with `IsRoutable`, `TargetingMode` (percentage, external), `Sticky` (user, session, none), `Propagation` (inherit, control, independent). `Definition.Validate` enforces the admin-API admission rules — every variant id is unique, none equals the reserved `ControlVariantID`, each weight is in `(0, 1)`, and `Σ weights < 1` so a control group always exists. `AssignVariant` implements the §10.7 HMAC-SHA256 percentage-mode bucketing with the §10.7 anonymous-session rule (empty key → control). Tests cover determinism, the ±2% weight distribution over 10k trials, definition-order sensitivity, and experiment-id independence.

**Test infrastructure deferred to later phases.**
- `tests/integration/experiment_routing_test.go` is deferred. It needs the gateway, the ExperimentRouter interceptor wiring, and the PoolScalingController's variant-pool `minWarm` coupling.
- `tests/load_kind/scenarios/experiment_active_under_load.go` is deferred to the K8s-integration phase that ships the gateway and the load harness.
- The OpenFeature / OFREP external-targeting integration, the §10.7 PSC variant-pool sizing path, and the §10.7 admin API surface (`POST /v1/admin/experiments`, etc.) are deferred to the same phase.

### 13.34 Phase 16.5 — Experiment load test SLO re-validation

**Test infrastructure to land.**
- Phase 16.5 baseline JSON committed.

### 13.35 Phase 17a — Documentation + governance + community launch

**Test infrastructure to land.**
- The docs tier fully exercised: every doc page builds, every link resolves, the playground and `lenny up` quick-starts run end-to-end as advertised.
- `time-to-hello-world` benchmark under `tests/load_kind/scenarios/tthw.go` confirms the < 5-minute target.

### 13.36 Phase 17b — Memory, semantic caching, eval hooks

**Test infrastructure to land.**
- `tests/component/stores/memory_store_test.go` extended for custom backends and the preflight contract.
- `tests/component/stores/semantic_cache_test.go`.
- `tests/integration/eval_hooks_test.go`.

---

## 14. Domain-specific test suites

This section enumerates the suites that cut across multiple tiers and that the table above touches on only briefly.

### 14.1 RLS and tenant isolation

The single most important security suite. Every store, every query path, every API surface, every adapter is validated for cross-tenant isolation. The component-tier RLS suite is the foundation; the security tier cross-store suite is the adversarial overlay.

Key tests:
- Every query through PgBouncer is preceded by `SET LOCAL app.current_tenant`. Queries without it raise via the `lenny_tenant_guard` trigger.
- Transaction-mode pooling does not leak `app.current_tenant` across connection reuse.
- The cloud-managed-pooler fallback (sentinel value `__unset__`) is exercised.
- The schema linter flags every tenant-scoped table missing `tenant_id` as a leading index column.
- The query linter flags every cross-tenant JOIN missing the `a.tenant_id = b.tenant_id` clause.
- Platform-admin cross-tenant paths (`app.current_tenant = '__all__'`) emit `cross_tenant_read` audit events on every access.

### 14.2 Workspace plan and source handling

`tests/component/workspace_plan/` and `tests/contract/workspaceplan/` together cover the workspace plan schema. Every source type (`inlineFile`, `uploadFile`, `uploadArchive`, `mkdir`, `gitClone`) has positive and adversarial cases:
- Path traversal (`../../etc/passwd`) is rejected.
- Setuid/setgid bits are rejected on every type.
- Sticky on file is rejected; sticky on directory is allowed.
- Archive bomb: high compression ratio, deeply nested, large file count, exceeding archive limits.
- gitClone with HTTPS-only protocol; SSH and git:// rejected at schema validation.
- gitClone ref resolution: transient failure returns 503 retryable, auth/ref failure returns 422 not-retryable.
- gitClone resolvedCommitSha is gateway-written; client-supplied value rejected.
- Env-var blocklist matches exact names and glob patterns.
- callbackUrl: HTTPS only, DNS pinning, RFC1918 rejection, metadata blocklist.

### 14.3 Credential leasing lifecycle

End-to-end tests across the component tier (TokenStore, CredentialPoolStore, Token Service component), the integration tier (compose integration with `delegation-echo` and `streaming-echo`), and the e2e_kind tier (Kind e2e with real cert-manager and KMS stub).

Coverage:
- `AssignCredentials` writes a per-session lease atomically across all providers in `supportedProviders ∩ providerPools`.
- Lease expires per TTL, RenewBefore triggers refresh.
- Hot rotation via `credentials_rotated`/`credentials_acknowledged`.
- Emergency revocation propagates via Redis pub/sub; active leases terminated within the documented SLO; `streaming-echo` mid-stream sees the revocation.
- Fallback chain activates per `credentialPolicy`; primary cooldown respected.
- User-scoped credentials registered via `POST /v1/credentials`; resolution at session creation; preference logic for `preferredSource: user`.
- Credential never on the agent pod's disk in proxy mode; never in environment variables; not present in `/proc/<pid>/environ` for the agent.

### 14.4 Delegation and the task tree

Coverage spans the unit tier (policy evaluation, budget arithmetic), the integration tier (`delegation-echo` flows), the e2e_kind tier, and the chaos tier.

Notable cases:
- Token budget carving: parent 100K, child 30K, parent remaining 70K. Child cannot grant more than 30K to its own children.
- Isolation monotonicity: parent sandboxed, child standard rejected.
- Scope narrowing: parent's connector set is the upper bound.
- maxDepth and maxTreeSize and maxChildrenTotal and maxParallelChildren enforced and reported with the documented error codes.
- File export: glob within `/workspace/current`; destPrefix relative; archive validation on each entry; size limit; file count limit; PreExportMaterialization interceptor.
- Lease extension: auto mode independent grants; elicitation mode serialized; cool-off persisted across gateway restart; rejection extension-denied flag persisted; in-flight requests check flag within transaction.
- TaskRecord schema versioning: envelope additive-only; concurrent writers at different schema versions; old readers can pass through unknown fields per forward-read rule.
- Self-recursion: `allowSelfRecursion: false` rejects repeating (runtime_name, pool_name). `true` allows one repeat; second rejected by cycle detector.
- Delegation tree recovery: parent loses connection; reconnect restores tree from Postgres.

### 14.5 MCP elicitation chain

Coverage spans the component tier (integrity), the integration tier (chain flow), the e2e_kind tier (provenance display, depth suppression), the security tier (tamper detection).

Notable cases:
- Hop-by-hop chain: External Tool → Gateway connector → Child → Parent → Gateway edge → Client.
- SHA-256 integrity: enforce mode rejects tampering with `ELICITATION_CONTENT_TAMPERED`; detect-only mode delivers tampered version but raises `ElicitationContentIntegrityPermissiveTamper`.
- Platform floor enforcement: `max(platform_floor, tenant_stored_mode)`. Floor change emits clamp event per affected tenant.
- URL-mode elicitation: agent-initiated blocked by default; domainAllowlist required when enabled; connector expected_domain hard boundary; initiator_type field in provenance.
- Depth-based suppression: agent-initiated auto-suppressed at depth ≥ 3 unless allowlisted.
- Timeouts: maxElicitationWait (600s default) separate from maxIdleTime; per-hop forwarding timeout 30s.
- Authorization: `respond_to_elicitation` validates (session_id, user_id, elicitation_id) triple exactly; mismatch returns 404 to avoid existence leak.

### 14.6 Operability surface

Coverage spans the component tier (each `lenny-ops` subsystem), the integration tier (compose-level end-to-end), the e2e_kind tier (Kind with the full chart), security tier (RBAC and SSRF on webhook callbacks).

Notable cases:
- `GET /v1/admin/health` reports healthy/degraded/unhealthy from in-process metrics with fallback when Prometheus is down.
- `GET /v1/admin/recommendations` returns recommendations from sliding-window aggregation.
- `GET /v1/admin/events/buffer` returns events with monotonic cursor; gap detection works; eventKey deduplication across replicas.
- `GET /v1/admin/audit-events` scatter-gathers across shards with per-shard and aggregate timeouts.
- `POST /v1/admin/diagnostics/run?fix=true` applies idempotent auto-remediations.
- `POST /v1/admin/restore/execute` requires both `confirm: true` and `acknowledgeDataLoss: true`.
- Webhook subscriptions validate the callback URL (SSRF mitigations) and sign deliveries with HMAC-SHA256.
- The MCP management server at `/mcp/management` exposes every admin operation as a tool; scope tokens narrow access.

### 14.7 Multi-protocol gateway

Coverage in contract is the canonical layer. Each surface (REST, MCP, OpenAI Completions, OpenAI Responses) is validated for: success-path equivalence, error-code equivalence, pagination semantics, streaming envelope semantics, idempotency-key handling, role-based access.

### 14.8 The 13-phase request interceptor chain

The gateway's interceptor chain is exercised in the component tier (per-interceptor) and the integration tier (composed). Coverage:
- Phase order: PreRoute, PreAuth, PreDelegation, PreUpload, PreExportMaterialization, PreWorkspacePlan, lifecycle pre/post.
- Priority sorting within phase.
- failPolicy: fail vs. warn.
- ExperimentRouter at PreRoute priority 300.
- Interceptor failure propagation.

### 14.9 Pool and warm-pod lifecycle

Coverage in e2e_kind. Includes pod-warm vs. SDK-warm states, DemoteSDK on upload matching `sdkWarmBlockingPaths`, session mode strict one-session-only, task mode workspace scrub, concurrent workspace mode per-slot directories, projected SA token mount audience.

### 14.10 Compliance and erasure

Coverage spans the component tier (every store's DeleteByUser/DeleteByTenant), the integration tier (erasure_job orchestrator running the 19-step sequence in order), and the e2e_kind tier (legal-hold override flow).

Notable cases:
- T3 SLA: erasure completes within 72 hours.
- T4 SLA: erasure completes within 1 hour.
- Legal hold blocks both TTL deletion and rotation deletion.
- Processing-restricted flag set on user during erasure; database trigger prevents clear while active job exists.
- Audit events `gdpr.erasure_*` retained per audit retention.
- MemoryStore startup preflight detects no-op stub backends and refuses to start the gateway.
- Per-job preflight runs before step 8 (MemoryStore deletion).

### 14.11 Data residency and T4 controls

Coverage:
- `lenny-data-residency-validator` admission webhook rejects cross-region writes.
- `lenny-t4-node-isolation` admission webhook rejects T4 pods scheduled to non-dedicated nodes.
- T4 KMS probe (`t4KmsProbeInterval`, default 300s) fires `T4KmsKeyUnusable` alert on stale timestamp.
- T4 artifact writes fail closed with `CLASSIFICATION_CONTROL_VIOLATION` on key unavailability.
- Tenant deletion legal-hold override re-encrypts held evidence under `legal_hold_escrow_kek` and migrates to region-scoped escrow bucket.

### 14.12 Web playground

Coverage spans e2e_kind (full chart with `playground.enabled: true`) and the security tier. Maps to the §spec/27 surface (§spec/27.2 placement, §spec/27.3 authentication, §spec/27.6 lifecycle, §spec/27.7 CSP and asset serving, §spec/27.8 metrics, §spec/27.9 security). spec-map-exceptions.yaml exempts §spec/27 from §22.2 spec coverage as post-v1; this section names the test surface that lands when the feature unblocks.

Notable cases:
- Three auth modes: OIDC, API Key, Dev. Dev mode requires `global.devMode: true` and synthetic principal.
- Bearer token in sessionStorage only (not localStorage).
- Cross-replica revocation propagation P99 ≤ 500ms.
- CSP: `default-src 'self'`, `script-src 'self'`, `frame-ancestors 'none'`.
- HttpOnly cookie on session; Secure; SameSite=Strict.
- Audit events: `playground.bearer_minted`, `playground.bearer_revoked`.
- `lenny_playground_session_revocation_propagation_seconds` histogram captured.

### 14.13 Language SDKs

Lenny publishes two SDK families across three languages (spec/15.6 and spec/15.7):

| Family | Audience | Languages | What it wraps |
|:-------|:---------|:----------|:--------------|
| Client SDK | External applications that talk to a Lenny gateway | Go, Python, TypeScript | REST + MCP + streaming + webhook signature verification |
| Runtime-author SDK | Authors of agent binaries running on Lenny | Go, Python, TypeScript | Adapter binary protocol + MCP platform tools + CH-RUNTIMEOPS |

Both families ship under `sdks/<family>/<language>/`. The harness runs each through its language-native test runner (`go test`, `pytest`, `vitest`) and includes results in the contract verdict and the conformance verdict.

**What gets tested per SDK.**

*Client SDKs* (`sdks/client/{go,python,typescript}/`):

1. Wire-format round-trip. Every documented REST operation in the OpenAPI spec, every documented MCP tool, exercised through the SDK against a live gateway (`compose` profile in CI). Request and response shapes match the published schemas byte-for-byte modulo language-idiomatic field naming.
2. Streaming and reconnect. SSE for REST log streams and message streams; MCP Streamable HTTP for sessions. Disconnect mid-stream and reconnect with `Last-Event-ID`; assert zero gaps and zero duplicates. Idle timeouts produce the documented error.
3. File upload. Multipart upload, tar/tar.gz/zip archive upload via `uploadArchive`, gitClone source materialization. Progress callbacks fire monotonically. Resumable upload (if supported by the language client) survives a connection drop.
4. Webhook signature verification. HMAC-SHA256 against `X-Lenny-Signature` with the `t=<unix>,v1=<hex>` format and the 5-minute replay window. Helper exposed for receiving applications.
5. Authentication. OIDC bearer, service-account token, API key (per the chosen mode). Token refresh before expiry. Multi-tenant context (`tenant_id` claim) honored.
6. Idempotency-key handling. Same key produces the same response; expired key produces a fresh response.
7. Error envelope. `{code, category, message, retryable, docs_url}` parsed into typed errors. Retryable errors retry with exponential backoff and jitter; non-retryable errors do not.
8. Pagination cursors. Every paginated endpoint exercised end-to-end through cursor iteration helpers.
9. MCP client. Tool discovery, `lenny/delegate_task` invocation, `lenny/send_message`, `lenny/request_input`, `lenny/await_children`, elicitation response.
10. Language-native ergonomics. Go: context cancellation propagates; channels for streams. Python: `async/await` and synchronous variants; type hints validated by mypy. TypeScript: full TS types generated from OpenAPI; ESM and CJS builds.
11. Compatibility matrix. Each SDK validated against the two most recent minor gateway versions (forward and backward compatibility within the documented support window per spec/15.5).

*Runtime-author SDKs* (`sdks/runtime/{go,python,typescript}/`):

1. Adapter binary protocol compliance. Every Basic-level message type. The SDK skeleton (the equivalent of `lenny runtime init --language <lang> --template minimal`) passes `lenny-compliance --level basic`.
2. MCP socket integration. Standard-level: connect to `@lenny`, read `_lennyNonce` from the manifest, invoke platform tools. Compliance against `--level standard`.
3. CH-RUNTIMEOPS. Full-level: connect to `@lenny-runtime-ops`, capability handshake, checkpoint flow, interrupt flow, credential rotation, deadline notification. Compliance against `--level full`.
4. Workspace helpers. `read_file`, `write_file`, `list_dir`, `delete_file` confined to `/workspace/current` and `/workspace/output`. Path traversal blocked.
5. Delegation tools. `lenny/delegate_task` invoked through the SDK; budget metadata propagates; child results awaited and parsed.
6. Heartbeat handling. Automatic `heartbeat_ack` within 10 seconds without runtime-author intervention.
7. Graceful shutdown. Shutdown deadline honored; SDK exits cleanly.
8. Telemetry pass-through. `tracingContext` set via `lenny/set_tracing_context`; OTel context flows into the runtime's own tracer where the runtime author opts in.
9. Quick-start TTHW. `lenny runtime init my-agent --language <lang> --template <minimal|coding|chat>` produces a runnable image within the documented five-minute target. The CI test mirrors the runtime author guide step-by-step.

**Code generation.** The OpenAPI spec and the MCP tool schemas are the source of truth for SDK types. Each SDK has a `generate.sh` (Go: `oapi-codegen`; Python: `openapi-python-client` plus a hand-written streaming layer; TypeScript: `openapi-typescript`). The generators run in the static tier and `git diff --exit-code` ensures generated code is committed. Hand-written code lives in clearly demarcated directories (`*/streaming/`, `*/mcp/`, `*/lifecycle/`) and is reviewed separately from generated code.

**SDK contract test harness.** `tests/contract/sdks/` is the shared harness. The same Go test driver exercises each SDK by spawning a language-native helper process (`sdks/client/python/test-helper`, `sdks/client/typescript/test-helper`) that accepts commands over stdin and reports outcomes over stdout. The harness runs the same operation matrix against every SDK and asserts equivalence — Python client → gateway behaves identically to Go client → gateway. This is the SDK equivalent of the REST ↔ MCP consistency suite.

**Test runners required (local dependencies).**

| Language | Runner | Version |
|:---------|:-------|:-------:|
| Go | `go test` | 1.22 |
| Python | `pytest` + `tox` | Python 3.11, pytest 8.0 |
| TypeScript | `vitest` (preferred) or `jest` | Node 20 LTS, vitest 1.4 |

Each language runtime is installed by `scripts/setup-dev.sh`. CI uses pre-built images that pin the same versions.

**Idiomatic style validation.**

- Go: `golangci-lint` with the project profile; `go vet`; `gofumpt`.
- Python: `ruff` for lint and format; `mypy --strict` for type checks.
- TypeScript: `eslint` with the project config; `tsc --noEmit` for type checks; `prettier`.

**Cadence.**
- PR: Static, unit, the full contract-tier SDK harness, the runtime-author quick-start TTHW.
- Nightly: full integration with each SDK against the compose stack; the gateway-version compatibility matrix.
- Pre-release: SDK conformance against the production-grade chart on the e2e_kind and e2e_cloud tiers; package-manager publication smoke tests (`go install`, `pip install`, `npm install`) against the staging registry.

**Anti-goals.** The SDKs do not embed retry logic for non-retryable errors. They do not silently swallow errors. They do not store credentials on disk. They do not provide a "convenience" surface that diverges from the published API. The test suite asserts these anti-goals explicitly.

---

## 15. Operability, CLI, and runbook tests

The operability surface is mandatory from Phase 3.5 onward (§spec/17.8.5, §spec/25). It must be testable from Phase 3.5 onward as well.

### 15.1 `lenny-ctl` command coverage

Every documented subcommand in §spec/24 (sections §spec/24.0–§spec/24.20) has at least one integration test against the compose stack and, for cluster-affecting commands, an e2e_kind test. The full list below mirrors the spec section IDs one-to-one; each command lands its tests in the phase that ships it per §13.

- Bootstrap: idempotent re-run, dry-run shows accurate diff.
- Preflight: DSN precedence (flags > env > values.yaml), probe timeouts respected.
- Runtime management: grant-access, revoke-access, list-access.
- Pool management: upgrade state machine with pause/resume/rollback, drain, sync-status, resume-reconciliation, circuit-breaker override.
- Credential pool management: add/update/remove/revoke/re-enable.
- Quota: reconcile (post-Redis-recovery MAX-rule re-aggregation).
- Circuit breakers: open/close at runtime/pool/connector/operation_type scope.
- External adapter management: validate (schema-driven compliance).
- User and token management: rotate-token; embedded-mode `lenny token print`.
- Tenant management: delete; force-delete with legal-hold override.
- Session investigation: get; force-terminate.
- Erasure job management: get; retry; clear-restriction.
- Migration management: status; down.
- Policy management: audit-isolation.
- Agent-operability extensions: me; operations; events; diagnose; runbooks; upgrade; audit; drift; backup; restore; locks; escalations; logs; mcp-management.
- Server discovery and routing: ops-server flag precedence; auto-discovery; fallback.
- Session operations (MCP-based): new; attach; send; interrupt; cancel; list; get; logs.
- Runtime scaffolding: init (language × template matrix); validate; publish.
- Local stack: up; down; status; logs; restart; image import/list/rm.
- Installation wizard: interactive; non-interactive; save-answers; offline.

### 15.2 Runbook validation

§spec/17.7 mandates that every operational runbook (`docs/runbooks/`) is executable end-to-end through the platform's APIs rather than ad-hoc `kubectl` commands. The repo currently carries 56 runbooks. Each has a chaos test that:
1. Triggers the runbook's condition.
2. Confirms the documented alert fires.
3. Executes the runbook's documented remediation through the API (not kubectl).
4. Asserts the system returns to healthy.
5. Confirms the audit trail records the operator action and any required justification.

The mapping between runbook and test lives in `tests/chaos/runbook-map.yaml` and is validated by `tests/testinfra/chaos/runbook_map_test.go`: every runbook has a matching test, and every test names its runbook.

### 15.3 Operability event stream

Spec/25.5 defines an SSE event stream and an in-memory buffer. The integration suite exercises:
- SSE connection and event delivery.
- Event-type and severity filtering.
- Primary source (Redis stream) with fallback to gateway buffer.
- Webhook subscriptions with SSRF-validated callback URLs.
- Cursor model: monotonic uint64 per replica, ULID-like eventKey, gap detection on cursor eviction.

### 15.4 MCP management server

`/mcp/management` exposes admin operations as MCP tools. The contract suite validates: tool inventory, scope enforcement via `x-lenny-scope`, parameter validation, output format. The OpenAPI-to-MCP code generation is CI-enforced (static tier) so the tool inventory and the OpenAPI never diverge.

---

## 16. Documentation tests

Documentation is a first-class artifact. The docs-tier suite verifies:

1. Every code block in `docs/` parses or compiles in its declared language.
2. Every link resolves.
3. Every shell example runs in a sandboxed environment and produces the documented output.
4. Every YAML example validates against its schema.
5. The Jekyll site builds.
6. The diagrams build (one render per documented diagram).
7. The ADR catalog is intact: every numbered ADR has a file, every "Planned" entry references the spec, no renumbering.
8. The `time-to-hello-world` sequence works: `brew install`, `lenny up`, `lenny session start` against the bundled `chat` runtime, terminate within five minutes total wall-clock.
9. Runtime author quick-start works: `lenny runtime init my-agent --language go --template coding`, `make image`, `lenny runtime publish` (against a local mock registry), session creation against the new runtime.
10. The operator install path works: `lenny-ctl install --non-interactive --answers <file>`, smoke session succeeds.

These checks run on PR. Failure on doc tests is treated the same as failure on application tests.

---

## 17. Test authoring conventions

The conventions below are mandatory. A test that violates them fails the static tier lint or `lenny-test validate-*`.

### 17.1 Naming

- Test functions follow `Test<Subject><Behavior>`. The Subject is a noun (the component or store under test). The Behavior is a sentence fragment in declarative voice.
- File names match the subject. `pkg/store/session/session.go` → `pkg/store/session/session_test.go`. Component-tier suites mirror the package path under `tests/component/`.
- Build tags are mandatory above the tier. Unit tests carry no tag. Component tests: `//go:build component`. Contract: `//go:build contract`. Integration: `//go:build integration`. E2E: `//go:build e2e`. Load: `//go:build load`. Chaos: `//go:build chaos`. Security: `//go:build security`. Conformance: `//go:build conformance`.

### 17.2 Required annotations

Above every test function:

```go
// spec: 4.6.1 (warm pool controller — pod lifecycle), 12.3 (postgres ha requirements)
// diagnosis: ClaimSandbox returned a row already claimed by another goroutine.
//            Likely missing transaction isolation in pkg/controller/warmpool/claim.go,
//            or SELECT ... FOR UPDATE SKIP LOCKED applied to the wrong query.
func TestPodClaimSkipLocked(t *testing.T) { ... }
```

- `spec:` is mandatory on every test in the component tier and the tiers after it. It lists every spec section the test encodes.
- `diagnosis:` is mandatory on every test in the component tier and the tiers after it.
- The harness extracts both at compile time. Missing or malformed annotations fail the static tier lint.

### 17.3 Table-driven by default

Tests with more than one input/output pair use table-driven form:

```go
func TestWorkspacePlanMode(t *testing.T) {
    cases := []struct {
        name     string
        mode     string
        wantCode string
    }{
        {"valid_644", "0644", ""},
        {"setuid_rejected", "4755", "WORKSPACE_PLAN_INVALID"},
        {"sticky_on_file_rejected", "1644", "WORKSPACE_PLAN_INVALID"},
    }
    for _, tc := range cases {
        t.Run(tc.name, func(t *testing.T) { ... })
    }
}
```

Each row is a subtest with a deterministic name. `go test -run TestWorkspacePlanMode/setuid_rejected` runs a single row.

### 17.4 Determinism

- No `time.Now()` in tests. Use `testinfra/timectl`.
- No `crypto/rand` or `math/rand` directly in tests. Use `testinfra/randctl`.
- No naked `time.Sleep` in tests. Use a condition wait (`testinfra/wait.For`) with an explicit timeout and a descriptive message.
- Goroutine leaks fail the test. Every test that spawns goroutines uses `testinfra/goleak`.
- No port hardcoding. Every test that opens a port uses `testinfra/ports.NewListener(t)`.

### 17.5 Cleanup

- Every test that creates a resource (a tenant, a session, a sandbox) registers a `t.Cleanup` that deletes it.
- Every test that allocates infrastructure (a schema, a Redis namespace, a MinIO bucket) registers a `t.Cleanup` that returns it.
- Cleanup is best-effort and silent on failure. The infrastructure layer reaps orphans on the next test run.

### 17.6 Parallelism

- Unit tests are `t.Parallel()` by default. The unit tier is embarrassingly parallel.
- Component tests are `t.Parallel()` within a suite. Each test reserves its own schema or namespace.
- Integration tests are serial by default within a suite. The compose stack has finite capacity.
- e2e_kind and beyond are serial within a suite; parallelism is at the suite level managed by CI.

### 17.7 Assertions

- The project uses standard `testing` plus a thin `testinfra/assertions` package (typed comparisons, JSON equality with ordering hints, structural matchers for state machines).
- No `testify` or `gomega` to keep dependency surface narrow. Existing projects can borrow assertion helpers via the `testinfra/assertions` API.

### 17.8 Logging

- `t.Log` is for human debugging.
- Structured assertions emit machine-readable failure context that the verdict producer captures.
- No `fmt.Println` in tests.

### 17.9 Skipping

- A test that requires unavailable infrastructure (no Kind, no gVisor, no cloud access) calls `t.Skip` with a reason that the harness records.
- A test gated by a phase calls `t.Skip` with reason `not-yet-applicable: phase-<N>`.

### 17.10 Flake budget

- Tests must pass 50 consecutive runs. The harness runs `lenny-test stress --test <Name> --runs 50` periodically. A test that fails in this loop is quarantined and the owner is paged.

---

## 18. Fixtures and golden data

`tests/testinfra/fixtures/` holds seed data. Three classes:

### 18.1 Reference fixtures

Stable, version-controlled fixtures used across many tests:
- Tenants: `acme`, `globex`, `initech`.
- Users: `alice@acme.com`, `bob@acme.com`, `carol@globex.com`.
- Runtimes: `echo`, `streaming-echo`, `delegation-echo` plus stubbed reference catalog entries.
- Pools: `acme-default-runc`, `acme-default-gvisor`, `globex-default-gvisor`.
- Credential pools: `mock-anthropic`, `mock-openai`, `mock-google`.
- Delegation policies: `coding-default`, `chat-strict`.
- Environments: `acme/dev`, `acme/prod`.

### 18.2 Generated fixtures

For property-based and load tests: generators that produce valid `WorkspacePlan`, `TaskRecord`, `MessagePart` instances under fixed seeds.

### 18.3 Golden files

Output that should not change without intent: HTTP response payloads, OpenAPI schemas, CRD YAML, Helm-rendered manifests. The harness diffs against the golden file on assertion failure and `lenny-test --update-golden` updates the file.

Golden file updates are PR-reviewed. The diff in the PR is the explicit signal that an externally visible contract changed.

### 18.4 Naming examples

Per the `.claude/rules/doc-style.md` cryptography convention: `alice`, `bob`, `carol`, `dave`, etc. for users; `acme`, `globex`, `initech` for tenants. No real names of project people, customers, or contributors.

---

## 19. Property-based, fuzz, and mutation testing

### 19.1 Property-based

`pgregory.net/rapid` powers property tests for algebraic invariants.

Targeted properties:
- Budget carving: for any parent budget P and child budget set {c_i}, sum(c_i) ≤ P and parent_remaining = P − sum(c_i).
- Isolation monotonicity: for any chain, the isolation profile sequence is monotonically non-weakening.
- Audit hash chain: for any sequence of audit events under a single tenant, the chain validates from origin.
- Migration round-trip: forward then backward then forward leaves the schema bit-identical.
- State machine round-trip: serialize then deserialize a state leaves the same state.
- Workspace plan: any valid plan produces a deterministic materialization.

### 19.2 Fuzz

Go fuzz targets for every parser and every wire-format boundary:
- Adapter JSON Lines messages.
- CH-RUNTIMEOPS messages.
- MCP envelope.
- Adapter manifest.
- Output parts (inline and ref, every type).
- Workspace plan.
- OCSF event.
- Webhook callback URLs (the SSRF mitigation pipeline).
- Audit event hash chain.

Each fuzz target runs with a small corpus per PR and a longer corpus nightly. Crashes are stored under `tests/testinfra/fuzz/crashes/` and replayed on every subsequent run.

### 19.3 Mutation

`gremlins` runs weekly on `main` with the release gate (`.claude/rules/test-coverage.md`, "Gates"), on the unit tier of the critical packages: `pkg/podclaim` (claims), `pkg/admission`, and `pkg/credential`. The run is `lenny-test mutation --pkg <path>` for each package. It reports a mutation score per package and gates nothing. A score that falls is a reason to review that package's tests, and a surviving mutant is resolved by a stronger test or a justified suppression.

---

## 20. CI framework and pipeline

This section is the bridge between the framework-agnostic test infrastructure described above and the concrete CI integration. The harness (`cmd/lenny-test/`) is the single source of truth: every workflow below is a thin wrapper that calls `lenny-test --group <name>` or `lenny-test --tier <name>`. The same commands run on a developer laptop.

### 20.1 Framework choice

**Selected: GitHub Actions.** The repository is hosted on GitHub, the project targets community contributions, and GHA offers the tightest integration available for the use cases below.

Decision factors:

| Factor | GHA | Notes |
|:-------|:---:|:------|
| Free for OSS public repos | yes | Unlimited minutes for `ubuntu-latest`, `macos-latest`, `windows-latest` runners |
| OIDC federation to GCP, AWS, Azure | yes | First-class support per provider; no long-lived secrets |
| PR-comment and inline-annotation surface | yes | Required for the verdict integration in §20.5 |
| Self-hosted runner support | yes | Required for e2e_kind and the tiers after it (memory and time ceilings on hosted runners) |
| Reusable workflows and composite actions | yes | Bounds YAML sprawl |
| Mature community familiarity | yes | Lowers contributor friction |
| Per-repo cache cap | 10 GB | Manageable with the strategy in §20.6 |
| Hosted-runner wall-clock cap | 6 hours | Sustained load_kind and load_cloud runs and e2e_cloud must run on self-hosted |

Alternatives considered:
- **Buildkite.** More programmable pipeline model, scales better for very complex matrices. Adds operational cost (agents must be hosted somewhere). Recommended reconsideration trigger: GHA YAML becomes a recurring debugging bottleneck.
- **CircleCI.** Strong caching and matrix support. Less GitHub-native; paid plans for the scale Lenny will reach.
- **GitLab CI.** Tightly coupled to GitLab hosting; not applicable.
- **Tekton.** Kubernetes-native, conceptually attractive for a K8s-native project. Operational burden outweighs the benefits at this stage.
- **Jenkins.** Mature but high-maintenance; not a fit for a new project.

### 20.2 Deferred: Dagger as an orchestration layer

Dagger lets you express CI pipelines as code (Go, Python, or TypeScript) that compile to a DAG of containerized operations. Workflow YAML becomes a one-liner that runs `dagger call <function>`. The same code runs locally on a laptop. BuildKit-based caching is operation-level and survives across local and CI runs through Dagger Cloud or a self-hosted cache.

Lenny's `lenny-test` harness already provides the "same command everywhere" property that Dagger's main pitch builds on. Adopting Dagger at Phase 0 would add tooling complexity for value we can't yet quantify. The reconsideration triggers are:

1. Matrix fan-out for SDKs or cloud providers becomes unwieldy in YAML (likely Phase 11+).
2. Cache misses on PR routinely dominate wall-clock.
3. Local replay of CI failures becomes a recurring source of friction.

Migration path when triggered: introduce a `dagger/` module that wraps each `lenny-test --group` invocation as a Dagger function, then thin the GHA workflows to `dagger call`. This is a refactor of `.github/workflows/`, not of the test infrastructure.

### 20.3 Runner architecture

Lenny uses two runner classes.

**Hosted runners (GitHub-managed).**
- `ubuntu-latest` for the static, unit, contract, integration (with the compose stack), conformance (against bundled runtimes), and docs tiers.
- `macos-latest` for docs diagram rendering (the `qlmanage` step) and SDK smoke tests against the macOS toolchain.
- Windows is not in scope.

**Self-hosted runners.**
- The component tier optionally uses self-hosted for the cached-container performance win, but works fine on hosted.
- The e2e_kind tier requires self-hosted runners: 14 GB RAM and 8 cores are the documented minimum; hosted runners cap at 7 GB / 4 cores.
- The e2e_cloud tier requires self-hosted runners with provider credentials accessible via OIDC.
- The load_kind tier requires self-hosted runners; sustained runs exceed the 6-hour hosted ceiling.
- The chaos tier and the security tier run wherever the e2e_kind tier runs.

Self-hosted runner pool layout:

- The runners themselves are Kubernetes pods scheduled by `actions-runner-controller` (ARC) in a dedicated GKE or AKS cluster (`lenny-ci-cluster`). ARC autoscales from zero based on the GitHub webhook queue.
- Pool sizing: minimum 0, maximum 20 standard runners, maximum 4 cloud-test runners with higher resource budgets.
- Each runner is ephemeral: one job per pod, pod deleted after the job. This eliminates state leakage between jobs.
- Runners receive cloud credentials via Workload Identity / IRSA / Workload Identity Federation depending on which cluster they live in.
- The CI cluster is operated by the Lenny project. The configuration is in `deploy/ci/` (a deliverable of Phase 17a, but stubbed from Phase 0 onward).
- A security review precedes every runner-image change; see §20.13.

### 20.4 Cloud authentication

CI authenticates to GCP, AWS, and Azure via OIDC federation. Long-lived access keys are not stored in repository secrets. The setup steps are documented in [`TESTING_DEPENDENCIES.md`](TESTING_DEPENDENCIES.md) §13.

Per-workflow snippet:

```yaml
permissions:
  id-token: write           # required for OIDC
  contents: read
  pull-requests: write      # required for verdict PR comments
```

Per-provider auth step (reusable workflow form):

```yaml
- uses: google-github-actions/auth@v2
  with:
    workload_identity_provider: ${{ vars.GCP_WIP }}
    service_account: ${{ vars.GCP_SA }}

- uses: aws-actions/configure-aws-credentials@v4
  with:
    role-to-assume: ${{ vars.AWS_ROLE_ARN }}
    aws-region: us-east-2

- uses: azure/login@v2
  with:
    client-id: ${{ vars.AZURE_CLIENT_ID }}
    tenant-id: ${{ vars.AZURE_TENANT_ID }}
    subscription-id: ${{ vars.AZURE_SUBSCRIPTION_ID }}
```

Provider trust configuration (WIP pools, IAM roles, federated credentials) is provisioned by Terraform in `deploy/terraform/cloud/` and documented per provider in `docs/operator-guide/installation.md`.

### 20.5 Verdict integration

Every workflow step that runs `lenny-test` produces three artifacts in `tests/results/`:

1. **`latest.json`** — the canonical machine-readable verdict per §7. Uploaded as a build artifact and indexed by run ID.
2. **`latest.junit.xml`** — JUnit XML emitted via `--output junit`. GHA's `actions/upload-artifact@v4` plus `dorny/test-reporter@v1` surface this as the "Tests" tab on the workflow run.
3. **GHA annotations** — `lenny-test --output github-annotations` emits `::error file=<file>,line=<line>::<message>` lines for each failing test, producing inline annotations on the PR diff. The diagnosis string from `// diagnosis:` is the annotation body.

PR comment summary: a sticky comment (one per PR, updated on every push) summarizes:
- Verdict per tier (✓ / ✗ / skipped / pending).
- Spec sections currently FAIL.
- Top three failing tests with diagnosis snippets.
- Re-run commands as copy-paste-ready code blocks.
- A link to the full verdict JSON.

The PR-comment action is implemented as a composite action in `.github/actions/post-verdict-comment/`. Phase 0 ships a stub; full implementation lands with Phase 2 when `lenny-test` produces real verdicts.

### 20.6 Caching strategy

The 10 GB per-repo cache cap is the binding constraint. The strategy:

- **Go module cache** (`~/go/pkg/mod`): keyed by `go.sum` hash. Restore-on-miss falls back to the previous main branch cache. Typical size: 500 MB to 1 GB.
- **Go build cache** (`~/.cache/go-build`): keyed by `go.sum` plus a workflow tag. Typical size: 1 to 2 GB. Restored before the unit and component tiers.
- **npm cache** (`~/.npm`): keyed by `package-lock.json` hash. Per-SDK and per-tool.
- **pip cache** (`~/.cache/pip`): keyed by `pyproject.toml` plus lock file.
- **Ruby gem cache** (`vendor/bundle`): keyed by `Gemfile.lock` (docs tier only).
- **Docker layer cache** (testcontainers and compose images): persisted via the GitHub Container Registry (`ghcr.io/lennylabs/cache/*`) using `docker buildx build --cache-to type=gha,mode=max`. This bypasses the 10 GB repo cap because GHCR images are not subject to it.
- **Kind node images**: pinned by digest and pre-pulled to self-hosted runners on the ARC node template. Hosted-runner Kind jobs (if any) pull from GHCR using the Docker layer cache.
- **Test runtime images** (`echo`, `streaming-echo`, `delegation-echo`): built on every change and pushed to `ghcr.io/lennylabs/runtimes/*` keyed by Git SHA. Used by e2e_kind and the tiers after it by SHA.
- **Container cache socket** (`lenny-test-cached`) is a developer convenience and does not apply to CI; CI always starts with cold containers for isolation.

Cache eviction policy: stale caches older than seven days are removed by a weekly workflow (`.github/workflows/cache-prune.yml`). Branch-scoped caches are pruned when the branch is deleted.

### 20.7 Reusable workflows and composite actions

Cross-cutting patterns live under `.github/workflows/reusable/` and `.github/actions/`. They keep the top-level workflows thin.

| Workflow / action | Purpose |
|:------------------|:--------|
| `reusable/go-setup.yml` | Install Go, restore caches, install `golangci-lint`, `gofumpt`, `goimports`, `sqlc`, `migrate`, `oapi-codegen` |
| `reusable/node-setup.yml` | Install Node 20, restore npm cache, run `npm ci` in the named workspace |
| `reusable/python-setup.yml` | Install Python 3.11, restore pip cache, install dev dependencies |
| `reusable/lenny-test.yml` | Run `lenny-test --group <input>` with verdict upload and PR-comment update |
| `reusable/cloud-auth-gcp.yml` | OIDC federation to GCP; outputs configured gcloud context |
| `reusable/cloud-auth-aws.yml` | OIDC federation to AWS; outputs AWS_PROFILE env |
| `reusable/cloud-auth-azure.yml` | OIDC federation to Azure; configures kubelogin |
| `reusable/kind-up.yml` | Provisions a Kind cluster via `scripts/setup-cluster.sh` |
| `reusable/cloud-cluster-up.yml` | Provisions a managed cluster on the named provider |
| `actions/post-verdict-comment/` | Composite action that posts or updates the PR verdict comment |
| `actions/upload-verdict/` | Uploads `tests/results/latest.json` and `latest.junit.xml` as artifacts |

### 20.8 PR pipeline (disabled)

Workflow file: `.github/workflows/pr.yml`. Its only trigger is `workflow_dispatch`, so it runs only when started by hand, and `if: false` on its first job disables it as well. Target wall-clock: under 15 minutes. The merge gate of §6 ("Merge gate") decides merges until pull requests replace direct merges. The change that brings pull requests back restores the `pull_request` and `push` triggers and repairs the workflow to run `lenny-test gate --here` in the gate container. The steps below are the workflow as written before it was disabled.

1. `lenny-test --group pr-fast` (changed-only, within the static, unit, and component tiers). Fails fast on common bugs.
2. `lenny-test --tier static`.
3. `lenny-test --tier unit`.
4. `lenny-test --tier component`.
5. `lenny-test --tier contract`.
6. `lenny-test --tier integration`.
7. `lenny-test --tier e2e_kind --subset critical-path`.
8. `lenny-test --tier security --subset critical`.
9. `lenny-test --tier chaos --subset core`.
10. `lenny-test --tier conformance --subset bundled-runtimes`.
11. `lenny-test --tier docs`.

Each step produces a verdict JSON. The sticky PR comment summarizes status, links to artifacts, and identifies the failing spec sections. A failing test publishes the diagnosis and the rerun command directly in the comment.

Concurrency: `concurrency.group = pr-${{ github.head_ref }}`, `cancel-in-progress: true`. A new push to the same PR cancels the in-flight run.

### 20.8.1 Merge gate on `main`

Workflow file: `.github/workflows/gate-main.yml` (change 0172, decision 27). Triggers: `push` to `main`, `schedule` `0 3 * * 1` UTC, and `workflow_dispatch` with the inputs `full` (a full run) and `base` (a commit of `main` to compare with). Runner: `ubuntu-latest`, 4 vCPUs and 16 GB on a public repository. Timeout: 180 minutes. Permissions: `contents: read` and `actions: read`. The workflow uses no secret. Concurrency: selected runs in the group `gate-main` and full runs, the scheduled run and a dispatch with `full`, in `gate-main-full`, neither cancelling a run in progress (§20.14). Run title: `Selected run of the gate on main` or `Full run of the gate on main`, which `.claude/rules/git-workflow.md` ("The gate on `main`") reads to find the latest finished run of each kind.

1. Check out the pushed commit with its full history, and set up Go from `go.mod`.
2. When the runner's kernel has `kernel.apparmor_restrict_unprivileged_userns`, log its value and set it to 0 for the job, so the runtime supervisor tests can write the user and group maps of the user namespaces they create (GATE-I31).
3. When the runner's kernel has `vm.mmap_rnd_bits`, log its value, which only root can read, set it to 28 for the job when it is greater, and log the value the gate runs with, so the runtime supervisor's fuzz driver, which runs under AddressSanitizer, starts (GATE-I33). The runner image writes that value to `/etc/sysctl.conf`, which Ubuntu 26.04 does not apply at boot.
4. Resolve the base with `scripts/ci/gate-main-base.sh`: the latest head commit, in the history of `HEAD`, among the workflow's runs on `main` whose conclusion is `success` and whose event is `push`, `schedule`, or `workflow_dispatch`, selected runs and full runs alike, or `64d2b7c3a` before such a run exists. The script compares the heads on `main` rather than taking the run created last, so the choice does not depend on the order of the run list, which is the order of creation: a re-run of an older run can succeed after a newer one. The event filter keeps a `pull_request` run, which runs a fork's copy of the workflow, out of the base. The dispatch input `base` replaces that commit only with an ancestor of it, so a dispatch widens the selection and never narrows the base of later runs.
5. Point the local `main` at the base.
6. Restore the Go module cache into the `lenny-gate-gomod` volume from the Actions cache. The build cache volume, `lenny-gate-gocache`, starts empty on each run, because the `-race` build cache of the module is larger than the repository's cache allowance.
7. Run `lenny-test gate --layout serial`, with `--all` for a scheduled run or a dispatch with `full`.
8. Write the summary to the run's summary page, and upload `tests/results/gate-*.json`, `tests/results/history.jsonl`, and the log as the artifact `gate-main-<run>-<attempt>`, kept 30 days.

The `serial` layout runs one tier at a time. The default layout overlaps the contract, component, and integration tiers, which start containers and envtest control planes together, and was sized for a 12-CPU host; on 4 vCPUs the overlap saves little and raises the container-start timeouts that decisions 7 and 19 of change 0172 watch for.

### 20.9 Nightly pipeline

Workflow file: `.github/workflows/nightly.yml`. Scheduled `0 5 * * *` UTC. Target wall-clock: under 2 hours.

1. Full PR pipeline.
2. `lenny-test --tier e2e_kind` (full suite).
3. `lenny-test --tier e2e_cloud --subset critical-path` rotated across the three providers (so each provider runs at least every 48 hours).
4. `lenny-test --tier chaos` (most scenarios; severe-cloud scenarios run on cloud).
5. `lenny-test --tier security` (full suite minus pen-test).
6. `lenny-test --tier load_kind --scenario <per-phase-baseline>` per the spec's incremental gates (Phase 6.5, 9.5, 11.5).
7. `lenny-test --tier conformance --subset reference-catalog`.
8. Dependency audit: `go mod verify`, `go list -m -u all`, `trivy fs`, `trivy image` against all built images.

A nightly failure pages the on-call rotation defined in `docs/runbooks/index.md`.

### 20.10 Weekly / pre-release pipeline

Workflow files: `.github/workflows/weekly.yml` and `.github/workflows/pre-release.yml`. Scheduled weekly on Sunday; pre-release triggered manually via `workflow_dispatch`. Target wall-clock: under 8 hours.

1. Full nightly pipeline.
2. `lenny-test --tier load_kind` (full Tier 2 plus Tier 3 sampling). Phase 13.5 and 14.5 baselines.
3. `lenny-test --tier chaos` (full suite).
4. `lenny-test --tier e2e_cloud` (full suite on **all three providers — GKE, EKS, AKS** — each in both `cloud-small-<provider>` and `cloud-sandbox-<provider>` shapes; parity matrix asserted).
5. External pen-test driver run against the prior pen-test's findings.
6. Multi-profile validation: cloud-managed, self-managed, embedded chart configs.
7. SLO regression comparison against the prior release baseline.

### 20.11 Per-phase gate pipeline

Workflow file: `.github/workflows/phase-gate.yml`, parameterized by `inputs.phase`. For each phase in §13, the workflow runs `lenny-test --group phase-<N>-gate` and produces a phase-completion artifact. The artifact is required to merge the phase's implementation branches.

### 20.12 Branch protection

Required checks for `main`:
- The static tier through the e2e_cloud tier critical-path on PR.
- The docs tier.
- `lenny-test validate`.
- `lenny-test validate-diagnosis`.

No force-push to `main`. No merge with failing checks. No merge without an ADR for changes that require one (per `docs/adr/index.md`). Linear history enforced. Signed commits recommended after Phase 14 (image signing GA).

### 20.13 Secrets management

The project minimizes long-lived secrets:

- Cloud credentials: OIDC federation only. No long-lived service-account keys in repository secrets.
- GHCR push: uses `GITHUB_TOKEN` with `packages: write`. No personal access tokens.
- External pen-test report uploads: encrypted at rest, scoped to the pen-test partner via a separate org-level secret with two-person approval.
- Real LLM provider keys (for pre-release smoke against real providers): held in `lenny-prerelease` environment with required reviewers.

Secret scanning: GitHub's built-in scanner is on. gitleaks scans the committed tree at `HEAD` in the static tier (§12.0). The `secret-scan` workflow scans commits with gitleaks and reads the same `.gitleaks.toml`; it installs the latest gitleaks release, and while CI is paused it runs only when triggered by hand.

Runner-image security: the ARC runner image is rebuilt weekly with the latest base image, signed with cosign, and digest-pinned in the ARC values file. Every PR that modifies the runner image requires review from a maintainer.

### 20.14 Concurrency and queueing

Per-workflow concurrency groups:

| Workflow | Group | Cancel in progress |
|:---------|:------|:------------------:|
| pr.yml | `pr-${{ github.head_ref }}` | yes |
| gate-main.yml | `gate-main` for selected runs, `gate-main-full` for full runs | no |
| nightly.yml | `nightly` | no |
| weekly.yml | `weekly` | no |
| pre-release.yml | `pre-release-${{ inputs.tag }}` | no |
| phase-gate.yml | `phase-gate-${{ inputs.phase }}-${{ github.ref }}` | yes |
| cache-prune.yml | `cache-prune` | yes |

Self-hosted runner queueing: when the ARC pool is saturated, jobs queue. The dashboard at `lenny-ci-cluster:/grafana/d/runners` reports queue depth and pages on sustained backlog > 10 jobs for > 15 minutes.

### 20.15 Artifact retention

| Artifact | Retention |
|:---------|:---------:|
| PR verdict JSON and JUnit | 30 days |
| Nightly verdict and load baselines | 90 days |
| Pre-release verdicts and load baselines | 365 days |
| Phase-gate completion artifacts | indefinite (used as merge gates) |
| Container images pushed to GHCR | indefinite for tagged releases, 30 days for SHA-tagged builds |
| Test failure logs | 30 days |

### 20.16 Action pinning discipline

Every `uses:` reference to an external GitHub Action pins to a full 40-character commit SHA, with a trailing comment naming the human-readable version:

```yaml
- uses: actions/checkout@a81bbbf8298c0fa03ea29cdc473d45aa4c4d8bba  # v4.2.2
- uses: actions/setup-go@0aaccfd150d50ccaeb58ebd88d36e91967a5f35b  # v5.4.0
- uses: actions/cache@5a3ec84eff668545956fd18022155c47e93e2684    # v4.2.3
```

The rule applies to every action referenced under `.github/workflows/*.yml`, `.github/workflows/reusable/*.yml`, and `.github/actions/*`. References that begin with `./` are local paths to first-party actions and are exempt; they resolve to the caller's commit.

The threat model is supply-chain compromise of an external action. Tag refs like `@v4` are mutable; an attacker with push access to the action's repo (or to a maintainer account) can retag `v4` to a malicious SHA and exfiltrate `GITHUB_TOKEN`, `secrets.*`, and the OIDC ID token used for cloud federation. The March 2025 `tj-actions/changed-files` incident exploited exactly this path. SHA pinning closes the vector at the cost of explicit version-bump PRs.

Updates are managed by `.github/dependabot.yml`, which proposes weekly SHA + comment changes together so reviewers see the version each bump moves to.

The static gate enforces the rule via `scripts/check-action-pins.sh`. An unpinned external `uses:` line fails the gate.

The same threat model applies to `go install <path>@latest` invocations inside workflow YAMLs. Every `go install` reference inside `.github/workflows/*.yml` pins to a tagged version (`@vX.Y.Z`) or, when the upstream module lacks a usable tag, to a full 40-character commit SHA:

```yaml
- run: go install mvdan.cc/gofumpt@v0.10.0
- run: go install github.com/avito-tech/go-mutesting/cmd/go-mutesting@48d0401f00fbfb9502adc2c5138497ad8ccfafb9
```

`scripts/setup-dev.sh` is exempt; local developer setup may resolve to upstream HEAD because operators invoke that script interactively. Workflow installs are enforced by `scripts/check-tool-pins.sh` in the same static tier sweep.

### 20.17 Migration path off GHA

The test infrastructure is GHA-agnostic by construction: every concrete piece of CI logic lives in `cmd/lenny-test/`, `scripts/`, and provider-specific reusable workflows. Migrating to Buildkite, Dagger, or another framework involves rewriting `.github/workflows/` and porting the reusable workflows. The harness, the verdict format, the spec-map, the change-graph, the test runtimes, and the per-tier suites are unaffected.

---

## 21. Flakiness and reliability

### 21.1 Flake budget

A test is flaky if it fails non-deterministically. The budget for flaky tests is zero. The reality is non-zero, so the harness enforces a process:

1. `lenny-test stress --test <Name> --runs 50` periodically. The harness invokes this against all PR-tier tests once a week.
2. Failures in stress mode quarantine the test under a `t.Skip("quarantined: <issue-link>")`.
3. Quarantine is a one-week clock. After one week, the test owner has authored a fix or the test is removed.
4. Quarantined tests do not run in PR. Nightly runs them in a separate report.

### 21.2 Root-cause categories

The harness annotates failing runs with a root-cause guess based on patterns in `tests/results/history.jsonl`:
- `flaky-time`: failure correlates with high CI load.
- `flaky-network`: failure correlates with retried HTTP requests.
- `flaky-ordering`: failure correlates with parallel test execution.
- `genuine`: failure reproduces deterministically.

The annotation is a hint, not a verdict. The author confirms the cause.

### 21.3 Infrastructure failures

A test that fails because infrastructure failed (testcontainer crash, Kind cluster bring-up timeout, cloud quota exceeded) reports `verdict: INCONCLUSIVE`. The harness retries up to two times with fresh infrastructure before declaring `FAIL`.

A check that completes without reaching a conclusion (for example, a tool the check invokes is absent from the environment) reports `verdict: UNVERIFIED`. The harness does not retry that run, because fresh infrastructure supplies no conclusion the check was unable to reach. The run is resolved by making the check able to run and running it again.

### 21.4 Tracking

`tests/flake-budget.yaml` lists the quarantined tests. Each entry names the test's owner and the reason for the quarantine, with an associated issue and ETA, and the file's `cap` field bounds how many tests the quarantine holds. `lenny-test validate-maps`, which static tier runs, fails on an entry without an owner, a reason, an issue, or a current ETA, and on a quarantine larger than the cap. When the quarantine is at the cap, a quarantined test is fixed or deleted before another test enters it.

---

## 22. Quality gates and metrics

The infrastructure ships with quality metrics that go-live gates enforce.

### 22.1 Coverage

- Coverage on new code: 80%, measured on the profile of `lenny-test gate --cover`, which holds the unit coverage and the component and contract coverage of the changed packages; a reviewer may waive the floor for wiring code, naming the code waived (`.claude/rules/test-coverage.md`).
- Repository coverage: tracked but not gated. Refactoring is not penalized.
- Mutation score on the critical packages `pkg/podclaim`, `pkg/admission`, and `pkg/credential`: reported per package by the weekly mutation run of the release gate (§19.3). It gates nothing.

### 22.2 Spec coverage

- Every spec section with behavior is cited by at least one test's `// spec:` annotation.
- The coverage view (`lenny-test coverage --spec`, §5) shows which identifiers and sections have citing tests.
- The "spec implementation percentage" is the fraction of spec sections currently green at the highest tier they reach (the highest tier that runs end-to-end without skips for that section).

### 22.3 Diagnosis coverage

Every test in the component tier and the tiers after it has a diagnosis. The harness validates and reports the percentage; the gate is 100%.

### 22.4 Determinism gate

Unit tests must be deterministic. The harness runs them under `-count=10` weekly. Any flake fails the gate.

### 22.5 Load baseline drift

The Phase 14.5 baseline is the production SLO baseline. Drift > 15% in any percentile against the prior release blocks pre-release.

### 22.6 Conformance gate

The `lenny-compliance` harness must pass for every bundled runtime and every reference runtime at the runtime's declared integration level. A failure blocks the runtime from registering and from being included in release artifacts.

### 22.7 Documentation gate

The Time-to-Hello-World scenario must complete in under five minutes. The runtime-author scaffold-to-publish flow must complete in under five minutes for the supported Language × Template combinations.

### 22.8 Supply-chain gate

Action pinning (§20.16) is enforced by `scripts/check-action-pins.sh` at the static tier. An unpinned external `uses:` line in `.github/workflows/*.yml` or `.github/actions/*` fails the gate. Updates land via the Dependabot PR queue.

---

## 23. Open questions and forward compatibility

The areas below are explicitly not committed in the spec. The test infrastructure must remain flexible.

### 23.1 Post-V1 features

- A2A adapter (§spec/21). The test surface accommodates new external protocols through `ExternalAdapterRegistry`; tests do not assume A2A endpoints exist.
- AP (Agent Protocol) adapter. Same accommodation.
- Multi-cluster federation. Session ID uniqueness rules are encoded; tests assume single cluster in v1 but do not bake single-cluster paths into the wire format.
- SSH git URLs. v1 rejects them at schema validation; post-v1 enables them. Tests assert HTTPS-only in v1 but do not bake the restriction into post-v1 expectations.
- Direct external connector access. v1 keeps connectors session-internal. Post-v1 may expose them. The test surface treats connector visibility as a configuration knob.

### 23.2 Pluggable surfaces

- Memory backends: the test infrastructure validates the default Postgres + pgvector implementation and the custom-backend preflight contract. Third-party backends provide their own contract validation.
- Semantic cache backends: similar.
- Evaluation: Lenny does not ship eval logic. The test infrastructure validates the eval result store and the hook surface; eval logic is the deployer's concern.
- Guardrails and content classification: the interceptor chain is tested. The classifier implementations are deployer-supplied.

### 23.3 Future scaling

The five scaling-extension interfaces (`PodRegistry`, `StoreRouter`, `ClusterRegistry`, `CredentialGenerator`, `EventBus`) have v1 stub implementations and well-defined contracts. The test infrastructure parameterizes the contract suites so future implementations (`PostgresPodRegistry`, multi-shard `StoreRouter`, multi-cluster `ClusterRegistry`) can be plugged in without rewriting tests.

### 23.4 Custom rules and operator overrides

Bundled alerting rules and recommendation rules come from `pkg/alerting/rules` and `pkg/recommendations/rules`. Operators can override them. The test suite covers both the bundled defaults and the override mechanism, but it does not bake specific custom rules.

### 23.5 Cross-environment delegation

Phase 15 ships basic per-environment rules. Richer controls and runtime-level exceptions are post-V1. The test infrastructure covers the v1 bilateral-declaration contract and leaves room for additional gates.

---

## 24. Load-test platform components

This section catalogues the binaries, terraform modules, and operator runbooks that back load_local tier and the load_cloud tier. It is the operator-facing index; the per-tier scope and cadence live in §12.7 and §12.12.

### 24.1 Binaries

| Binary | Tier | Role | Status |
|:--|:--|:--|:--|
| `cmd/lenny-loadrunner/` | 12 | Long-running agent on each off-cluster runner instance. Receives `RunScenario`, runs `k6`, streams metrics. | Land in Wave 5. |
| `cmd/lenny-loadctl/` | 12 | Control plane HTTP API plus WebSocket plus persistence. Dispatches scenarios, ingests metrics, renders reports. | Land in Wave 6. |
| `pkg/loadreport/` | 12 | HTML report generator. Reads Prometheus snapshot plus k6 JSON, emits a self-contained Plotly.js report. | Land in Wave 6. |
| `pkg/loadrunner/dispatch/` | 12 | Work-dispatch interface plus SQS, Pub/Sub, Service Bus implementations. | Land in Wave 5. |
| `cmd/cloud-metrics-collector/` | 12 | Cloud provider metrics ingestion (CloudWatch, Cloud Monitoring, Azure Monitor) into Prometheus remote-write. | Land in Wave 6. |

All five are build-time tooling. They are not shipped as part of the v1 production install.

### 24.2 Terraform modules

| Path | Provisions | Status |
|:--|:--|:--|
| `deploy/terraform/cloud/aws/loadgen/` | ASG of `c6i.2xlarge`, SQS queue, IAM role, PrivateLink endpoint | Wave 5 |
| `deploy/terraform/cloud/gcp/loadgen/` | MIG of `c2-standard-8`, Pub/Sub topic, service account, Private Service Connect | Wave 5 |
| `deploy/terraform/cloud/azure/loadgen/` | VMSS of `Standard_F8s_v2`, Service Bus queue, managed identity, Azure Private Endpoint | Wave 5 |
| `deploy/terraform/cloud/aws/loadctl/` | ECS Fargate service, ALB, RDS Postgres, Secrets Manager, OIDC trust policy | Wave 6 |
| `deploy/terraform/cloud/gcp/loadctl/` | Cloud Run service, Cloud SQL, Cloud Armor, Secret Manager, serverless VPC connector | Wave 6 |
| `deploy/terraform/cloud/azure/loadctl/` | Container Apps environment, Flexible Server, Key Vault, managed certificate | Wave 6 |

### 24.3 Scripts

| Script | Wave | Idempotent | Destructive |
|:--|:--|:--|:--|
| `scripts/cloud/<p>/up.sh` | (existing) | Yes | No |
| `scripts/cloud/<p>/install-lenny.sh` | 5 | Yes | No |
| `scripts/cloud/<p>/up-loadgen.sh` | 5 | Yes | No |
| `scripts/cloud/<p>/up-loadctl.sh` | 6 | Yes | No |
| `scripts/cloud/<p>/run-load.sh` | 5 (rewritten in 6) | Yes | No |
| `scripts/cloud/<p>/down-loadgen.sh` | 5 | Yes | Yes |
| `scripts/cloud/<p>/down-loadctl.sh` | 6 | Yes | Yes |
| `scripts/cloud/<p>/down.sh` | (existing) | Yes | Yes |

`run-load.sh` performs pre-flight checks (cluster up, chart installed, loadgen pool healthy, loadctl reachable) and triggers a run through the loadctl API. It contains no terraform calls, no helm calls, no chart edits, and no port-forwards.

### 24.4 Recorded decisions

- Load is generated off-cluster from dedicated VMs.
- `run-load.sh` does not provision or destroy infrastructure.
- The cloud-load report is permanent and lives in object storage.
- The control plane exposes a public API so AI agents and CI can drive runs.
- `lenny-loadctl` deploys as a managed-container service per cloud (ECS / Cloud Run / Container Apps).
- `lenny-loadrunner` deploys as a per-cloud VM pool (ASG / MIG / VMSS).
- load_local-tier uses a pure-Go driver in `tests/testinfra/loadgen`; k6 stays in load_kind-tier and the load_cloud tier.
- The documentation target for this overhaul is `TESTING.md`. The `/spec` files are untouched.

### 24.5 Operator runbooks

Operator runbooks for the load-test platform live alongside Lenny's other runbooks at `docs/runbooks/`. Waves 5 and 6 land:

- `docs/runbooks/load-test-runner-pool-unhealthy.md`
- `docs/runbooks/load-test-control-plane-unavailable.md`
- `docs/runbooks/load-test-report-generation-failed.md`
- `docs/runbooks/load-test-baseline-update.md`

### 24.6 Status

The load-test platform is delivered in two waves:

- Wave 5: `lenny-loadrunner` binary, `loadgen/` terraform per cloud, `install-lenny.sh`, `up-loadgen.sh`, `down-loadgen.sh`, and the rewritten `run-load.sh`. After Wave 5, runs are driven through the existing harness against the new runner pool.
- Wave 6: `lenny-loadctl` binary, `pkg/loadreport`, `cloud-metrics-collector`, `loadctl/` terraform per cloud, `up-loadctl.sh`, `down-loadctl.sh`. After Wave 6, the API surface and HTML report supersede the harness.

Until Wave 6 ships, the API surface in §12.12 and the topology diagrams in §10 describe the target state; the live behaviour matches the wave-5 envelope.

---

**End of plan.**
