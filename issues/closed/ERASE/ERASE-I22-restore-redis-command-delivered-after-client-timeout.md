---
id: ERASE-I22
status: closed
kind: build-gap
severity: low
requirements: []
change: 0176.S6
closed: fixed
closed-by: 0176.S6
---

# A restore's Redis command that reaches Redis after the client's timeout falls outside the fence ordering of 0176 decision 13

## Specification

§12.8 **Lifecycle fence and drain.**, *Periodic writers.*, as change 0176 decision 13 restates it for step 0176.S6: the restore of a per-user quota window writes Redis inside the transaction that holds the user's row under a shared lock, so the erasure's `Start` and `Complete`, which take the row `FOR UPDATE`, wait for the write.

## Evidence

- Recorded in `changes/0176-erasure-waits-for-terminal-pipeline/change.md`, "Limits, and alternatives rejected", by the records step of 0176 decision 13 on 2026-11-29.
- The restore holds the user's row lock until its Redis call returns or the Redis client's timeout ends it. The client can send the command before its timeout and the command can reach Redis after the timeout.

## Gap

A command delivered after the timeout, after `Start` commits, and after the erasure job's `QuotaStore` step deletes the user's counter recreates `t:{tenant}:quota:tokens:{user}:{window}` under the raw user id until the window's TTL. The window needs a network delay longer than the client's timeout plus two Postgres commits.

## Suggested resolution

The owner decides whether the residue is stated as a limit in §12.8 when step 0176.S6 writes it, or closed, for example by a Redis-side guard such as a per-user erasure marker key that the restore's script checks before it writes.

The reviews of step 0176.S6 (2026-11-29) note that the gateway's Redis client keeps the go-redis defaults, which retry a command that fails on the network up to 3 times, so a command can also be sent again after a timeout ended its first attempt, and that the restore script falls back from EVALSHA to EVAL when Redis has lost the script. ERASE-I23 records a second path outside the ordering, in which the Postgres session that holds the user's row ends while the write is in flight, and ERASE-I24 the missing statement of the client's bound.

The owner chose on 2026-11-29 to state the residue as a limit in §12.8 ("EW-15 and EW-16: (a)"), recorded as decision 14 of change 0176; step 0176.S6 writes it in §12.8 *Periodic writers.* and on the security page, naming the Redis client's read timeout and its default of 3 seconds.
