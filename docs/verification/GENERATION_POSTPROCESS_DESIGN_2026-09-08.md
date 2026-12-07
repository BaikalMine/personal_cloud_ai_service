# F09 Independent Postprocessing

## Status And Boundary

The initial increment implements the pure workload planner, an allowlisted ComfyUI
graph builder and installed-schema checks. The subsequent source-admission increment
is documented in `GENERATION_POSTPROCESS_SOURCE_2026-09-08.md`; persistence and
quota classification are in `GENERATION_POSTPROCESS_RECEIPTS_2026-09-08.md`
(migration 80). The authenticated gateway quote producer is described in
`GENERATION_POSTPROCESS_QUOTES_2026-09-08.md`; it connects decoded sources,
operation planning, live schemas and component observations to receipt storage.
`GENERATION_POSTPROCESS_INPUTS_2026-09-08.md` adds the accepted-child preparation
with tracked per-attempt uploads and full readback. The common submission,
execution snapshot, recovery and final-output selection are now connected in
`GENERATION_POSTPROCESS_DISPATCH_2026-09-08.md`. Quote/status/discard HTTP endpoints
are verified in `GENERATION_POSTPROCESS_QUOTE_API_2026-09-08.md`; typed gallery,
task/history and passport projections are verified in
`GENERATION_POSTPROCESS_VIEWS_2026-09-08.md` (migration 82 preserves library
provenance after child deletion). It is NOT yet an available execution action:
explicit HTTP confirmation/publication and the Improve Result dialog remain.
The atomic store publication operation is verified in
`GENERATION_POSTPROCESS_PUBLICATION_2026-09-08.md`; HTTP and background recovery
do not call it yet.
Full F09 remains open under
`GENERATION_REPRODUCIBILITY_DESIGN_2026-09-07.md`.

The builder cannot accept a prompt, seed, model family, arbitrary graph or an
absolute/remote source path. It has no sampler or latent/model loader. It consumes
server-verified source facts, explicit operation options and owned namespaced
file references (logical names at quote time, separately verified runtime paths).
`preparePostprocessSource` now produces those facts
through `mediaprobe.Decode`; tracked upload preparation joins common submission
and distinct content-event and encrypted library projections. Do
not populate `DecodeVerified` or `ConstantFrameRate` from client input or the
metadata-only `mediaprobe.Measurement`.

## Observed Installed Contract

On 2026-09-08, read-only GETs of the local ComfyUI `object_info/<class>` confirmed
these ten classes. No upload or prompt was sent, and no GPU operation ran.

| Purpose | Classes | Required behavior |
| --- | --- | --- |
| Source image/reference | LoadImage | Existing Gateway-owned input namespace only |
| Source video | VHS_LoadVideo | `format=None`, `force_rate=0`, no crop, no skipped/selected frames, no frame cap, no VAE |
| Color | LCColorMatch | Explicit separate image reference, `adain` or `mean_std`, strength `(0,1]`, explicit skin protection 0.5 |
| Interpolation | RIFE VFI | Multiplier 2/3/4, fixed float32, batch 1, no compile, checkpoint from allowlist AND later installed-file gate |
| Final frame interval | ImageFromBatch, RepeatImageBatch, ImageBatch | Preserve the final original frame's complete duration after RIFE |
| Upscale | RTXVideoSuperResolution | `target dimensions` with both sides explicitly divisible by 8 |
| Output image | SaveImage | Dedicated derived-output prefix attached by common submit path |
| Output video | VHS_VideoCombine | H.264/MP4, yuv420p, CRF19, source audio, no loop/pingpong, no trim-to-audio |

Read-only local source inspection additionally found:

- RTX rounds even explicit dimensions to multiples of 8. The planner rejects
  other targets instead of silently accepting a different resolution.
- RIFE's generic frame loop returns `(N-1)*M+1` frames. The graph extracts that
  last sample and appends `M-1` copies, resulting in exactly `N*M` intended frames
  at `FPS*M`. The repeated tail is recorded separately, not called interpolation.
- VHS places H.264 encoder widgets in `input.required.format[1].formats`, not the
  ordinary required input map. The shared schema reader now retains that metadata
  only for VHS_VideoCombine; the postprocess builder verifies its fixed values.
- LCColorMatch is itself an output node. Integration must select the intended
  save sink (`6`) for the derived result and not promote intermediate previews.

The main output graph is color -> RIFE -> final-sample hold -> RTX -> save, with
unselected operations absent. Image-only graphs omit every video/temporal node.
The source audio is connected from VHS_LoadVideo output 2 to VideoCombine audio.
This proves the graph request, not a bit-identical soundtrack or runtime result.

Checkpoint choices exposed by RIFE are NOT proof of installed model files;
some node distributions download missing files on use. The actual configured
checkpoint file must be observed before admission. No automatic download is
authorized by this implementation.

## Planning Limits

Current fixed, versioned limits are conservative workload guards, not a VRAM or
runtime guarantee. The quote must expose them before confirmation, and resource
admission remains the existing durable GPU coordinator.

- Verified opaque, unrotated, square-pixel decoded frames; no fabricated facts.
- Source sides 64..4096 and at most 16,000,000 pixels.
- Target at least source size, no more than 2x each side, at most 4096 per side
  and 16,000,000 pixels. Aspect deviation is limited to 8-pixel rounding error.
- Single-frame images only. Videos need 2..450 verified frames, constant cadence,
  source FPS 1..60, duration <=30 seconds and target FPS <=120.
- H.264 needs even output dimensions, even for color-only/interpolation-only work.
- At most 200,000,000 output pixel-frames and 8 GiB estimated retained RGB float32
  working tensors. Accounting includes color/source batches, conservative RIFE
  buffers, padded output, tail copies and upscale output.
- Rational FPS is retained as numerator/denominator; only the ComfyUI numeric
  input uses a floating-point conversion. Integer/NaN/Inf bounds are checked before
  multiplication. Unused or no-op options are rejected.

The separately authorized color reference must also be fully decoded, a single
opaque normal-orientation image, and at most 16 MP before reaching the builder.
The planner reserves that full reference size conservatively in color workloads.
Neither namespace membership nor a filename proves this condition.

## Required Integration

The [quote HTTP API](GENERATION_POSTPROCESS_QUOTE_API_2026-09-08.md) now exposes
bounded preparation, owner-scoped read-only status and cancellation fences.
Typed result/task/history projections and atomic quota/publication are verified.
The [confirmation/recovery/dialog integration](GENERATION_POSTPROCESS_CONFIRMATION_UI_2026-09-09.md)
now connects explicit HTTP consent to that Store operation and the existing
dispatcher. Real installed-runtime/audio acceptance and rollout remain open.

1. The bounded native full-decode admission path for private retained media is
   implemented by `GENERATION_POSTPROCESS_SOURCE_2026-09-08.md`.
   Verify frame count, per-frame geometry/cadence, display geometry, alpha policy,
   decode errors and limits. Bind all observations to the original bytes' SHA-256.
   The existing gallery probe reads stream metadata only and stays labelled
   that way. Define conservative unavailable states for formats not verifiable.
2. Resolve the exact owner-scoped source media ID and parent job ID, not the
   latest output of a prompt. Keep IDs/hashes after deletion; reject new work on
   a hidden, expired, unavailable or foreign source. The color reference needs
   independent ownership/retention/hash checks. Preserve the original media.
3. Materialize authorized bytes in the existing user's ComfyUI input namespace.
   Persist original and materialized identities. Recheck immutable bytes and
   installed files before send. A stale filename is not adequate validation.
4. Introduce an encrypted, versioned postprocess payload and persistent child
   lineage/receipt state. The quote binds user, exact sources/hashes, options,
   decode evidence, graph/schema/component digests, quota cost and expiry.
   Confirmation drift requires a new explicit confirmation.
5. Reuse the durable receipt/fence pattern from generation-repeat, with a distinct
   purpose. Status lookup after an uncertain POST resumes the existing child;
   cancelling the quote fences delayed submission. Parent/child deletion cannot
   erase receipt identity and permit duplicate execution.
6. Each child reserves its own quota, commits on acknowledged/recovered dispatch
   and releases on confirmed pre-submit failure/cancellation. Fresh user/service
   and media-type rights are checked both before acceptance and before dispatch.
   Do not bypass quota by classifying postprocessing as a gallery mutation.
7. Extend the existing generation dispatcher with preparation for this payload;
   retain its queue claim, cancellation, mining lease, GPU admission, uncertain
   response recovery and atomic pre-network execution snapshot. Do not fork a
   second submission/recovery implementation. Branch preparation, not transport.
8. Project source/child lineage and requested targets in tasks, gallery and the
   passport. Reconcile the intended output sink only. Measure completed files
   independently, show mismatch/unavailable states, and never relabel requested
   dimensions/FPS as observed facts.
9. Add the Improve Result dialog with compatible operations, separate color
   reference, exact-size controls, rational target FPS, workload/own quota quote,
   explicit confirm and recoverable status. No control until end-to-end admission
   is ready. Preserve D05 viewer/reuse/compare behavior and its access checks.

## Acceptance Still Required

- Actual PNG/JPEG/WebP/MP4/WebM sources as supported, full decode, malformed and
  truncated files, alpha/rotation/SAR/cadence changes, bounded time/memory and
  unchanged original bytes. Conservative unsupported cases must be explicit.
- Temporary PostgreSQL tests of source deletion/rights/expiry, child lineage,
  receipt retry/fence, independent quota reserve/commit/release, cancellation,
  restart, unknown submission and exactly one outbound prompt.
- Fake ComfyUI verifies the exact allowlisted outgoing graph and encrypted
  pre-network evidence. Verify source identity after an upload/restart, not only
  a graph filename. Ensure no diffusion sampler/model loader can enter the graph.
- Controlled real output acceptance for each installed operation, including
  rational FPS, held tail, source audio, exact coded dimensions and target vs
  measured mismatch handling. GPU acceptance needs the established explicit
  maintenance/release gate, not implied permission from these schema GETs.
- Both themes, keyboard and 320/390/768/1440/1920 layouts, loss/retry/cancel flows,
  Chromium/Firefox/WebKit and common task/repeat/permission regression.

## This Increment's Tests

`generation_postprocess_plan_test.go` covers invalid/overflowing/nonfinite values,
no-ops, unsupported source geometry/cadence, independent pixel-frame/tensor bounds,
all temporal multipliers, exact-size graph, final-frame hold, audio wiring,
foreign/annotated paths, missing nodes/inputs/options and encoder drift.

`generation_postprocess_installed_test.go` validates format-metadata parsing and
offers an opt-in installed-schema test via `GATEWAY_POSTPROCESS_SCHEMA_URL`.
That test only GETs the ten allowlisted classes; its source names are synthetic,
and it never uploads them or submits any prompt. Passing it does not prove model
file availability, GPU execution, actual output geometry or audio preservation.

Local verification completed on 2026-09-08:

- Full uncached `go test -p 1 -count=1 ./...` passed with an isolated PostgreSQL16
  tmpfs database and the installed-schema opt-in enabled.
- `go vet ./...` passed. After the final empty-choice guard, targeted postprocess,
  Comfy prompt/schema and workflow compatibility tests passed again, including
  the ten live schema GETs.
- Formatting and tracked whitespace checks passed. There was no UI change and
  no new browser acceptance claim for this increment.
- The temporary database `gateway-f09-plan-db-20260908` and dedicated network
  `gateway-f09-plan-tests-20260908` were removed after completion. Existing preview
  and production containers were not changed.
