# Steps: 0191 Upload and blob routes

## Validation owed

None. Each step's tests run in the tiers that `change.md` lists, and no measurement gates a step.

## Steps

The steps follow the recommended answers to the open decisions. They are independent of each other and of the other member changes, and the M3 sequencing step places them, under open decision O6.

### 0191.S1 Blob read authorization and the reference form
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-15.1.64, F-4.5.23]

UB-1 and UB-2 of `change.md`, under open decisions O1 to O3. First the specification: the §15.1 `GET /v1/blobs/{ref}` row, rule 6 of §10.2 **Session ownership.**, §28.5.3 **`LennyBlobURI` scheme.** with **Immutability guarantee.**, the §8 `artifactRefs` example, and the route table of `spec/interfaces/gateway-seams.md`. Then the code: `handleBlob` and the route comment in `pkg/gateway/uploadhandler`, the served object types, `ParseURI` without the three-segment form in `pkg/blobstore`, and the served OpenAPI document. The unit, security, and contract tests of "Tests" for the blob route. Then `docs/api/rest.md`, `docs/client-guide/streaming.md`, and `docs/reference/adapter-contract.md`.

The step waits on open decisions O1 to O3. Under O2 (a), step 0135.S4 lands after it and adds its output-file object type to the served set.

### 0191.S2 Uploads across replicas
- status: Planned
- lanes: [specification, code, documentation]
- depends-on: []
- closes: [F-7.4.22, F-11.1.12, T-11.1.7]

UB-3 and UB-4 of `change.md`, under open decisions O4 and O5. First the specification: §7.4 **Upload authorization:**, the upload caps of §11.1, the `sessions` column under O4 (b), and the `GWSEAM-CloseUploads` summary. Then the code: the fail-closed post-commit recheck, the migration adding `upload_bytes` with its rollback and test, the conditional update behind a seam operation of the session core, and the removal of `sessionBytes` and `uploadLimiter.closeSession` from `pkg/gateway/uploadhandler`; the chart comments of `gateway.uploadLimits`. The unit, component, and integration tests of "Tests", with the leak checks. Then `docs/api/rest.md` and `docs/operator-guide/configuration.md`.

The step waits on open decisions O4 and O5.
