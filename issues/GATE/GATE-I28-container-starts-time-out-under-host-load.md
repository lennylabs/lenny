---
id: GATE-I28
status: open
kind: test-gap
severity: medium
requirements: []
---

# Postgres and MinIO container starts time out in the component tier while another heavy run loads the workstation

## Specification

None: the failures are in the test infrastructure, `tests/testinfra/containers`, under host load. The issue is filed under `GATE`, and it names each test that failed and then passed on the same commit, as "Flaky tests" in `.claude/rules/working-practices.md` requires.

## Evidence

- Gate run `dcb4e5c7f92446bfa2f4de82` (`lenny-test gate --tier static,unit,component,contract --cover`) on `0c4f619b0` of `change/0180.S2-verifiers-after-sweep-and-rotation`, 2026-11-29, failed 36 component tests, each at `StartPostgres` with `wait until ready: "database system is ..."`, or at `StartMinIO` with `wait until ready: context deadline exceeded`. The static, unit, and contract tiers passed.
- `lenny-test gate --rerun-failed` run `42b70c944b68da356ce889e7` on the same commit passed each of the 36 tests 3 of 3 times.
- During gate run `dcb4e5c7f92446bfa2f4de82` a TLC model run of another session (`tests/formal/sessionlifecycle/run.sh`, 8 workers and a 12 GB heap) ran on the workstation without holding `scratchpad/gate.lock`, which the gate run held from 00:50 to 01:19; the lock directory was also removed at 01:45 while the rerun held it.
- The tests:
  - `tests/component/auditstore`: `TestAdminAuditQueryOverPostgres`, `TestARedactedTailRowWithoutAReceiptStillReadsBroken`, `TestARowAppendedAfterARedactedTailRowLinksToItsOriginalHash`, `TestAuditListReadsARedactionCommittedDuringTheQueryWhole`, `TestDeleteByTenantSkipsGDPRAndRetainsReceipts_spec_12_8_line840`, `TestRecordWithAuditChainsAcrossExchanges`, `TestRecordWithAuditRollsBackOnDuplicateJTI`, `TestRecordWithAuditWritesBothRowsAtomically`, `TestRotationWriteBeforeIssueCommitsUnderNextval`, `TestVerifyReadsARedactionCommittedDuringTheReadWhole`.
  - `tests/component/issuedtokencascade`: `TestImpersonationStepFollowsTheStartRecords`, `TestImpersonationStepRollsBackEveryTenantOnFailure`, `TestMutualRevocationRequestsRevokeOnce`, `TestRecordWithAuditRefusesARevokedCaller`, `TestRevokeBySubjectFollowsTheLineage`, `TestRevokeCascadeContract_spec_13_3_603`, `TestRevokingALeakedTokenRevokesTheTokenItsHolderRotatedFromIt`.
  - `tests/component/migrations`: `TestAuditRedactionReceiptsDropFKMigration_spec_12_8`, `TestCoordinationGenerationBaselineMigration_spec_4_2`.
  - `tests/component/opsaudit`: `TestDiagnosticsAuditRateLimit_DropsAreCountedNotChained_spec_25_9_3704`, `TestDiagnosticsAuditReachesDurableChain_spec_25_6_2945`, `TestOpsAuditDurable_CommitsPlatformChain_spec_25_4_22`.
  - `tests/component/rls`: `TestAdminModeRequiredOnPoolTenantAccess`, `TestAdminModeRequiredOnRuntimeTenantAccess`, `TestCheckpointManifestActivePartialIsUnique`, `TestCheckpointManifestIntentRowDefaults`, `TestCheckpointManifestPreventsCrossTenantRead`, `TestCheckpointManifestRejectsAllTenantsSentinelAfterSlotDrop`, `TestCheckpointManifestRequiresTenantContext`, `TestRLSAllTenantsContext`, `TestRLSHardErrorOnMissingContext`, `TestRLSPlatformAdminAllSentinel`, `TestSessionTreeArchiveReplayOrderAndGetByNode`, `TestTenantAccessStoreGrantRevokeUseAdminMode`.
  - `tests/component/stores`: `TestBackupMinIORoundTrip`.
  - `tests/component/tokenproperties`: `TestTokenRulesKeepTheirPropertiesOverGeneratedSequences`.
- GATE-I16 (closed) recorded Postgres start timeouts on the CI runner.

## Gap

A component test that starts Postgres or MinIO fails when the host is loaded by a run outside the lock, and the restricted gate of a branch fails on tests it does not touch.

## Suggested resolution

Hold every heavy run, the formal model runs included, under `scratchpad/gate.lock`, and remove the lock only from the run that created it. Consider a longer readiness wait for the containers of the component tier when the host is loaded.
