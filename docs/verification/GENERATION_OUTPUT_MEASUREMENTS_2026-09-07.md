# Completed Output Measurements

Date: 2026-09-07. Server implementation verified locally; not deployed.
This advances F09, not completion of F09/D05 or a production release.

## Contract

- `/generate/jobs/passport?job=ID` now lists retained, owner-matched image/video
  output identities separately from the immutable submission snapshot. Each has
  `measurement_state` (`not_recorded`, `measured`, `unavailable`), an explicit
  measurement URL, expiry and byte size. At most 100 entries are returned and
  `outputs_truncated` discloses a larger set. Listing never runs a native process.
- `GET /generate/jobs/output-measurement?job=ID&media=ID` reads only that job's
  archived output. It does not accept a path, URL, filename, graph or user ID.
  Source identity uses the explicit event/job FK, with prompt-ID fallback only
  for legacy events lacking the FK. A conflicting explicit FK is not ignored.
- The current account, source-type permission, ownership, hidden state and both
  event/media retention dates are checked before native work and before returning
  stored data. Cached measurements do not grant access. Errors have stable codes,
  `private, no-store`, `nosniff` and same-origin resource policy headers.
- The source is decrypted through the existing bounded spool reader. FFprobe
  reads that private file; SHA-256 of its actual bytes is compared with the saved
  archive hash when available. File identity, size and mtime are checked across
  parsing/hashing. Nothing writes to the original media or contacts ComfyUI.
- Migration 78 stores one encrypted measurement per content-media row, bound by
  AEAD additional data to media ID and the actual SHA-256. Size/hash matching is
  required on write/read; deletion of the media cascades to its measurement.
  Old rows are not backfilled with guesses. Cache survives Gateway restart.
  A corrupt measurement is unavailable; it does not hide the execution passport.

## Meaning Of Values

The source is explicitly `completed_file_stream_metadata`. Coded width/height,
codec, sample aspect ratio, stream rotation, stream duration and average frame
rate come from the completed file, not the requested settings. FPS is retained
as a reduced rational (for example `30000/1001`), not rounded to an integer.
Image streams never acquire an artificial FPS or duration from FFprobe defaults.
Missing duration or average FPS stays missing, with an explicit evidence gap.

Width/height are coded pixel dimensions. They are not silently swapped for
rotation or multiplied by sample aspect ratio. Rotation, when reported, is a
separate value; image EXIF presentation and displayed geometry are not measured.
The parser does not decode every frame or verify constant frame rate. It cannot
prove that a malformed/truncated stream is fully playable or that average FPS
describes every interval of a variable-rate video. These limits travel with the
measurement as evidence gaps, not just in this document.

FFprobe's structured stream reader is the underlying metadata mechanism:
[official FFprobe documentation](https://ffmpeg.org/ffprobe.html). The submitted
snapshot and its original `output_measurements_not_recorded` gap remain immutable:
they describe the pre-submit instant, while `outputs` describes retained files
and later observations. An empty list is not proof that no output was generated;
it can also mean outputs are unavailable, hidden, expired or not archived yet.

## Bounds And Failure Behavior

- Linux native parser, already supplied by the Gateway's FFmpeg runtime package.
  Windows-native probing is explicitly unsupported; the production Gateway runs
  in Linux Docker. No agent/ComfyUI setup or restart is required by this code.
- Two in-flight materialize/probe operations per App; no unbounded wait queue.
  Saturation returns 429 with Retry-After. Existing media memory limits also apply.
- 512 MiB maximum input; private spools are closed/removed on success and failure.
  HTTP work budget is 12 seconds; native work/hash budget is eight seconds.
- Native process has five CPU seconds, 768 MiB address space, 128 MiB single
  allocation bound, one decoder thread, one MiB probing and bounded analysis.
  JSON output is at most 16 KiB, diagnostics at most 4 KiB; native diagnostics,
  arbitrary metadata tags and source filenames are never returned.
- Fixed demuxer/codec allowlists for PNG, JPEG, WebP, MP4/MOV and WebM. No network
  protocols, no playlist demuxers, and MOV external data references are disabled.
  Unsupported formats and invalid files remain explicit failures; they do not
  become zero dimensions, a guessed FPS, or a cached success.
- No GPU work/lease, quota reservation/commit, ComfyUI POST or job creation occurs.
  The operation reads an existing result; postprocessing remains a separate task.

## Verification

- Full uncached Go suite with an isolated PostgreSQL passed:
  `go test -p 1 -count=1 ./...`. All runtime edits were included in this run.
- Targeted race run passed for the probe and Gateway output-measurement/passport
  tests. Final additional JPEG/WebP cases also passed in a separate uncached
  `go test -race -count=1 ./internal/mediaprobe` run.
- `go vet ./...` and the CGO-disabled Linux Gateway build passed. Scoped
  `gofmt -l` returned no filenames. PowerShell parsing of `scripts/test.ps1`
  passed; the runner now includes these migration/API and media race checks.
- Real native media: PNG, JPEG, WebP, MP4 with audio and fractional FPS,
  MP4 display rotation, and WebM. Source bytes remain unchanged. Tests also
  cover exact digests, invalid/mismatched formats, symlinks, nonregular/missing
  files, oversized input, cancellation, malformed metadata and unknown FPS.
- PostgreSQL migration from 77 preserves old media, does not invent measurements,
  validates constraints, and cascades measurement deletion with the media.
- HTTP integration measures a real encrypted PNG, verifies actual dimensions and
  digest, then reads the stored measurement with an unusable spool path to prove
  it did not rerun the native process. Ciphertext and AAD identity are checked.
- Owner/job mismatch, stale user context after disable/expiry/permission revoke,
  hidden/expired/deleted output, expired event, archive hash mismatch, corrupt
  cache, bounded admission, slot release and plaintext spool cleanup passed.
  The fixture observed no ComfyUI submission. The ordinary-user permission test
  was corrected during development because the initial fixture used an admin.

All test sessions finished. The temporary `gateway-output-db-20260907` container
and `gateway-output-test-net-20260907` network were removed. The build binary
existed only inside its auto-removed container. Existing module caches and
previews were retained. Production, ComfyUI, agents, GPU and mining were untouched.

No frontend changed. The inspector, responsive library UI, synchronized compare,
standalone postprocessing job/quotas and real GPU/release acceptance remain open.
