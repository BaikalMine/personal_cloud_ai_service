# Visual Content Moderation, 2026-09-21

## Scope

Improve the existing optional privacy curtain, not generation restrictions or
age verification. GPU scheduling, ComfyUI, Ollama and mining are unchanged.

The previous service only used Falconsai image classification. Its queue and
several gallery queries excluded video. A missing or null classifier score also
decoded as zero in the Go client, incorrectly treating a malformed response as
safe.

## Implementation

- Retain Falconsai with the existing conservative 0.025 threshold and five views
  for still images.
- Add NudeNet 640m / YOLOv8m, ONNX Runtime CPU execution only. Explicit exposed
  breast, genitalia, buttocks and anus classes at confidence >= 0.35 trigger blur.
  Faces, covered clothing, belly, feet and male chest do not trigger the local
  detector rule by themselves.
- Combine independent decisions using OR. Preserve the actual global score in
  the response rather than inventing a score for local detections.
- Support MP4, WebM and QuickTime video, roughly one sample per second plus the
  tail. A positive frame can stop the scan early; a negative result requires
  traversing the complete supported clip. Video uses one global view per frame.
- Queue unclassified videos and expose their pending state in gallery, task
  summaries and generation history, keeping the existing privacy curtain.
- Reject missing, null, malformed and out-of-range scores instead of allowing
  them to become safe. Retain pending status on transient service failures.
- Keep oversized or permanently unsupported media behind the privacy curtain.
  Do not repeatedly allocate/read files over 64 MiB. A read failure exits the
  pass instead of spinning for eight minutes on the same row.
- One inference subprocess at a time, 70-second deadline. HTTP health checks
  remain responsive while it runs. No CUDA provider or GPU device is used.
- Decode only selected local container formats/codecs, with MOV external data
  references disabled, bounded dimensions, frame counts and timestamps.
- Pin the Falconsai revision and NudeNet weights hash. Runtime model downloads
  and remote Python model code are disabled.

## Evidence

Artifacts: `artifacts/moderation-20260921/`.

- 15 Python tests pass inside the final Linux candidate: decision boundaries,
  excluded body/clothing classes, missing predictions, tail frames, malformed
  worker responses, worker errors, unsupported video, timeouts and busy service.
- CPU-only direct model test: load ~3.95 s, 30-second synthetic video 31 frames
  in ~18.67 s, peak RSS ~1.09 GiB.
- Final HTTP test with network disabled, 2 CPUs and 3 GiB memory: ordinary clothed
  reference image ~6.12 s, 30-second synthetic video ~23.23 s including cold model
  load, 31 samples. Health latency during video analysis ~0.001 s.
- A second ordinary clothed reference was already marked sensitive by Falconsai
  (score ~0.349); NudeNet found no explicit exposed classes. The unchanged global
  rule retains that false positive. No precision/recall claim is made.
- New PostgreSQL integration test covers video queue membership, pending flags
  in all relevant read models, leaving the queue after classification, and not
  clearing a sensitive event because a sibling was safe.

Gateway candidate source is based on the deployed AIHUB.6 snapshot, with only
seven moderation-related Go files overlaid. Unfinished model-catalog, assistant
and layout changes are not part of this release. Schema remains version 95.
Full integration-test and build evidence is under
`artifacts/production-release-20260921-moderation1/`.
The final isolated PostgreSQL run passed `internal/moderation`,
`internal/gateway`, `internal/store`, `internal/thumbnail`, `internal/config`
and the Gateway command build. The new video read-model test ran against the
actual schema rather than an SQL mock.

## Limits And Follow-Up

- No verified positive/negative evaluation set from the user's missed examples
  was available during this change. Real-world accuracy still needs validation
  and threshold calibration on those examples. Model confidence is not proof.
- One-second sampling can miss very brief scenes; this is not frame-exhaustive
  video moderation. The tail test verifies coverage, not visual-model accuracy.
- Limits: 64 MiB input, 64 million image pixels, 16,777,216 video pixels, 10,000
  decoded frames, 120-second supported timeline and 70-second worker timeout.
  Slow or unsupported media remain covered, not silently approved.
- Animated images are not classified from their first frame only: they receive
  unsupported status and retain the curtain.
- Existing sensitive event flags are never cleared by the new detector. The
  release script requeues retained images once so prior safe classifications
  also receive the local detector. It records the requeue count; future policy
  changes require an explicit reclassification decision.
- See `content-moderator/MODEL_NOTICES.md`: the ONNX weights identify AGPL-3.0.
  The Python package's different license metadata is not a blanket license for
  the model or the whole service.

## Production Status

Deployed successfully at 2026-09-21 06:41 MSK:

- Gateway: `v2026.09.21-moderation.1`, image
  `sha256:4d20f1a2884254e622d9645fc99b067fa1770cf300899fa35aca1b4813fe789d`.
- CPU moderator: `ai-content-moderator-ready:20260921`, image
  `sha256:4bb51845e18034470d0ff1f237851c6c37fa53a40cf7ece58e4cead4dd33b14b`.
- Both containers healthy. Moderator limited to 2 CPUs and 3 GiB, no GPU device.
- Backup restored and checked in an isolated temporary database before release.
- ComfyUI, inference executor and PostgreSQL identities unchanged. The old
  external Ollama identity was checked and left untouched.
- Authorized `workflow-test` session received HTTP 200 on `/gallery` and
  `/generate`; `authenticated-smoke.json` records this post-deployment check.
- Three retained images requeued; all 3 images and 13 videos subsequently
  classified. Pending visual checks: zero. Sensitive event associations after
  processing: 1 image, 8 videos. These counts do not establish model accuracy.
- No held/waiting/uncertain GPU work after classification. Mining process
  188772 retained its 06:06:01 start time; observed GPU utilization 100%.
- Production moderator rebuild sources were updated and hash-checked, with
  previous files retained in the ACL-restricted release backup. Runtime images
  do not contain that backup or test-account session files.
- Deleted the redundant 103,538,690-byte download copy; retained the verified
  weights used to reproduce the image and the previous production rollback images.

Other staged releases based on AIHUB.6, including AIHUB.7, must be rebased on
this release before deployment so they do not revert moderation changes.
