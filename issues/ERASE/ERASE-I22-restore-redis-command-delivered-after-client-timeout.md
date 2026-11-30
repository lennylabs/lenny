---
id: ERASE-I22
status: open
kind: build-gap
severity: low
requirements: []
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
