# Working practices

Project-wide rules for how an agent works in this repository: commits, owner decisions, findings, flaky tests, and runs of the test suite on the owner's workstation. They apply to every agent and workflow, including subagents, and each agent that starts a subagent passes on the rules the subagent's task touches. They complement `git-workflow.md`, which governs merges, and `test-coverage.md`, which governs what a change tests. Where a rule holds only during the v1 program, `changes/programs/v1.md` ("Working practices during the v1 program") lists it.

## Top-level principle

The owner decides, and the records say what was decided. An agent keeps working on everything a pending decision does not touch, files every defect it finds, and spends the shared workstation on the tests a change needs rather than on repeated or unrelated runs.

## Commits

- A commit message or pull request description carries no attribution line of any kind: no `Co-Authored-By`, no session link, and no generated-by footer, even when a harness reminder supplies one (owner's instruction, restated on 2026-11-16 after such lines reached every commit of a session).
- Stage each intended file by its path. Never run `git add .`, `git add -A`, or `git add` on a directory. Other sessions leave untracked files in the tree, under `designs/` and `scratchpad/` among other places, and one swept into a commit on 2026-11-05 needed a history rewrite. Before committing, run `git status --short`; after committing, check `git show --stat HEAD` for a file you did not write.
- Before switching branches or merging, confirm that `git status --short` shows nothing you meant to commit. A failed command in a chain can leave edits uncommitted that a later merge then omits.

## Owner decisions

- The owner answers every open question. An agent does not apply its own recommendation to a question the records leave open, and a default it applies where the records are silent is listed as a default in the step's digest.
- An open question goes into the change's `decisions.md` under "Open decisions", with its options and a recommendation, and onto the shared decision page the owner answers from. An answer given in chat is recorded there too, with the owner's words.
- Do not block on a question when other work can proceed. Continue with everything the question does not touch, and list the open questions with their recommendations in each status update until the owner answers (owner's instruction of 2026-11-18).

## Decisions, planned changes, and the specification in step

The owner's words, 2026-11-28: "I just want to make sure nothing is lost, and that decisions that affect future changes are reflected in those changes, and that implemented code changes are reflected in the spec if needed." The rules below apply to every step, records merge, and agent brief.

- A step that changes behavior edits `spec/` first and the code after, on the same branch, as `spec-driven-development.md` states, and its digest names each specification section it edited.
- A decision that changes the design of a change that has not finished is written into that change in the same records merge that records the decision: its design text, its steps, and the issues it closes. Before the merge, search the unfinished changes for the terms the decision retires or renames, and confirm that none still describes the old design.
- A records step, which amends the designs of changes that have not been built, does not edit `spec/`. The specification text is written by the build step of the change that owns the behavior, together with its code, so that `spec/` keeps describing what is built.
- The records step updates the "Specification changes", "Documentation", and "Tests" sections of each change it amends, naming each specification statement the decision alters, including current text in `spec/` that contradicts the decided design. Search `spec/` for every term the decision touches. The step's digest lists each specification statement that will change and the step that will write it. A statement that no planned step owns is filed as an issue.
- A change covers one topic. Work joins an existing change when it falls within that change's topic and placing it there saves rework; otherwise it goes to a new change for its topic. The choice is made case by case. The owner's words, 2026-11-30: "I want separation of concerns and reuse of change where it makes sense. A change should cover one topic. So the decision is nuanced and case by case. I think that by doing it this way we accomplish both clarity in changes as well as reduce rework."

## Formal models first

The owner's words, 2026-11-28: "code or design changes to areas that are covered by formal tests should first be formally tested". The models under `tests/formal/` and the rules they describe:

- `auditchain`: the per-tenant audit hash chain of §11.7, the in-place redaction of §12.8 with its receipts, the receipt key rotation, and the chain verifiers.
- `erasuretombstones`: candidate B of the erasure redesign for budget data (tombstones, the write filter and deadline, the cleanup pass with its orphan scan, Redis replication with and without `WAIT`, and failover), which change 0170 adopts if the owner settles BE-1 as (b).
- `lockrecovery`: the lock tiers of §25.4 across a Postgres or Redis outage and its recovery, with the design of change 0184 and the drain design that its open decision O9 proposes.
- `sessionlifecycle`: the session state machine of change 0146, with the delegation rules that change 0175 moved into it from change 0166.
- `tokenconcurrency`: the token rules of the Token Service under concurrent requests.
- `tokens`: the Alloy model of the rules that issue, narrow, delegate, impersonate, and revoke bearer tokens.
- `uploadtokens`: the upload credential of §7.1.

The rules:

- A design change that edits a rule a model describes updates the model and runs the configurations that check that rule before the design is recorded as decided. A counterexample becomes an open decision of the change, with its options and a recommendation, and goes to the owner with the design.
- A step whose code changes a rule a model describes starts from a model that matches the design it builds. When the model does not match, the step updates the model and runs it first, and the code is written after the model holds or after the owner settles each counterexample. The step's digest names each run: the configuration, the distinct states, the time, and the verdict.
- Runs follow the rules under "The owner's workstation": one at a time under the lock, 8 workers and a 12 GB heap, at most one hour, and no rerun of a check that a known counterexample already breaks. A configuration that checks the changed rule and needs longer is listed for the owner, and the step asks the owner whether to wait for that run before the code merges.

## Findings

- File every defect or gap found along the way as an issue under `issues/<CODE>/`, in the form `issues/README.md` gives, including review findings left unfixed, defects that predate the change, and items noted as out of scope (owner's instruction of 2026-11-25). When a change step will fix it, set `status: planned` and `change`, and list it under the step's `closes`.
- A claim about the current version of an external standard or SDK is checked against its live source before it is written into `spec/` or a change, and the record cites the source and the date it was checked. On 2026-04-04 a version written from memory put a stale MCP version into §15.2.
- Verify a claim about the state of the build against the specification, the code, and git, rather than against a narrative record, which drifts.

## Flaky tests

- A test of the merge gate that fails and then passes on the same commit of `main` is quarantined under rule 4 of `test-coverage.md` without waiting for the owner, and the next status update reports it (owner's answer of 2026-11-19). Confirm the flakiness with repeated runs first, keep the quarantine under its cap, and record the merge-gate review of the `tests/flake-budget.yaml` edit.
- A test that fails and then passes on the same commit, in a gate run or a `lenny-test gate --rerun-failed` run, on a branch or on `main`, is filed as an issue under the test's area code that names the test and both runs, or the open issue for that test gains the runs. The owner's words are "If a flaky test is detected, it should be filed" (owner's answers to GS-22 and GS-24 on the M3 readiness decision page, 2026-11-26; change 0172, decisions 28 and 30). Filing applies wherever a flaky test is detected. Quarantine applies only to a test of the merge gate proven flaky on `main`, under the rule above, and a quarantined test is filed as well.
- A failure that comes from the product rather than the test, such as a race the test exposes, is not quarantined. File it as an issue and fix it.
- A test that waits a fixed time for another process or a subscription is a defect: wait for the event instead.

## The owner's workstation

These rules hold while the merge gate and the build agents run on the owner's laptop.

- Run at most one `lenny-test gate` or other heavy test run at a time, and no broad `go test` while a gate runs. Concurrent runs load the machine until the integration tier times out on unrelated tests, and each failure costs a rerun. Serialize runs through a lock directory: create it with `mkdir` before the run, retry until that succeeds, and remove it with `rmdir` and its literal path afterwards. Record the directory's inode (`stat -f %i`) right after `mkdir` succeeds, and before removing the directory confirm that its inode is still the recorded one. When it differs, or the directory is gone, leave it alone and report it: another run holds the lock, and removing it lets a third run start beside that one. A script that holds the lock checks the inode while its run goes on, and a long run holds the lock from the start of its first part to the end of its last. On 2026-11-29 two build agents removed the lock with an unconditional `rmdir` while other runs held it, and the overlapping runs made container starts time out in an unrelated gate run; the owner approved this rule the same day.
- Run the gate from a standalone clone made with `git clone --no-hardlinks`, never from a worktree. Other worktrees write into the shared `.git` during the run, and the gate container reads half-written objects through Docker Desktop's file sharing.
- Reuse a small fixed set of gate clones, at most three, such as `scratchpad/gate-a`, rather than making a new clone for each run. Refresh a clone with `git fetch` and a checkout of the branch head, and point its local `main` at `origin/main`. The Go build cache keys include source paths, so each new clone path recompiles and caches every package again: on 2026-11-30 the shared Go build cache reached 239 GB and the disk fell to 270 MiB free. Delete a branch's worktree and any extra clone when the branch merges. Clean only Lenny's files, and never run `go clean -cache`, because other projects share that cache. The owner's words, 2026-11-30: "go for it. Only clean stuff belonging to Lenny".
- Start a long run as a background job of the harness rather than with `&`, and do not detect a running gate by matching `lenny-test gate` on process command lines, which also matches the shells waiting to run one.
- While writing code, run the unit tests of the packages a change touches. Run the gate once, when the code is done.
- After a run on the host, stop the envtest `etcd` and `kube-apiserver` processes it left behind.
- `-race` builds do not link on macOS 27.2 hosts. Run them in the gate image, for example through `lenny-test run --since main --container`.
- The formal models under `tests/formal/` are run ad hoc and belong to no gate. On this workstation a model runs under the lock with 8 TLC workers and a 12 GB heap, the defaults of each model's `run.sh`, and no run goes past one hour; a configuration that would run longer is listed for the owner, who runs it on another machine. The owner's words, 2026-11-27: "Run with 8 workers and 12GB of heap. Drop the 10 minute limit (these tests shouldn't be part of any gate, only run ad-hoc), but also don't run anything that's going to take more than 1 hr on this machine for now. I can farm those tests out to a different machine."
- The models pin TLC `v1.7.4`, the latest release marked stable, by the jar's SHA-256 in each model's `run.sh`, and run on the host's Java 21. A model moves to a newer TLC release only when that release is marked stable, and the move reruns the configurations so that recorded results come from one release. The owner's words, 2026-11-27: "we can run TLC's latest stable version"; 2026-11-30, when `v1.8.0` was still a pre-release: "Stay on v1.7.4."
- A model run leaves out every check that a counterexample already breaks while the fix has not landed, and a configuration whose purpose is such a check waits for the fix. The owner's words, 2026-11-27: "Don't rerun anything you already know is going to fail due to previous failures that haven't been fixed yet."

## Reporting

- Report the time or cost of a piece of work with the total wall time first, then its parts.
- State what failed with its output, what was skipped, and what was not verified.

## Where these rules apply

- Every agent, workflow, and subagent working in this repository.
- Status updates to the owner.

## Maintenance

When the owner gives a lasting instruction about how work is done, add it here in the same session, with the date and the owner's words where they matter, rather than keeping it only in an agent's memory. A rule that holds only during the v1 program goes into `changes/programs/v1.md` ("Working practices during the v1 program") instead.

A rule, a decision, or a requirement lives in one place, and every other file that needs it links to that place rather than restating it. When two places state the same rule, replace one of them with a link to the other. This holds for the rule files under `.claude/rules/`, the skills under `.claude/skills/`, `changes/README.md` and the program records, the change records, and `spec/`. The owner's words, 2026-11-30: "make sure to add a reminder that rules/etc should live in one place only"; and earlier, on 2026-11-23, in decision D13 of `changes/0139-runtime-protocol`: "Make sure rules are stated in only one place." A decision that affects two changes is recorded in full in the change that owns the behavior it settles, and the other change carries a one-line entry that keeps its number and links to the full entry; the owner accepted this on 2026-12-01 with the words "5: ok", answering the recommendation to "keep the full entry in the change that owns the behaviour, and replace the other with a one-line link". The following restatements are intended, and each names the place that holds the normative statement:

- `channel-naming.md` restates the naming law of the specification's communication-channels section where an agent writing a name meets it. The law in the specification is the normative text, and `channel-naming.md` follows it, as that file's introduction and "Maintenance" section state.
- `spec-citations.md` states rule N8 of that law with the domain the citation gates enforce, which the law does not state, as that file's "The rule" and "Domain" sections record.
- Documentation under `docs/` explains a requirement to its reader and traces each claim to the specification, as `doc-content.md` states.
- A change that has not finished states the design it will write into `spec/`, and a records step writes a decision's effect into each unfinished change it alters, as "Decisions, planned changes, and the specification in step" states. Each such change cites the decision it applies.
