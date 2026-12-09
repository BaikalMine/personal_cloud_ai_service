# R5 rollback without discarding post-upgrade writes

**Prepared and tested, not deployed.** Use a separately identified bridge, not the original R5 binary, to keep a running system's PostgreSQL database at exactly schema 107. No downgrade, migration-ledger edits, database restore, or replay of mining commands is part of this path. This is a Gateway executable, not an OCI image or a Harness/agent rollback.

| Artifact | Verified identity |
| --- | --- |
| Source | Recovery commit `584488d96c6586484c0d5e6dedb80e09ee441299`, subdirectory `recovery/gateway-r5`; same Git tree `c2cd34e636fcefbd19af6dba0de96310e25d4544` as standalone `357af465224c172f8bec6e1eeb43f6026716f545` |
| Bridge | `r5-rollback-bridge-107-v1`, Go 1.26.6 Linux/amd64, CGO disabled |
| Gateway executable SHA-256 | `13f9ccdbb119a5e7d0bf79ed8e51f9168b851287b0f034d726247925e9bc6d32` |

The recovery tree contains the recovered R5 Gateway plus the ordinary-mining no-replay fix and a display-text correction. The builder changes **only** the startup schema checks and adds a read-only command. Both normal and release-validation startup verify the complete ordered migration names/checksums 1–107 and the real claim column (`boolean NOT NULL DEFAULT false`); the bridge does not migrate a 106 database or repair an incompatible one. Existing PostgreSQL release admission locks still apply. The original 106 binary remains unchanged and is expected to reject 107.

## Rebuild and rehearse off production

Use a trusted Go 1.26.6 Linux/amd64 toolchain, Python 3.12+ and a pre-populated, reviewed module cache matching the pinned recovery source. The build refuses downloads. From the integration checkout:

```sh
python3 internal/database/testdata/r5rollback/build.py \
  --repo /path/to/local/recovery-clone --out /fresh/path/bridge --with-test-witness
(cd /fresh/path/bridge && sha256sum -c gateway.sha256)
/fresh/path/bridge/gateway -version-json
```

Compare the digest to the independently recorded value above, not just to the file beside the artifact. `--with-test-witness` compiles a separate test binary; **never ship `drill-only/`**. Omit that option for a deployment artifact. Independently building from the standalone recovery Git tree and the published recovery subtree produced byte-identical Gateway executables.

For the integration drill, point `TEST_DATABASE_URL` only at a newly provisioned **disposable local PostgreSQL 16** (URI using `postgres://` and literal `127.0.0.1`; test role can create/drop temporary databases). Use the same reviewed Go toolchain; passwords belong in the local test environment. The test allocates its own randomly named database, not the supplied database, for every schema mutation.

```sh
R5_BRIDGE_DRILL_BUILD=/fresh/path/bridge \
  go test -buildvcs=false -count=1 -v \
  -run '^(TestR5BridgeBinaryPreservesForwardWrites|TestR5CatalogRollbackRequiresDatabaseRestore)$' ./internal/database
```

The binary drill starts at 106 and verifies the bridge refuses without modifying the schema. Forward migration installs 107. The fixture then writes a new user and completed generation, and the forward store durably claims an ordinary mining resume. The actual bridge executable verifies the database. A separate witness built from the **bridge's** store reopens that same database, reads the new user/job/claim, refuses to claim or drop the outstanding start, and writes the synthetic user's email. The forward side reads back the new email and original pending claim. Unknown 108, altered name/checksum, removed claim-column default, and an active runtime release fence all cause rejection. The probe leaves mismatched histories untouched. The independent stock-R5 test checks refusal of 107 and successful operation only after restoring an actual quiescent pre-upgrade database clone. Such a restore lost the test's post-upgrade write, as expected.

## Operational boundary

1. Before deployment, build and verify a separately named **bridge image** with the correct R5 runtime libraries, frontend assets, entry point and health check. Retain the original R5 and forward images, backups/PITR, and matching immutable configurations. A bare executable does not prove that the image, orchestrator, local agents, or GPU hardware have been validated.
2. Before switching, stop intake and freeze all writers, including background workers, peer Gateways and external service writers. Use the existing release controller to quiesce connections. Independently inventory pending, uncertain and forward-only jobs and external executor receipts. Wait for, reconcile, or deliberately quarantine incompatible work; do not clear a lease, infer completion from an idle GPU, or reissue Start. Stop if that cannot be established. Same schema does not imply a compatible active workflow, feature flag, encryption key, spool format or agent protocol. Disable forward-only features and preserve the matching media/content keys and volumes.
3. Rehearse on an isolated **current** database clone with no upstream services or external effects. With its ordinary runtime fence open, the verified binary's `-rollback-schema-check` reads `DATABASE_URL` and outputs `{"ready":true,"schema":107}` on success, without bootstrap, migration or worker startup. It is intentionally denied under an active release fence. Use the controller's existing **credentialed validation window** for the validation application; never lift a live fence merely to make the standalone probe pass. Check representative completed artifacts, current writes, and outstanding claims after this rehearsal. This drill did not run the full daemon or physical agents.
4. An authorized cutover uses the orchestrator and release controller, with a single writer generation on the **existing 107 database**. Keep intake frozen until the bridge build identity, release epoch, schema, preserved writes and pending-work ownership are confirmed. If any gate fails, remain fenced; do not silently substitute vanilla R5 or restore an older database after traffic has resumed. Restoring to 106 remains a separate disaster-recovery path, requiring a write-loss/replay decision and separate validation.
