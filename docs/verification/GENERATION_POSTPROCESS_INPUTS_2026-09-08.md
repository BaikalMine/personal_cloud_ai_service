# F09 Postprocess Input Preparation And Readback

## Scope

The new `preparePostprocessDispatch` joins an accepted postprocess receipt and
the existing generation quota/dispatch claim to source decoding, current schemas,
configured RIFE file checks, tracked input upload and full byte readback. It
returns an allowlisted runtime graph, input observations and sensitivity. It does
NOT yet join the common `/prompt` callback, execution capture or projections.
No HTTP product action is exposed and no actual ComfyUI upload or GPU run occurred.

## Upload And Storage Contract

- Migration 81 adds `generation_postprocess_inputs`, linking each input asset to
  its child job, source position and dispatch token. The shared input disk quota
  and this cleanup hold are committed in the same transaction before transfer.
  Existing generic input uploads use the same quota SQL with unchanged admission
  policy. The DB size ceiling is raised from 320 MiB to 512 MiB to match bounded
  postprocess source admission; ordinary HTTP upload limits are not increased.
- Preparation accepts only an accepted receipt whose child still has its own
  reserved generation quota and current dispatch lease. It checks the encrypted
  payload against the receipt, current owner/service/source permissions, exact
  retained source identities and source expiry. Lease validity is rechecked after
  lock waits. Source sensitivity observations are monotonically retained in the
  receipt, not lost when later preparation stages observe different flags.
- Every source/reference is re-materialized and fully decoded, matching the
  quote's exact identity/hash and admitted frame facts. The private spool is
  hashed again immediately before upload. Source bytes in the archive are never
  edited. Spools and decoder slots are released on all tested success/error paths.
- The live used-node schema digest must still match. RIFE needs a complete,
  current configured-file response and the same file sizes/hashes as the quote.
  No automatic checkpoint download or substitute operation is introduced.
- Local read-only inspection of `C:/Work/ComfyUI/server.py` showed that the
  standard upload endpoint writes the target nonatomically. Therefore each
  dispatch attempt derives its own private input name. Multipart uses
  `overwrite=false`; the Gateway never POSTs again for an already reserved
  attempt. A reclaimed claim gets a distinct name, so a delayed old upload
  cannot overwrite the newer attempt's input.
- Upload names in the encrypted quote are logical references, not a requirement
  to write those paths. Runtime names are derived from owner, child, claim and
  source position. The fixed allowlisted builder regenerates the same operations
  and plan using these verified runtime references. Execution capture must retain
  this mapping and the actual submitted graph separately from the quote digest.
- A successful upload acknowledgment must name exactly the reserved input path
  and `type=input`. Readback then fetches the full `/view` file with only filename,
  subfolder and type, no preview/resize/channel transformation. Size and SHA-256
  must match exactly; reads are bounded to expected bytes plus one. Redirects,
  wrong namespace, changed bytes, oversized/malformed replies and missing files
  cannot become verified input observations.
- Previous copies are read back before reuse. A lost upload response can be
  recovered from matching bytes at the original path without another POST. If
  that path is missing, the same attempt waits; a new claim can allocate a new
  path. Existing successful copies are never rewritten merely because of restart
  or renewed GPU waiting. Permanent 4xx refusals such as HTTP 413 are not classified
  as automatic retries; 408/429 and upstream failures remain temporary errors.

## Cleanup Safety

All new attempts begin with `cleanup_blocked=true`. Only successful exact-byte
verification under a current authorized claim clears it. Uncertain uploads stay
charged to both user and global disk accounting, even after failure or job
deletion; the job FK becomes null without dropping that uncertainty hold.

Verified inputs are excluded from expiry cleanup while their child is active,
or while submission has started without a prompt ID or confirmed rejection.
Once terminal and no longer ambiguous, verified expired copies can enter the
existing exact-hash host cleanup path. Existing non-postprocess inputs retain
their prior behavior.

An unresolved upload is not silently declared absent merely because one HTTP
read returned 404. Automatic reconciliation or an explicit administrator workflow
for permanently unresolved holds is still required before product rollout. This
conservative hold is a safety state, not completed F11 cleanup functionality.

## Verification

Initial targeted native-PNG/PostgreSQL tests passed (gateway 6.023s). The full
uncached Go/PostgreSQL regression then passed with migration 80->81 and disk-quota
coverage (gateway 57.374s, database 18.660s, store 20.642s). The temporary database
was recreated after the not-yet-released migration was refined to admit 512 MiB.

Tests cover real retained PNG decode plus a fake ComfyUI HTTP transport: upload
and untransformed readback, exact runtime graph references, fresh-App reuse, no
duplicate POST for an ambiguous attempt, a new path after claim reclamation,
active-job and unknown-submission cleanup protection, uncertainty surviving job
deletion, wrong upload namespace, readback corruption, stale catalog, cancellation
and rights revocation during upload, quota denial before transfer, a permanent
413 response, retained sensitivity observations, and stale database job payload,
template or lease. The migration test preserves
legacy tracking without inventing links and tests the 512 MiB boundary.

Race tests for `Postprocess|ComfyInput` passed across gateway/store/database
(12.639s/13.037s/4.007s). After the final sensitivity and authoritative-job binding
changes, all gateway postprocess tests passed again with `-race` (15.405s).
`go vet ./...` passed with networking disabled. Final `gofmt -l` returned no
filenames, and the tracked whitespace check passed under the repository's normal
line-ending policy. A transient check with CRLF conversion disabled had reported
existing carriage returns as trailing whitespace; no files were rewritten for it.

All test commands completed. Network inspection showed only the temporary
database attached, then `gateway-f09-input-db-20260908` and
`gateway-f09-input-tests-20260908` were removed. No required process remains live.
No GPU result, runtime-loaded-byte attestation, audio preservation or browser/UI
acceptance is claimed by these tests.

## Remaining Work

The subsequent `GENERATION_POSTPROCESS_DISPATCH_2026-09-08.md` connects preparation
to common submission, GPU/mining admission, fresh final checks, execution evidence,
unknown-response recovery and the content-event projection. Final-output selection
is restricted to sink 6. Typed gallery variants and independent verification of
the actual transformed output are still required.

Then add bounded quote/confirm/recovery/cleanup APIs and UI, reconcile unresolved
input holds, and perform real GPU/audio/browser/user/release acceptance. F09 and
the full roadmap/redesign goal remain active. Production, previews and ComfyUI
startup configuration are unchanged.
