# AIHUB parity candidate, 2026-09-22

Status: implemented and tested in the workspace; NOT deployed.
Baseline: AIHUB_PARITY_AUDIT_2026-09-22.md and the saved local workflow.
The saved workflow itself was not edited. It is not a pristine RunningHub export.

## Implemented

- GalaxyAce is optional. The builder inserts no LoRA unless selected by the user.
  A regression test covers both absent and explicitly selected GalaxyAce.
- AIHUB video processing runs RTX VSR, then frame interpolation, then NR.
  The legacy GatewayVideoStream class retains its existing order.
- Separate video and carousel NR settings follow the inspected workflow values.
  Video preserves original chroma; carousel uses a 0.6 detail blend and resets
  temporal history between independent photos.
- References are padded to the H3 17n+5 lattice instead of dropping real tail
  frames. Carousel output strips padding before selecting photos.
- The carousel UI count uses real requested frames, not padded frames.
- AIHUB prompt-assistant video context samples at 4 FPS, in timestamped 4x3
  storyboard pages. All selected photos precede the video pages. The legacy
  first-page alias is not sent twice. Limits bound page count and payload size.
- Manifest version 11 requires the new native classes. DLSS strength defaults
  to 1 for the new profile; saved user values remain unchanged.

## Verification

- Go: internal/gateway, internal/promptassistant, internal/thumbnail passed.
- Linux Docker: thumbnail and promptassistant tests passed, including a real
  FFmpeg 30-second storyboard fixture.
- Python: 11 tests passed, including actual FFmpeg I/O, legacy/new processing
  order, temporary-file cleanup, NR blending and reference padding.
- Playwright: 4 tests passed at 390x844 and 1440x900, covering AIHUB mode/audio
  controls and DLSS settings persistence. Screenshots are under the artifact
  folder's ui/test-results directory.
- Real GPU smoke: a 12-frame synthetic video passed VSR 2x, FG 2x and NR;
  two independent photos passed the photo profile. Native probe exit was 0,
  no worker remained and mining was restored. This is NOT a full H3 quality test.

Evidence: artifacts/aihub-parity-candidate-20260922/ (probe-1.result.json,
native-results.json, probe logs, generated MP4 and UI report).

## Remaining Differences / Release Gates

- No ASR yet: storyboard frames do not provide speech or sound understanding.
- No adaptive 8-12 FPS fast-action sampling yet.
- No controlled full H3 A/B comparison with identical inputs and seed yet.
- Carousel dimensions remain user-controlled; automatic first-photo aspect
  selection from the inspected workflow is not implemented.
- Rembg, mask and half-resolution choices remain explicit user settings.
- The local Blueforcer backend does not expose the same photo global-tone
  control as RunningHub. Matching settings does not establish identical output.
- New native classes are not installed in the live ComfyUI package. Deployment
  requires an idle-queue check, a coordinated native package update/restart and
  a frozen Gateway release with rollback. Shipping Gateway alone must be blocked.
- Production remains v2026.09.22-aihub-editing.1, image
  sha256:da1d90f36a143f6d159da324318979e16bc8ba90bd63a7548849704c5a2d327e.

The ASR preference question is pending; CPU is the conservative default so that
speech analysis does not contend with generation and mining on the GPU.
