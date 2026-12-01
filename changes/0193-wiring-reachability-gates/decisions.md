# Decisions: 0193 Wiring reachability gates

## Open decisions

Raised on 2026-11-30 when the change was created. Each entry states the question, the options, and a recommendation. The design text of `change.md` follows the recommendations and names the edits each other option would make.

- **O1. What the seeding of G1's register does with findings that no issue or change owns.** The first run over every production package reports today's unreachable declarations. Some belong to code a member change removes, and others have no owner.
  - (a) The seeding step files one issue per page code that owns the packages concerned, listing their declarations, under "Findings" in `.claude/rules/working-practices.md`; each row names its issue as `blocker`, or the member change as `removed-by`. The area's M3 work deletes or wires each declaration. *Recommended*: every row then has an owner the gate can check, and the area that owns the package decides between deletion and wiring with its specification pages in hand.
  - (b) The seeding step deletes each unreachable declaration that no specification section names, and registers only the rest. It shrinks the register at once, and it makes a gate step edit many production packages outside their areas, which the merge-gate review then covers.
  - (c) Rows without an owner carry `triage: <page code>` **[design]**, and only the seeding commit may add such rows. It defers the filing, and the gate needs a rule that tells the seeding commit from a later one.

- **O2. Whether G10 is built now.** The remediation plan rated G10 low, and the reassessment of the plan proposed only an issue for it. The owner's approval of D9 lists it.
  - (a) Build it in step 0193.S4, after G2a, whose type information it reuses. *Recommended*: the owner's approval includes it, it costs one more pass over the loaded packages, and the M3 sequencing step can still place 0193.S4 after the other steps.
  - (b) File it as an issue under `GATE` and cancel step 0193.S4.

- **O3. Where the checks run if they exceed the static lint package's budget.** `tests/static/lint` has a 30-second budget, and G1 parses every production file.
  - (a) The checks go into `tests/static/lint`, and the step that measures one past the budget moves the wiring checks into a new package `tests/static/wiring` **[design]** with its own budget, which adds a row to the static tier's check table in `cmd/lenny-test` and to "Static-tier packages" in `TESTING.md`. *Recommended*: the checks join the package of the related lints, and a new package is added only when a measurement needs it.
  - (b) A new package from the start.
  - (c) The unit tier. It runs only for the packages a diff reaches, so a change that removes the last caller in another package would not run the check.

- **O4. `global.devMode: true` in the e2e overlay.** The overlay runs the gateway in dev mode, which accepts dev-header authentication and keeps production checks off, so the `e2e_kind` tier never runs the authentication an operator deploys.
  - (a) A `gap` row of G6's register, with an issue under `GATE` that the seeding step files for running `e2e_kind` without dev mode. *Recommended*: dev mode switches off behavior that the tier certifies, which is the divergence G6 exists to show, and the issue records the work that ends it.
  - (b) A `harness` row, with the reason that the tier's tests authenticate with dev headers by design.

- **O5. A nightly install with the chart's defaults.** The remediation plan paired G6 with a nightly `e2e_kind` run on the chart's defaults.
  - (a) Not now: the defaults do not install until CHGWPOD-I1 and CHGWPOD-I3 land, so G6's `gap` rows record what blocks such a run, and the seeding step files an issue under `GATE` for the run, which the change that closes the last `gap` row takes. *Recommended*: a run that fails on a known gap every night adds no information while the register states the gap.
  - (b) Add the run now as a nightly lane that is expected to fail, and record its failures.

## Decisions

1. **The change is created.** The owner approved the new single-topic changes of the plan's retirement, of which this is item D9, in the words "D1-D9: ok if you think these don't belong in other existing changes" (owner's answer of 2026-11-30). The placement check found no unfinished change whose topic covers these gates: the step that deletes `gateway-runtime-comms-remediation.md` re-points register blockers and does not build checks, and [0145](../0145-session-isolation/change.md) takes only G2b and G2c, which change with the event set it builds.
