# Steps: 0175 A formal model of the session lifecycle

## Validation owed

None beyond the model's own checks.

## Steps

### 0175.S1 Review and model of the session lifecycle
- status: Landed
- lanes: [non-specification]
- depends-on: []

First moves the rules 0166 adds to the session state machine into 0146, as revisions of SL-8 to SL-12, with a pointer from 0166 to each rule (decision 1). Then reviews the state machine of 0146, writes the properties, builds the model under `tests/formal/`, runs it, and records the results and each confirmed counterexample as an open decision of this change. It starts after branch `change/0166-delegation-primitives` merges into `main` ("Ordering" in `change.md`).

### 0175.S2 The paused-subtree redesign in the records and the model
- status: Building
- lanes: [non-specification]
- depends-on: [0175.S1]
- closes: [SUSP-I1, DTREE-I1, DTREE-I2, DTREE-I3, DTREE-I4, DTREE-I5, TIMEOUT-I1, ADMIT-I1]

Records the owner's answers of 2026-11-28 to open decisions O4 to O10 and to the two adversarial reviews of the redesign under which a paused ancestor binds its whole subtree, as decisions 4 to 15, and applies them to the planned changes they amend: 0146 (revision 25, L49 to L60, settling SL-Q3), 0166 (revision 20, a dated note on decision 13), 0170 (revision 20), 0138 (revision 19), 0135 (revision 35), 0139 (revision 21), and D29 of 0131. Each amended change names in its "Specification changes" the statements of `spec/` the redesign changes, and the digest lists each with the step that carries it; this step edits no `spec/` file and no code, because every step of 0146, 0166, and 0170 is `Planned` and their build steps carry the specification and the code. It updates the model under `tests/formal/sessionlifecycle/` to the redesign, reruns the configurations the workstation explores within one hour, records the results in `change.md` and the model's README, and records counterexample R7 as open decision O11. It closes the issues the decisions settle in the records, files DTREE-I6, SUSP-I2, TIMEOUT-I2 (planned in 0146.S1), and ADMIT-I2, and lists the configurations owed on a larger machine. A second round after the review of the branch revises O11 and raises O12 and O13 here and SL-Q15 to SL-Q18 in 0146, fixes the findings that need no owner decision in the records and the model, reopens ADMIT-I2 for the case SL-Q15 leaves, and adds configurations whose runs wait for the owner's answers, so the configurations run once. A third round records the owner's answers of 2026-11-28 to O11 and O12 as decisions 16 and 17 and to SL-Q15, SL-Q16, and SL-Q18 as L62, L63, and L65 of 0146 (with L61 and L64), applies them to 0146, 0166, 0170, 0138, 0135, and the model, plans ADMIT-I2 and DTREE-I6 in 0146.S1, raises O14 on the scope of decision 16 over a `let_finish` end, and records the owner's answers to O13, O14, and SL-Q17 as decisions 18 and 19 and L66 to L68 of 0146, applied to 0146, 0166, 0122, 0138, 0139, 0135, and the model, with SUSP-I2 planned in 0122.S1.
