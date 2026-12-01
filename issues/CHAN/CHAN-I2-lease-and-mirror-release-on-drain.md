---
id: CHAN-I2
status: planned
kind: build-gap
severity: medium
requirements: []
change: 0188.S4
---

# A draining replica does not release coordination leases or mirror rows

## Specification

§28.3 (Registers), register-entry register, `REG-COORDLEASE`: "One holder per tenant and session, on a compare-and-set with a 60 second expiry". No section of §28 or §10.1 states that a draining replica releases the lease or the mirror row.

## Evidence

- Claim register row (`tests/claim-map.json`, retired by 0116.S5): claim "Lease or mirror release on gateway drain", status `ABSENT`, anchor `#register-entry-register`, deferral `R16`.
- Surface recorded on the row: "`cmd/lenny-gateway/runserver.go:213-252` closes stores only".

## Gap

A replica that drains closes its stores and leaves its leases to expire, so a session it held waits up to the lease expiry before another replica can take it.

## Suggested resolution

Step 0188.S4 of [0188](../../changes/0188-coordination-generation-and-fences/change.md) closes it (GC-6, open decision O5): under the recommended option, the holder releases the lease and marks the mirror row released in the transaction of a terminal write, and a draining replica does the same for each session once its barrier checkpoint has ended, before it closes its stores, with §10.1.1, §10.1.7, §28.3, and §29.7 stating it. Under option (c) of O5 the issue closes as declined. The claim-register row deferred the work to step R16 of `gateway-runtime-comms-remediation.md`, which no longer carries it.
