# Steps: 0198 Rebuild of the token rules model

## Validation owed

- **The runs.** 0198.S1 runs each check, scenario, and witness of TM-2 under the workstation lock with the defaults of the model's `run.sh` and stops a run at one hour, under "The owner's workstation" in `.claude/rules/working-practices.md`. The step's digest names each run with its command, its scope, its time, and its verdict. A counterexample in a rule the owner has not decided becomes an open decision of this change, and the changes that wait on this step (0195, 0196, 0142, and 0149) are told of it.

## Steps

### 0198.S1 Rebuild the token rules model
- status: Cancelled
- aliases: [TM-1, TM-2]
- lanes: [code]
- depends-on: []

TM-1 and TM-2 of `change.md`. The step rebuilds `tests/formal/tokens/tokens.als` and its README to the token rules as built, writes the `_edge` checks of 0196 "WP-8" that the model lacks, and runs the checks of "Validation owed". It changes no product code and no specification text.
