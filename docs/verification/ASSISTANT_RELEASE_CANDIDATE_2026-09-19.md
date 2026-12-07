# Assistant Release Candidate

Status: frozen, built and rehearsed locally on 19 September; subsequently
deployed at 19:48 MSK, with durable mode enabled at 20:01 MSK. See
`ASSISTANT_PRODUCTION_2026-09-19.md` for production evidence and acceptance limits.

## Frozen Artifacts

Directory: `artifacts/production-release-20260919-assistant1/`.
The candidate contains 1121 files, with 44 explicitly selected assistant source
and test paths over the verified UI5 snapshot. The unrelated unresolved-input
storage route is removed only from the release override of `admin.go`; the
working-tree implementation is preserved. Other unfinished storage changes are
not included. Source hashes are checked before building either component.

- Version: `v2026.09.19-assistant.1`.
- Manifest SHA-256:
  `02C16EDD1BED012B7B58C37E9574EA69CF8C461800A7E13CF1FD8337BE51B31A`.
- Gateway: `ai-gateway-ready:20260919-assistant1`, image
  `sha256:07c614845115a6cf74d4b581dd19f09a217e5cbf478181eb9106dc57943d88b3`.
- Executor: `ai-gateway-inference:20260919-assistant1`, image
  `sha256:a95dde393c2a11b355de9e14ab796b400237d4f38815c3ce72149041ebfdb0f2`.
- Both binaries were built offline with Go 1.26.6. Both runtime images use
  `appuser`; the executor image prepares an owned persistent journal directory.

## Actual-Process Acceptance

`TestAssistantModelRolloutActualProcesses` in
`internal/database/assistant_rollout_process_test.go` builds and launches the
actual Gateway and inference-worker entry points with synthetic credentials,
loopback model/Comfy endpoints and an isolated PostgreSQL database.

The test passed once on the working tree and three consecutive times on the
frozen candidate. It proves this specific combined flow:

1. Worker rejects schema 94 without initializing its journal. Gateway upgrades
   the database to schema 95.
2. Real login/session/CSRF routes deny an ungranted model. An administrator grants
   it through the profile form; the user's rendered selector gains the choice
   without exposing the runtime tag.
3. Before the first POST there are no assistant jobs. The HTTP transport withholds
   its first accepted receipt; the client disconnects. The job remains retrievable
   by GET with its selected model. An offline executor holds no GPU reservation.
4. The compatible executor starts the exact selected model once. Revocation
   removes the selector choice but does not release a still-running GPU request.
5. Gateway is killed while the model is running. A database trigger then rejects
   completion writes. The actual executor persists an encrypted receipt and is
   killed before database completion. Its replacement uses the same directory.
6. Gateway restarts with new durable submissions disabled. The completed response
   remains available through repeated authenticated GETs, unchanged and private
   to its owner. New POSTs return 409. There is one model call and one content
   event, no retained GPU work, and the committed receipt is retired.

This extends the earlier fixture-only lost-repeat-receipt test: first acceptance
and both real process restarts are now covered. The model is still synthetic;
this does not prove real-model quality, actual phone behavior or physical mining.

## Container Rehearsal

`rehearse.ps1` uses the previously verified read-only database dump on tmpfs with
Docker networking disabled. It publishes no ports and uses no production secret.
Gateway runs in restore-drill mode; before starting the executor the script
requires zero pending assistant/inference work in the clone.

Verified: schema 94 refusal by the new executor; Gateway migration to 95; protocol
2/model-access capability 1; a writable dedicated journal volume as `appuser`
with read-only root filesystem and no capabilities; two executor instances using
the same volume; hashes of five served frontend assets matching the manifest.

### Rollback Finding and Resolution

The first old-image rollback rehearsal failed. Original UI5 correctly refuses
schema 95 with `database schema version 95 is newer than this binary`. Returning
to its original image after migration is therefore not a valid rollback plan.

A separate compatibility rollback was frozen from UI5 with only the migration
catalog and migration-95 definition added. It contains no new assistant behavior.

- Tag: `ai-gateway-ready:20260919-ui5-schema95`.
- Version: `v2026.09.19-ui.5-schema95`.
- Image: `sha256:1fd0d8e4ef2ac3ddbac916e932a0d1297553ba47767499445b4d4cf2664549e9`.

The final rehearsal explicitly verifies the original UI5 refusal, starts the
compatible rollback on schema 95, verifies the original UI5 JavaScript hash,
then returns to the new candidate. Counts of users, content events, assistant
jobs and model grants, plus the schema version, remain unchanged throughout.
This is startup/data-count evidence, not a full authenticated old-UI acceptance.

Do not use this rollback while durable work is pending or unconfirmed. First
disable new submissions, drain confirmed work, preserve the database and journal
together, stop all executors, and ensure no unknown execution remains. Never
delete migration 95 or drop its tables to make an older image start.

## Regression Evidence

- All 448 Node tests included in the frozen source passed (`node-tests.log`).
- 36 top-level Gateway tests passed, including assistant permissions/recovery,
  administrator routes, drafts, client cancellation and GPU/mining lease recovery
  (`gateway-tests.jsonl`).
- Full tests for config, domain, promptassistant, inference, inference-worker and
  buildinfo passed against isolated PostgreSQL.
- `startup-rehearsal.json` records the successful final image/volume/rollback run.
  `build-result.json`, `rollback-build-result.json` and both source manifests bind
  the results to the exact images and source snapshots.
- Temporary PostgreSQL instances, rehearsal containers and the labelled rehearsal
  journal volume were removed. Release/rollback images were retained deliberately.

## Remaining Release Gates

- Production preflight, fresh backup/restore rehearsal, compatible worker/journal,
  installed-image/schema/asset checks and mode activation are now complete as
  documented in `ASSISTANT_PRODUCTION_2026-09-19.md`.
- Verify real administrator/user access, model quality/latency, mobile hide/reopen
  and cached-result recovery. Automated production login failed before submitting
  any job; do not treat that attempted smoke as a successful model run.
- Observe real GPU release and mining resumption after confirmed completion.
  Synthetic reservations and startup readiness do not establish this acceptance.

The overall product/redesign plan remains open. This candidate is not evidence
that F04, F06, F14 or D10 are fully complete.
