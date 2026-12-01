# Steps: 0184 lenny-ops lock-tier recovery

## Validation owed

- Under open decision O7, option (a), the model of step 0184.S1 runs its configurations before the code of step 0184.S2 is written, and each counterexample becomes an open decision of this change. The runs follow "The owner's workstation" in `.claude/rules/working-practices.md`: one at a time under the lock, 8 workers and a 12 GB heap, and at most one hour each.

## Steps

The steps follow the recommended answers to the open decisions. Under O7, option (b), step 0184.S1 is cancelled; under option (c), it moves after step 0184.S2 and depends on it.

### 0184.S1 Model of the lock-tier recovery
- status: Planned
- lanes: [non-specification]
- depends-on: []
- closes: []

Open decision O7, option (a). Writes the properties of "O7" in `decisions.md` against LT-1 to LT-5 of `change.md`, builds the TLA+ model under `tests/formal/lockrecovery/` with a `run.sh` that pins TLC `v1.7.4` as the other models do, runs its configurations, and records the results, each counterexample as an open decision of this change, and the configurations that need more than an hour for the owner's other machine. The model covers replicas that reach one store, both, or neither; outages of each store in each order; the pass, the bounded commit, the epoch raise, and the shared check; and Tier 2 locks with TTLs, extensions, and releases.

### 0184.S2 Lock-tier recovery
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: [0184.S1]
- closes: [LOPSSVC-I3, LOPSSVC-I4, LOPSSVC-I5, LOPSSVC-I7, F-25.4.36 (part)]

LT-1 to LT-6 of `change.md`, and decision 2. First the specification: the §25.4 statements that "Specification" in `change.md` lists, the row of the §12.4 failure-behavior table, and the gauge in §16.1. Then the code: the migration adding the recovery state to `ops_lock_epoch`; the shared check, the stamp of P, and the Postgres-only path in `pkg/ops/coordination` and `pgstore`; the inline pass with its removal of copies and recorded losers and the return to `none`, in place of `pendingRemovals`; the bounded commit; the epoch raise script in `redisstore` and its retry; the loop that runs the pass only when it is owed (`pkg/ops/opsservice/reconcile.go`, `cmd/lenny-ops/servicebody.go`); and the gauge (`cmd/lenny-ops/locks.go`). The tests of "Tests" in `change.md` at the unit, component, and chaos tiers, with the leak checks, and the randomized interleavings under `-race` in the gate image. Then `docs/operator-guide/agent-operability.md`, `docs/runbooks/ops-lock-split-brain.md`, `docs/runbooks/postgres-failover.md`, and `docs/runbooks/redis-sentinel-failover.md`.

The step closes the step-2 half of F-25.4.36: §25.4 step 2 of the pass takes every active Tier 2 lock. The half on the Redis Cluster durability statement stays open. The step depends on 0184.S1 because the code is written against a model that holds (open decision O7); it waits on open decisions O1 to O6, which shape its design.
