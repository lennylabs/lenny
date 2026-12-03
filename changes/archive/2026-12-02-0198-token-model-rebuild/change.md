# Rebuild of the token rules model

Status: `Cancelled`, revision 1, 2026-12-02. Program: [v1](../../programs/v1.md), proposed.

## Problem

`tests/formal/tokens` is an Alloy model of the rules that issue, narrow, delegate, impersonate, and revoke bearer tokens. Change 0165 built it against the rules of change 0164, as its README states. Change 0167 then changed several of those rules: a playground bearer records its pasted subject as parent, an impersonation bearer expires with the caller's bearer and its row names that bearer, a revocation request accepts a root without an `issued_tokens` row, and a child is bounded by its delegator. The 0167 copy of the model was never committed. Archived change 0168 ([`changes/archive/2026-11-24-0168-token-fixes/`](../2026-11-24-0168-token-fixes/change.md)) then landed F1 (TOKX-I22), TOKX-I20, F2 (TOKX-I19), and FM-16 in the specification commits `f0dcf5b8a` and `268d73131`, and none of them was modelled. The model therefore no longer describes the rules as built, and "Formal models first" in `.claude/rules/working-practices.md` cannot be met by a change that edits a token rule until it does.

Four changes need the rebuilt model: [0196](../../0196-playground-out-of-core/change.md) removes the playground's mint from it (0196.S1); [0195](../../0195-retire-lenny-ops/change.md) adds `tokens_not_before` (O25) and the account scope ceiling with the impersonation bearer's effective scope (O29); and 0142 and 0149 edit rules it describes, which review 1's question Q8 (a) asks to follow the rebuild. The owner moved the rebuild out of 0196 into this change on 2026-12-02 ([0196 decision 19](../../0196-playground-out-of-core/decisions.md), O17 (a)).

## Scope

- The rebuild of `tests/formal/tokens` and its README to the token rules as built: the rules of change 0167 with the rotation edge of 0164 decision 10 (`RotEdge`), and the 0168 fixes, with upstream ID-token roots and Lenny-issued roots as separate kinds.
- The `_edge` checks that 0196 "WP-8" lists, written where the model lacks them.
- The base-scope runs of the rebuilt model, recorded with their verdicts.

Out of scope: the rules that 0195, 0196, 0142, and 0149 add or remove, which each change writes on top of the rebuilt model; `tests/formal/tokenconcurrency`, which already describes the rules as built under the variant `TF` (change 0168); and the generated property tests of `tests/component/tokenproperties`, which follow the model.

## Terms

| Term | Meaning |
| :-- | :-- |
| Rules as built | The token rules of §13.3 and §10.2 as the specification states them after changes 0167 and 0168, and as the Token Service implements them. |
| `RotEdge` | The model's rotation-lineage variant for 0164 decision 10, under which a rotation records an edge to the token it replaces. |
| Base scope | The default scope of each command in `tokens.als`, as against the large-scope `L_` commands. |

## High-level design

The model is brought up to the specification as it stands, rule by rule, each with the section that states it. Each property the model checks is run at the base scope; a run that finds a counterexample in a rule the owner has not already decided becomes an open decision of this change. The large-scope commands are listed for the owner's other machine.

## Requirements

None. The change edits a design check, which no tier of `lenny-test` runs, and no product code or specification text.

## Current state

- `tests/formal/tokens/tokens.als` and its README describe the rules of change 0164 and the owner's answers SM-9 to SM-11 of 2026-11-20, as the README states.
- The README lists the rules that change 0167 changed after the model ran.
- `tests/formal/tokens/run.sh` runs Alloy 6 in a container with no network.

## Detailed design

### TM-1 The rules the rebuild encodes

The rebuild encodes each rule that change 0167 changed, with the rotation edge of 0164 decision 10, and the 0168 fixes F1 (TOKX-I22), TOKX-I20, F2 (TOKX-I19), and FM-16, each cited to the section of §13.3 or §10.2 that states it. Upstream ID-token roots, which carry no `issued_tokens` row, and Lenny-issued roots are separate kinds. The README's predicate table, abstraction choices, and property list follow the rebuilt model.

### TM-2 Checks and runs

The rebuild writes the `_edge` checks that 0196 "WP-8" lists where the model lacks them, and runs at the base scope under `RotEdge` every check, scenario, and witness that WP-8 lists for the rerun, with the playground's still in the model, which 0196.S1 then removes. It does not rerun a check whose counterexample the owner has decided (the list in 0196 "WP-8"). The large-scope `L_` commands are listed for the owner's other machine, because 0165 recorded runs of 45 minutes and 48 hours for some of them.

## Specification and non-specification changes

### Specification

None.

### Non-specification changes

- `tests/formal/tokens/tokens.als` and `tests/formal/tokens/README.md` (0198.S1).

## Documentation

None beyond the model's README, which TM-1 updates.

## Tests

The model runs of "Validation owed" in `steps.md`. No test tier runs the model.
