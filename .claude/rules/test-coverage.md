---
paths:
  - "pkg/**"
  - "cmd/**"
  - "sdks/**"
  - "migrations/**"
  - "charts/**"
  - "tests/**"
  - "proposals/**"
  - "docs/**"
---

# Test coverage

Project-wide rules for testing code changes. They apply to every change under `pkg/`, `cmd/`, `sdks/`, `migrations/`, and `charts/`, and to any agent or workflow that writes or modifies code in this repository.

## Top-level principle

Every code change ships with tests across all relevant tiers, not unit tests alone. Tests are first-class artifacts of the spec: each test that verifies a requirement cites it, and every behavioral requirement has at least one test. A change is not done until its relevant tiers run and pass; writing a test without running it does not count.

## The tier model

The suite runs in tiers, each named for what its tests need (`lenny-test --tier <name>`, or a comma-separated list of names; `--changed` selects by git diff). The gates under "Gates" state which tiers run, and `--gate <merge|area|release>` bounds a selection at a gate's tiers. Each tier's tests sit in `tests/<name>/`, except the unit tests, which sit beside the code they test. TESTING.md ("Former tier numbers") maps the numbers the tiers carried before change 0155 to their names; the historical records keep the numbers.

| Tier | Covers |
|:--|:--|
| `static` | `go build`, `go vet`, `golangci-lint`, schema and codegen checks |
| `unit` | pure functions and single types, in-process |
| `component` | one component against a real kube-apiserver (envtest) or a single container |
| `contract` | wire contracts between components (proto, JSONL, HTTP) |
| `integration` | multi-service flows on the compose stack (Postgres, Redis, MinIO) |
| `e2e_kind` | full chart on Kind: pods, NetworkPolicy, admission, mTLS, lifecycle |
| `e2e_cloud` | behaviors Kind cannot reproduce (gVisor nodes, Kata, managed LB, multi-zone) |
| `load_local` | concurrency, ordering, atomicity, and error propagation, in-process |
| `load_kind` | load and SLO cases that need real Kubernetes primitives, on Kind |
| `chaos` | failure injection, partition, fail-open recovery |
| `security` | auth, isolation, network policy, credential handling |
| `conformance` | runtime adapter conformance battery |
| `docs` | doc and runbook consistency (alert-to-runbook resolution, examples) |
| `load_cloud` | sustained cloud-scale load |

## Which tiers a change writes tests for

A change writes tests for every tier whose surface it touches. This list says which tiers' tests a change writes; which tiers run, and what must pass before a merge, is under "Gates" below.

- Pure function, type, or in-process logic: the unit tier, in a `_test.go` file beside the code it tests. No directory under `tests/` holds unit tests.
- Controller, reconciler, or anything reading or writing the kube-apiserver: component tier (envtest).
- A wire contract (a proto message, a JSONL frame, an HTTP request or response, a CRD schema): the contract tier.
- A flow that crosses the gateway, a datastore, or another service: integration tier.
- A cluster behavior (pod lifecycle, NetworkPolicy, admission webhook, mTLS, drain): the e2e_kind tier.
- Concurrency, ordering, atomicity, or rate behavior: the load_local tier, and the load_kind tier when it needs real Kubernetes primitives.
- A failure or recovery path (datastore loss, partition, fail-open, leader failover): the chaos tier.
- Authentication, authorization, tenant isolation, egress, or credential delivery: the security tier.
- A runtime adapter contract: the conformance tier.
- Documentation, alert rules, or runbooks: the docs tier.

A change usually touches several of these. Implement the tests for each tier the change reaches, not only the lowest one.

## Releases and terminal transitions

A change that releases a pod, a slot, a claim, a credential lease, or a queue entry, or that writes a terminal state, tests every path and every state that reaches the release or the write in a table. Its tests inject a fault at each step of each path, run randomized interleavings of the paths under `-race`, include cases with more than one gateway replica, and assert after each case that no pod, slot, claim, credential lease, or queue entry leaked (owner's answer of 2026-11-30).

## Gates

The merge, area, and release gates state which tiers run and what must be green. They replace the tier list above as the statement of what runs before a merge.

| Gate | When | Tiers | Must be green to |
|:--|:--|:--|:--|
| Merge | Every branch, on its head commit, before it merges (v1 program: on a code branch's head, restricted to the static, unit, component, and contract tiers, whose selection stops at the packages that import a changed package directly, before it merges, and with every tier on the head of `main` after merges, in the gate-main workflow, as `.claude/rules/git-workflow.md` "v1 merge policy" states) | static; unit on the changed packages and their importers; component, contract, and integration as `--changed` selects against `main`; the general documentation gates of docs | Merge into `main` |
| Area | Each milestone exit from M3 on | e2e_kind, chaos core, security, conformance, and docs for the area, plus the area's journeys | Close the milestone |
| Release | Before a release, and weekly on `main` | e2e_cloud, load_local, load_kind, load_cloud, chaos in full, and all journeys | Tag a release |

`lenny-test gate` runs the merge gate in one canonical environment, the Linux container it builds from `tests/gate/Dockerfile`, and writes `tests/results/gate-<run>.json` (TESTING.md, "Merge gate"). Only a run in that container yields a merge verdict. `lenny-test gate --here` runs the tiers in the current environment, and outside the gate image (when `LENNY_GATE_IMAGE` is not set, or does not name the image that `tests/gate/Dockerfile` at the commit defines) its verdict is `UNVERIFIED` at best and its exit code is non-zero, with the reason recorded under `gate.unverified`. A run on a tree with uncommitted changes is `UNVERIFIED` at best in the same way. Until the area and release gates have their own commands, run their tiers with `lenny-test --gate area` or `lenny-test --gate release`, which run each of the gate's tiers whole, or with `lenny-test --tier <name>`.

The merge policy:

<!-- SUSPENDED for the v1 program (owner's decision of 2026-11-23, while the owner is the only contributor). Restore the text in this comment, and delete the v1 text that follows it, when the v1 program completes or when a collaborator joins, whichever comes first. The v1 program record (changes/programs/v1.md, "Decisions") lists every suspended block.

1. A branch merges only when the merge-gate verdict for its head commit is `PASS`. The verdict's `trigger.git_revision` is the branch head, its `gate.dirty` is false, and its `gate.integration_merge_base` is the merge base of the head with `main`, as `.claude/rules/git-workflow.md` ("Merge only on a green gate verdict") states. A verdict of `FAIL`, `INCONCLUSIVE`, or `UNVERIFIED` blocks the merge. `UNVERIFIED` means a tier the gate selected did not run, which the verdict names under `gate.not_run`, or that the run cannot stand for the commit, which it explains under `gate.unverified`. The step's digest records the verdict's run identifier. A commit after the verdict needs a new verdict, except a commit that touches only the records `.claude/rules/git-workflow.md` names.
2. `main` stays green. A merge-gate failure on `main` is fixed or reverted before any other branch merges.
-->

1. During the v1 program, a branch merges under the v1 merge policy of `.claude/rules/git-workflow.md`: the records checks and the secret scan for a branch of records and documentation, and, for any other branch, `lenny-test gate --tier static,unit,component,contract --cover` and `lenny-test coverage --diff main --threshold 0.80 --require-gate` on the committed head with `main` merged in, the secret scan, and a targeted run of the tests the branch adds in tiers the gate does not run. When the gate run fails only on tests the branch does not touch, `lenny-test gate --rerun-failed` reruns those tests and, when every rerun passes, records a `PASS` verdict that the coverage check accepts; a merge that relied on it files an issue under the area code of each test that passed in the rerun, naming the test and both runs, or adds the runs to the open issue for that test (change 0172, decision 30). The merge gate runs with every tier, without `--tier`, on the head of `main` after merges, in the workflow `.github/workflows/gate-main.yml` on each push to `main`, and locally until that workflow's first passing run. The run before a milestone is reported complete is a full run (`lenny-test gate --all`), and the workflow's scheduled run, every Monday whether or not a merge landed that week, is a full run, which meets the weekly full run that decision 2 of change 0172 sets. Every other run is the `--changed` selection against the base, as "The gate on `main`" in `.claude/rules/git-workflow.md` states. The workflow's selected runs and full runs queue in separate concurrency groups, and a branch merges only when the latest finished selected run and the latest finished full run of the workflow on `main` passed, or each failure has been fixed or reverted.
2. A finished gate run on `main` that is `FAIL` or `UNVERIFIED` is fixed or reverted before the next merge.
3. A merge-gate failure is never recorded as pre-existing. Recording a failure that also occurs on `main` as pre-existing applies only to tiers outside the merge gate.
4. Only a flaky test enters quarantine: a test that fails and passes on the same commit. A deterministic failure on `main` does not enter quarantine; it is fixed or reverted under rule 2. A quarantined test gets an entry in `tests/flake-budget.yaml` that names its owner and its reason, and its skip carries a reason in the `quarantined:` category. The quarantine has a cap, the `cap` field of that file. When the quarantine is at the cap, a quarantined test is fixed or deleted before another test enters it.

## Documentation checks

A new check of the documentation, the specification, or the records is one of two kinds, and no other:

- **A general gate.** It checks the documentation as a whole against a rule that holds for every page, such as links that resolve, code blocks that parse, runbooks that every alert names, or a page's front matter. The general gates of the docs tier are listed in `gateDocsFiles` in `cmd/lenny-test/cmd_gate.go`, and the gates of the specification structure run in the structure package of the static tier.
- **A generator check.** It regenerates a file from its source, such as a catalog, an index, or a reference page from the definition blocks, and fails when the committed file differs.

No test matches specification prose. A test does not read a numbered section or a specification page and assert that a phrase, a sentence, or a heading's wording appears there, and it does not assert the wording of a gap record. A requirement is verified by the code that carries it out, and a page's names and values are checked by the documentation gates against the catalogs (`doc-content.md`, "Documentation and the specification"). A test that pins prose fails when the text moves without any defect behind it. The docs-tier reconciliation tests and gap-record tests that match prose today are deleted or replaced area by area, at each area's milestone exit.

## Coverage target

New code carries at least 80% line coverage, measured by `go-cover` (the coverage policy in TESTING.md). The floor applies to new code; refactoring that does not change behavior is not held to it. A reviewer may waive the floor for wiring code, which connects components and decides nothing itself (flag parsing, constructor plumbing, and route registration, for example). The waiver names the code it waives, and the step's digest records it. Before declaring a change done, check the coverage of the lines you changed:

```
lenny-test coverage --diff <base-ref>
```

Coverage is a floor. Cover the empty, error, concurrent, boundary, and spec-named-failure paths as well as the happy path. A high coverage number over happy-path-only tests does not satisfy this rule.

The release gate's weekly run on `main` includes a mutation run (`lenny-test mutation --pkg <path>`) over the critical packages: `pkg/podclaim` (claims), `pkg/admission`, and `pkg/credential`. It reports a mutation score per package and gates nothing. A score that falls is a reason to review that package's tests.

## Test conventions

- Every test that verifies a requirement carries a `// spec:` annotation in its doc comment naming the requirements it verifies, in the form `spec-annotations.md` gives (`// spec: POOL-R5`, or `// spec: §N.M (section heading)` while the page has not landed, as "Transition" in `spec-annotations.md` states). The harness maps tests to requirements through this annotation.
- Every test in the component tier and the tiers after it carries a `// diagnosis:` comment immediately above the function declaration, stating what a failure means. The harness surfaces it in the verdict.
- Name tests for the behavior they check rather than for the function under test alone. A test name carries no section number and no identifier (`spec-annotations.md`).

## How to run

- `lenny-test run --changed` runs the static, unit, component, and contract tiers that your diff reaches, which start no compose stack and no cluster; start here. Its selection stops at the packages that import a changed package directly, as the check before a merge does; `--rdeps-depth -1` walks every dependent, as the gate on `main` does. `--tier <name>[,<name>...]` replaces that set with the tiers it names, such as `--tier static,unit,component,contract,integration` after `lenny-test infra up --profile compose`, and `--gate merge` runs every merge-gate tier the diff reaches.
- `lenny-test run --container` runs the same selection inside the gate image, with the gate's container setup: the Docker socket, the worktree owner's user, and the gate's cache volumes. Use `lenny-test run --since main --container` on a macOS host, where `-race` builds can fail to link against the SDK. The run writes its usual verdict, which is not a merge verdict.
<!-- SUSPENDED for the v1 program (owner's decision of 2026-11-23, while the owner is the only contributor). Restore the text in this comment, and delete the v1 text that follows it, when the v1 program completes or when a collaborator joins, whichever comes first. The v1 program record (changes/programs/v1.md, "Decisions") lists every suspended block.

- `lenny-test gate merge` (or `lenny-test gate`) runs the merge gate on the committed head in the gate container and writes its verdict. Run it before reporting a step done and before a merge.
-->

- `lenny-test gate merge` (or `lenny-test gate`) runs the merge gate on the committed head in the gate container and writes its verdict. `--tier <name>[,<name>...]` restricts it to some of the merge gate's tiers, and `--cover` writes a coverage profile that merges the unit run's profile with the coverage the component and contract runs record of the changed packages, so `lenny-test coverage --diff` counts a changed line that a unit, component, or contract test reaches (change 0181, decision 4). During the v1 program, a code branch runs `lenny-test gate --tier static,unit,component,contract --cover` before it merges, and the gate runs with every tier on the head of `main` after merges.
- `lenny-test gate --rerun-failed` reruns the tests that failed in the latest gate run on the committed head, each three times by default, in the gate container, and records a verdict that names that run. Use it when a gate run fails only on tests the branch does not touch; a failure in a test the branch adds or changes is fixed. Its summary prints a `file:` line for each test that passed in the rerun: file an issue under the test's area code that names the test and both runs, or add the runs to the open issue for that test, as "Flaky tests" in `.claude/rules/working-practices.md` states.
- `lenny-test --tier <name>` runs one tier whole, and a comma-separated list runs several; `--gate <name>` runs a gate's tiers whole; `--pkg <path>` scopes to a package.
- Bring infrastructure up with `lenny-test infra up --profile compose|kind|all` before integration and higher tiers; see the AVAILABLE INFRASTRUCTURE the build loops document for standing clusters and stacks.
- Check the environment before running any tier after the unit tier, and read a failure there as an environment failure until you have ruled that out. The checks are in "Environment preflight" below.
- `lenny-test stress --test <Name> --runs <N>` exercises a flake budget for concurrency-sensitive tests.

## How to apply when editing

1. Identify every tier the change reaches from the table above before writing code.
2. Write the tests for those tiers alongside the code, covering the non-happy paths.
<!-- SUSPENDED for the v1 program (owner's decision of 2026-11-23, while the owner is the only contributor). Restore the text in this comment, and delete the v1 text that follows it, when the v1 program completes or when a collaborator joins, whichever comes first. The v1 program record (changes/programs/v1.md, "Decisions") lists every suspended block.

3. Iterate with `lenny-test run --changed`, then with `--tier` naming each reached tier that needs infrastructure, then commit and run `lenny-test gate merge`; fix the code until the verdict for the head commit is `PASS`.
-->

3. Iterate with `lenny-test run --changed`, then with `--tier` naming each reached tier that needs infrastructure when the change needs it to be confident, then commit, merge `main` into the branch, and run `lenny-test gate --tier static,unit,component,contract --cover` on the committed head; fix the code until it passes. When it fails only on tests the branch does not touch, run `lenny-test gate --rerun-failed` on the same head, and file or update the issue for each test that passed in the rerun. During the v1 program the merge gate also runs with every tier on `main` after the merge.
4. Run `lenny-test coverage --diff main --threshold 0.80 --require-gate`, which reads the profile the gate run of item 3 wrote and refuses when no such run on the head is recorded, when that run did not pass, or when that run left out any of the static, unit, component, and contract tiers, and which accepts a passing `--rerun-failed` run of that gate run on the same head, and raise coverage of changed lines to the target.
5. Add the `// spec:` annotation to every test that verifies a requirement and the `// diagnosis:` comment to the tests of the component tier and the tiers after it.

## Environment preflight

A tier after the unit tier runs against a cluster or a compose stack whose images were built from some earlier revision
of this tree. When the two drift apart the tests fail for reasons that have nothing to do with the change
under test, and the failure looks exactly like a code defect: the container exits immediately, the pod never
reaches Ready, and every `kubectl wait` burns its full timeout. One run spent 1400 seconds waiting on pods
that had already failed 2,741 times because the pod spec rendered a flag the loaded image did not define.
Run these checks first, and when one fails, fix the environment rather than the code.

**1. The images match the renderer.** The pod spec is rendered from the current tree and the image is not.
Any argument the renderer passes that the image's binary does not define makes the container exit
immediately with status 2 from Go's flag package, and the first line of its log names the flag. Compare the
flags the controller's pod-spec renderer emits against the flags the runtime and adapter binaries define, and
rebuild and reload when a flag was added, removed, or renamed since the images were built. A flag rename is
the common case, because it changes both sides and neither fails to compile.

On Kind, re-running `tests/testinfra/kind/install.sh` from the tree under test is the fix. By default it tags
each image with a content tag computed from the image's build inputs, rebuilds and reloads only the images
whose inputs changed, and deploys the content tags, so the chart's Deployments roll onto the new images. A
re-run with no change rebuilds nothing. The cluster still drifts from the tree when it was last installed from
another worktree or revision, with `LENNY_IMAGE_TAG` set, or with `LENNY_SKIP_BUILD=1`, which deploys whatever
the `e2e` alias tag names. To check, compare the tag a Deployment runs, for example
`kubectl -n lenny-system get deploy -o jsonpath='{..image}'`, with the tags the tree computes, which
`go run ./tests/testinfra/kind/imagetag/cmd/image-tags --install-script tests/testinfra/kind/install.sh`
prints. The base images the Dockerfiles name are not hashed, so set `LENNY_FORCE_BUILD=1` after
pulling a newer base image.

**2. The cluster is not carrying wreckage from an earlier run.** Count the agent pods by phase before
starting:

```
kubectl -n lenny-agents get pods --no-headers | awk '{print $3}' | sort | uniq -c | sort -rn
```

Terminal pods are not harmless. A test that waits on a label selector waits on every pod the selector
matches, so a pile of `Error` pods makes each wait run to its timeout. Delete them with
`kubectl -n lenny-agents delete pods --field-selector=status.phase=Failed --wait=false`. An
`ImagePullBackOff` pod usually means a fixture pinned an image digest that was never pushed; delete the pool
that owns it, not only the pod, or the controller recreates it.

**3. The warm pools can actually reach Ready.** A pool whose `READY` column is zero while its desired count
is not will recreate a failing pod indefinitely, so the pile in check 2 rebuilds itself. Read the pool list
and, for any pool at zero ready, read one of its pods' logs before running anything.

**4. No orphaned test infrastructure is still running.** An envtest run killed part-way leaves its etcd and
kube-apiserver behind, holding memory and ports. Any such process reparented to init (`ppid` of 1) is
orphaned; reap them with `pkill -f kubebuilder-envtest` before starting, and again after each
component-tier package.

**5. The failure you are looking at is yours.** Before treating a failure in a tier after the unit tier as a defect in the
change, confirm the same tier fails on a clean checkout of the merge base. For a tier outside the merge
gate, a failure that predates the change is a pre-existing condition to record, not work for this step, and
rebuilding a landed step to make somebody else's broken fixture pass is how a step enters a loop it cannot
leave. For a tier inside the merge gate, the failure is on `main`, and it is fixed or reverted on `main`
before other branches merge (see "Gates").

**6. A test that creates cluster-scoped state sweeps it at START, not only at exit.** `t.Cleanup` does not
run when the process is killed, and between the harness watchdog, the wall-clock timeout around a tier, and
an interrupted run, that happens routinely. A fixture that mints a unique name per run — which it must when
the name is a database primary key and a soft-deleted row keeps it occupied — therefore does not leak a name
the next run reclaims by reusing it. It leaks a whole object nothing will ever collect, once per killed run.
Three such pools had accumulated on the long-lived e2e cluster before anyone noticed, each holding a warm
member that could never become Ready.

The leak is not inert. Any pod it leaves carries the platform's `lenny.dev/managed=true` label, so every
later test that waits on that label waits on the wreckage until the wait times out. Exit-time cleanup stays,
because it keeps a passing run tidy, but it cannot be the only cleanup. Give the fixture a start-time sweep
that lists objects matching its own prefix or its own label, deletes every one that is not this run's, and
logs what it reclaimed. Make it best-effort and never fatal: a sweep failure must not fail a run whose own
subject is intact. The pattern is a helper called at the top of the test that lists the objects carrying
the fixture's name prefix or label, skips the ones this run created, deletes the rest, and logs each deletion
without failing the test when the sweep itself errors.

**7. Every image the environment needs can be built or pulled.** An image a fixture pulls from a public
registry can disappear upstream, and a cluster or a Docker host that still caches it hides the loss until a
fresh environment fails to install with `ImagePullBackOff` or `pull access denied`. MinIO is the known case:
the community `minio/minio` and `minio/mc` images are no longer distributed, so the fixtures and the chart
defaults run the maintained forks `pgsty/silo` (server) and `pgsty/mc` (client), each pinned by release tag
and by the digest of its multi-arch index. `tests/testinfra/kind/minioimages.go` holds the references, and
`TestMinIOImagePinsAgree` keeps `install.sh`, the data-store manifests, the compose files,
`containers.StartMinIO`, and the chart defaults on the same references. The Kind install pulls both images on
the host, loads them onto the nodes, and registers each digest-pinned name in the node's containerd, because
the nodes cannot pull. `LENNY_MINIO_IMAGE` points `StartMinIO` at another copy of the server image. Do not
repoint a fixture at a community MinIO image, because none can be pulled. To move to a new release, update
the references in `minioimages.go` and every carrier the test names in the same change.

**8. The shared database is clean and not ahead of the branch.** Parallel worktrees install onto the one
`lenny-e2e` cluster, and each install migrates its Postgres to the installing branch's migrations. A database
another branch migrated further, or one a stopped migrate left dirty, fails or skips every kind-backed test with
no defect in the code under test. `tests/testinfra/kind/install.sh` reads `schema_migrations` before it
migrates and stops, naming the version and the remedy, when the row is dirty or ahead of the branch's highest
migration. It also stops when a migration recorded in the `lenny-e2e-migrations` ConfigMap at or below the
database version differs in name or content from the branch's file of the same number.
`LENNY_SKIP_MIGRATION_GUARD=1` overrides it for deliberate use. Do not edit `schema_migrations` by
hand. The step-back procedure for an ahead database and the reset procedure for a dirty one are in
`tests/testinfra/README.md` under "Shared Kind cluster database", and both run only with the owner's approval
because every worktree tests against the same database.

**9. The host disk has room, so the object store accepts writes.** The Kind nodes run as containers on the
host disk, and the in-cluster MinIO stores objects in an `emptyDir` on that disk. When the host disk is nearly
full, MinIO answers every PUT with `507 Insufficient Storage`. The adapter retries that status silently, the
terminal seal fails inside its short e2e window, and the gateway releases the pod with the failed
disposition. The symptom is far from the cause: a pod that should recycle or hold `reserved` after a session
ends is retired instead, its claim disappears, and a wait on the claim reports an empty phase. Check
`df -h /` before a tier after the unit tier. The usual consumer is the Docker build cache that repeated content-tagged
image builds leave behind; `docker system df` shows it, and `docker builder prune --filter until=12h` frees
the unused part without touching an image a cluster runs.

When a check fails and fixing the environment is out of scope for the work in hand, record the precondition
and skip the affected case with a reason that opens with one of the categories in
`cmd/lenny-test/skipreason`, such as `blocked:`. The static-tier skip-reason classifier refuses any other
reason; `tests/registers/skip-reasons.yaml` is the baseline of older skips that predate the categories, and
it only shrinks. A test skipped with a recorded reason is honest; one that fails for an environmental reason
teaches everyone to ignore red.

## Escape hatches

- A pure refactor with no behavior change does not need new tests and is not held to the new-code coverage target; the existing tests must still pass.
- The e2e_cloud tier and the load_cloud tier require operator-provisioned cloud resources (managed Kubernetes, gVisor nodes, sustained load infrastructure). When those are unavailable locally, implement the tests, state the dependency, and run the tiers that do run locally; do not let the cloud tiers block the rest.
- Generated code (codegen output, mocks) is exercised through the code that uses it; it does not need its own tests.

## Maintenance

When a new tier or a new required-tier mapping surfaces, add it to the table or the selection list. Keep the mappings concrete so an author can decide which tiers a change reaches without re-reading TESTING.md.
