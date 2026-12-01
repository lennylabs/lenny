# Steps: 0186 Legal hold and escrow

## Validation owed

- **Each provider's object lock.** Before step 0186.S4 builds a backend's lock, confirm against the provider's current documentation the per-object lock that can be set and cleared (the S3 object-lock legal hold for AWS S3 and MinIO, and the equivalent holds of Google Cloud Storage and Azure Blob Storage), how a bucket is created with locking enabled, how the code reads whether locking is enabled, and which call removes the data of a locked object's version once the lock is cleared. Record the source and the date in the step's digest ("Findings" in `.claude/rules/working-practices.md`). Which local emulators implement the holds is recorded at the same time, and a backend whose emulator does not is tested at the `component` tier only through its fake.
- **AWS run.** Step 0186.S4 runs against an AWS S3 bucket with object lock enabled, as part of the owner's AWS validation of the v1 program ("Working practices during the v1 program" in `changes/programs/v1.md`). The GCS and Azure locks have no live run; the gap is reported in the step's digest.

## Steps

The steps follow the recommended answers to the open decisions. They land before [0128.S4](../0128-forensics-evidence-preservation/steps.md#steps), which edits the same Phase 3.5 and Phase 4 code and builds its security-hold escrow beside this escrow, and before the steps of [0187](../0187-tenant-deletion-completeness/steps.md) that edit the same controller.

### 0186.S1 The override's refusal code and a hold set during deletion
- status: Planned
- aliases: [LH-1, LH-2]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.8.48, F-12.8.50]

LH-1 and LH-2 of `change.md`. First the specification: the tenant-scope override paragraph, **Legal hold interaction during deletion**, the Phase 3.5 and Phase 4 rows, and the `TENANT_NOT_ACTIVE` row of the §15.1 error catalog. Then the code: `forcedelete.go` and its test, the tenant hold lock in the hold-set handlers and in the controller, the Phase 4 entry check and its mark, and the migration for the mark, with the unit, `load_local`, and `chaos` tests of "Tests". Then the override runbook, the error catalog, and the REST page. Waits on open decision O1.

### 0186.S2 Escrow causes and release
- status: Planned
- aliases: [LH-3]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.8.65]

LH-3 of `change.md`. First §12.8 sub-steps 3 and 4 and **Legal hold.**. Then the cause columns and their data migration, `Record`, the migrator's causes, `ReleaseForSession` and `ReleaseForArtifact`, the clear handlers, the escrow-GC retry of a causeless record, and the tests of "Tests". Then the override runbook. Waits on open decision O3.

[0121.S6](../0121-billing-resource-attribution/steps.md#steps) adds `escrow_object_bytes` to the same records and ends the escrow billing at release, so it reads the release that this step defines.

### 0186.S3 The transcript of a held session in the escrow
- status: Planned
- aliases: [LH-4]
- lanes: [specification, code, documentation]
- depends-on: [0186.S2]
- closes: [F-12.8.51 (part)]

LH-4 of `change.md` under open decision O2, option (b). First §12.8 sub-step 3. Then the transcript envelope, its escrow input in `cmd/lenny-gateway/legalholdescrow.go`, and the migrator, with the unit and integration tests of "Tests". Then the override runbook. It closes the transcript half of F-12.8.51; the checkpoint half closes in [0131.S6](../0131-incremental-checkpoint/steps.md#steps) once the owner settles O2. It depends on 0186.S2 because the transcript's escrow record carries the cause that 0186.S2 adds.

### 0186.S4 The object lock on escrow objects
- status: Planned
- aliases: [LH-5]
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-12.8.63]

LH-5 of `change.md`. First §12.8 sub-step 3, §17.9.4, and the §17.6 preflight. Then the lock interface in `pkg/blobstore`, each backend's implementation in its own package, the lock in `blobescrow` on write and its clear on release, the startup check in `cmd/lenny-gateway`, the escrow bucket in the chart's MinIO bucket Job with locking enabled, and the preflight check, with the component, `security`, and `e2e_kind` tests of "Tests". Then the security, multi-tenancy, and configuration pages and the residency runbook. Waits on open decisions O4 and O5 and on "Validation owed".

When 0186.S3 has landed, the transcript's escrow object carries the lock too; when this step lands first, 0186.S3 writes its object through the locking writer.
