---
layout: default
title: "audit-retention-held"
parent: "Runbooks"
triggers:
  - alert: AuditRetentionHeld
    severity: warning
components:
  - audit
symptoms:
  - "the audit retention sweep keeps a tenant's audit rows past the retention window for 24 hours"
  - "lenny_audit_retention_held_rows stays above zero for a tenant"
  - "gdpr.* audit rows remain past audit.gdprRetentionDays"
tags:
  - audit
  - retention
  - compliance
requires:
  - cluster-access
  - admin-api
related:
  - audit-chain-gap
  - audit-pipeline-degraded
  - gateway-clock-drift
---

# audit-retention-held

The audit retention sweep has kept, for one tenant, audit rows that are older than the retention cutoff for at least 24 hours. The cutoff is the current time minus the retention window that `audit.retentionPreset` or `audit.retentionDays` sets. The rows counted are those that are not `gdpr.*` rows, other than the tenant's newest row.

The sweep deletes only a prefix of each tenant's chain, because the chain verifiers check the `prev_hash` links from the tenant's first remaining row that is not a `gdpr.*` row. A row older than the cutoff stays when any row before it in `sequence_number` order is kept, and three conditions keep a row:

- **The SIEM delivery guard.** When `audit.siem.endpoint` is set, the sweep keeps rows that the SIEM forwarder has not acknowledged.
- **A future `created_at`.** A row whose `created_at` lies ahead of the clock is younger than the cutoff for longer than the rows written after it. The `lenny_audit_immutability` trigger refuses a `created_at` more than `audit.maxCreatedAtSkewSeconds` (default 300) seconds ahead of the database clock, so each such hold ends at most that many seconds after the cutoff passes the row's INSERT time.
- **An out-of-order `created_at`.** `created_at` is not monotonic in `sequence_number`: a deferred or buffered write keeps its original timestamp, so a row with an older `created_at` can follow a younger row. The younger row holds the older rows after it until it ages out itself.

The sweep and the forced partition drop also never delete a tenant's newest row, whatever its age, so a tenant with no new event keeps one row past the window. The gauge does not count that row. `gdpr.*` rows after a held row stay past `audit.gdprRetentionDays` for as long as that row is held.

Held rows break nothing: the chain stays verifiable, and no audit data is lost. The alert reports that rows outlive the configured retention window, which matters where a retention policy requires their deletion.

## Trigger

`AuditRetentionHeld` fires when `lenny_audit_retention_held_rows > 0` holds for 24 hours. The chart bundles the rule with `for: 24h`; to change the duration, set `monitoring.alertOverrides.AuditRetentionHeld.for`, for example `for: 72h`, which the chart merges over the bundled rule and leaves its other fields as bundled. The gauge counts only rows older than the cutoff by more than a margin, `audit.maxCreatedAtSkewSeconds` plus the advisory lock's acquire budget (20.168 seconds under the default lock configuration, 320.168 seconds in all with the default skew), because concurrent writers stamp `created_at` before they wait for the lock and leave `created_at` out of order by up to that much; a larger skew widens the margin. The gauge carries the `tenant_id` label of the affected tenant. The gateway replica that runs the leader-elected retention sweep sets it after each sweep of the tenant; a forced partition drop leaves it to the next sweep. A tenant that has never held a row has no series, and a tenant whose count returns to zero, or that the sweep no longer covers, is set to zero once.

A hold by the SIEM delivery guard also fires `AuditPartitionDropBlocked`.

## Diagnosis

Identify the tenant from the alert's `tenant_id` label and the retention window in days from the deployment's `audit.retentionPreset` (`soc2` 365, `fedramp-high` 1095, `hipaa` 2190, `nis2-dora` 1825) or, for `custom`, `audit.retentionDays`. The queries below are read-only. Each starts a short-lived Postgres client pod with the DSN that the chart's `lenny-datastore-conn` Secret holds, because the gateway image carries no Postgres client; any Postgres client that reaches the gateway's database runs the same SQL. Replace `<tenant_id>`, `<retention_days>`, and `<margin_seconds>` in each query; `<margin_seconds>` is `audit.maxCreatedAtSkewSeconds` plus 21, which covers the default lock acquire budget. Each query first sets `app.current_tenant` to the tenant, because row-level security on `audit_log` admits only the rows of the tenant a session names.

### Step 1: List the held rows

<!-- access: kubectl requires=cluster-access -->
```bash
DSN=$(kubectl -n lenny-system get secret lenny-datastore-conn \
  -o jsonpath='{.data.postgres-dsn}' | base64 -d)
kubectl -n lenny-system run -it --rm pg-client --image=postgres:16 --restart=Never -- \
  psql "$DSN" -c \
  "SET app.current_tenant = '<tenant_id>';
   SELECT sequence_number, event_type, created_at
     FROM audit_log
    WHERE tenant_id = '<tenant_id>'
      AND event_type NOT LIKE 'gdpr.%'
      AND created_at < now() - interval '<retention_days> days'
                         - interval '<margin_seconds> seconds'
      AND sequence_number < (SELECT max(sequence_number) FROM audit_log
                              WHERE tenant_id = '<tenant_id>')
    ORDER BY sequence_number
    LIMIT 50"
```

The rows returned are the rows the gauge counts. Note the lowest `sequence_number` among them.

### Step 2: Check the SIEM delivery guard

Skip this step when `audit.siem.endpoint` is not set, because the guard is then inactive.

<!-- access: kubectl requires=cluster-access -->
```bash
kubectl -n lenny-system run -it --rm pg-client --image=postgres:16 --restart=Never -- \
  psql "$DSN" -c \
  "SET app.current_tenant = '<tenant_id>';
   SELECT last_acked_sequence, last_acked_created_at, updated_at
     FROM siem_delivery_state
    WHERE tenant_id = '<tenant_id>'"
```

`last_acked_sequence` is the highest `sequence_number` the SIEM forwarder has had acknowledged for the tenant. When it is below the held rows' sequence numbers, the guard holds them: the forwarder is behind, `AuditPartitionDropBlocked` fires as well, and an `updated_at` that does not advance shows a stalled forwarder. Go to Remediation step 1.

### Step 3: Find the row that holds the others

<!-- access: kubectl requires=cluster-access -->
```bash
kubectl -n lenny-system run -it --rm pg-client --image=postgres:16 --restart=Never -- \
  psql "$DSN" -c \
  "SET app.current_tenant = '<tenant_id>';
   SELECT sequence_number, event_type, created_at,
          created_at > now() AS created_at_in_future,
          created_at + interval '<retention_days> days' - now() AS ages_out_in
     FROM audit_log
    WHERE tenant_id = '<tenant_id>'
      AND event_type NOT LIKE 'gdpr.%'
      AND created_at >= now() - interval '<retention_days> days'
    ORDER BY sequence_number
    LIMIT 1"
```

The row returned is the tenant's first row, in `sequence_number` order, that is younger than the cutoff. When its `sequence_number` is below the held rows' sequence numbers, the prefix rule holds them behind it, and `ages_out_in` is the time until that row passes the cutoff and the next sweep can delete it. Read the cause from the row:

- **A future `created_at`.** `created_at_in_future` is true, or the row's `created_at` lies later than the `created_at` of the held rows after it by no more than `audit.maxCreatedAtSkewSeconds`, which a writer whose clock runs ahead of the database produces. A single hold of this kind ends within `audit.maxCreatedAtSkewSeconds` of the cutoff passing the row's INSERT time, so a gauge that stays above zero for 24 hours from this cause means new holds keep arising: some writer's clock runs ahead of the others. Go to Remediation step 2.
- **An out-of-order `created_at`.** The row's `created_at` lies later than the held rows' by more than `audit.maxCreatedAtSkewSeconds`, such as after a Postgres outage whose deferred writes were reconciled with their original timestamps. The hold ends when the row ages out, after `ages_out_in`. Go to Remediation step 3.

A row whose `created_at` lies further ahead of the current time than `audit.maxCreatedAtSkewSeconds` was not written under the trigger's check, unless the setting was lowered after the row was written. Treat it as described under Escalation.

## Remediation

1. **The SIEM delivery guard holds the rows.** Restore delivery to the SIEM endpoint; the [audit-pipeline-degraded](audit-pipeline-degraded.md) runbook describes how to check that the gateway reaches it. Once `last_acked_sequence` advances past the held rows, the next sweep deletes them. When the unforwarded events can be given up, force the drop instead, which permanently discards every event in the partition that the SIEM has not received:

   <!-- access: lenny-ctl -->
   ```bash
   lenny-ctl audit drop-partition <partition> --force --acknowledge-data-loss
   ```

   The forced drop still deletes only a prefix of the chain and never deletes the tenant's newest row, so rows that the prefix rule holds behind a younger row stay after the drop. The command requires the `platform-admin` role. Success: `AuditPartitionDropBlocked` clears, and the gauge falls to the count of rows the prefix rule still holds, or to zero.

2. **A future `created_at` holds the rows.** No action on the audit rows is needed, because each hold clears within `audit.maxCreatedAtSkewSeconds` of the cutoff passing. When holds keep recurring, compare the clocks of the gateway replicas and the database and correct the one that runs ahead; the [gateway-clock-drift](gateway-clock-drift.md) runbook covers the gateway replicas. Raising `audit.maxCreatedAtSkewSeconds` lengthens how long each such hold can last. Success: the gauge returns to zero at a later sweep.

3. **An out-of-order `created_at` holds the rows.** No action is needed. The held rows are deleted at the first sweep after the holding row ages out, after the `ages_out_in` interval from Step 3. Success: the gauge returns to zero after that sweep.

Do not delete audit rows by hand. A deletion that removes a row between two rows that remain breaks the chain, and the verifiers report the next row `broken`.

## Verification

- `lenny_audit_retention_held_rows{tenant_id="<tenant_id>"}` returns to zero.
- `AuditRetentionHeld` clears, and `AuditPartitionDropBlocked` clears when the guard was the cause.
- The Step 1 query returns no rows.

## Escalation

- Escalate to the on-call platform engineer when the SIEM forwarder does not resume, or when a hold by an out-of-order `created_at` remains after the holding row's `ages_out_in` interval has passed.
- Escalate to the on-call security engineer, and follow [audit-chain-gap](audit-chain-gap.md), when a row's `created_at` lies further ahead of the current time than `audit.maxCreatedAtSkewSeconds`, and the setting was not lowered after the row was written, because the trigger refuses such a row and its presence means the trigger was bypassed.
- Escalate to the data-protection owner before a forced drop of events the SIEM has not received, and when a retention policy requires the deletion of rows that the guard or the prefix rule holds.
