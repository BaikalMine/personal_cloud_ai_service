# F06: real-photo evaluation pilot

Date: 2026-09-06. Scope: offline corpus and report collection, not model quality
acceptance. No production service, ComfyUI, Ollama, OpenWebUI, mining process,
database or GPU configuration was changed. No real model was called.

## Delivered

- Four inspected JPEG thumbnails, 964,518 bytes total, with attribution, exact
  download URLs, licenses, dimensions and SHA256 in the manifest. See the
  [source and review guide](../../internal/promptassistant/testdata/visual-v1/README.md).
- Provisional annotations separate directly visible facts, ambiguity and salient
  unsupported claims. Portraits exercise warm/cool illumination, light/dark hair
  and clothing; other photos cover a cup and greenhouse interior.
- Twelve cases across eight surfaces: Krea2 generation/edit, Flux2 edit, MiniMax
  text/first/first-last/free references, and LoRA captions. Three caption cases
  preserve one-image requests and exact triggers. Text-only cases are controls,
  not evidence of photo perception.
- Root-confined, bounded corpus loading; full JPEG decode/hash/dimension checks;
  strict JSON fields; duplicate IDs and invalid roles/surfaces rejected. Existing
  production request builders validate all cases without dispatching.
- A corpus fingerprint covers metadata, image hashes, prompts, ordered roles and
  rubrics. Request hashes record exact prepared model/policy/instruction/image
  inputs. Test fixtures and expectations are not embedded into model instructions.
- Visual CLI defaults to refusing real requests unless explicitly acknowledged.
  It writes a new report only, records incomplete/cancelled cases, stops after
  unconfirmed execution and returns a failure for an incomplete run.
- Successful parsed answers stay `needs_review`; no keyword score is presented
  as visual accuracy. Audio/video inputs explicitly mean presence metadata only.
  Report outputs, reference summaries, usage, policy and latency are retained.

Corpus ID: `prompt-assistant-visual-pilot-v1`.

Fingerprint:
`3ee94217993547989a3f5bbd52683679c849a370e2c3b9dbf11cee334aaaace1`.

## Verification

Pinned Go 1.26.5 Alpine image used throughout. Test containers received the source
read-only, build/module caches, no published ports, no production mounts, no GPU
devices and no model endpoint environment. HTTP fixtures used loopback only.

1. `go test ./... -count=1`: passed without PostgreSQL. Database-dependent tests
   are not evidence of integration coverage in this run.
2. After final corruption/symlink tests, `go test ./internal/promptassistant
   ./cmd/prompt-assistant-eval -count=3`: passed with Docker `--network none`.
   This includes 11 new top-level tests plus invalid-manifest subcases, alongside
   existing assistant tests. Linux symlink-confinement test ran, not skipped.
3. `go run ./cmd/prompt-assistant-eval -visual-corpus
   internal/promptassistant/testdata/visual-v1 -validate-only`: passed with
   `--network none`; 12 cases, matching fingerprint, `model_requests=0`.
4. HTTP fixtures exercised all twelve request/response paths, exact image bytes
   and order, annotation non-leakage, caption non-thinking policy, neutral quality
   state, cancellation, HTTP 504 stopping the series, and report non-overwrite.
5. `go vet ./internal/promptassistant ./cmd/prompt-assistant-eval`: passed with
   `--network none`. `git diff --check` found no whitespace errors.

No browser tests were needed: the user-facing UI was not modified. Native Windows
filesystem behavior and PostgreSQL were not retested in this slice.

## Remaining Acceptance

This is a development pilot with agent-authored annotations, not human-approved
ground truth. The second photo's Commons page records historical CC0 but also a
license-review-needed category; verify the archive or replace it before public
distribution. Image rights and sources remain in the corpus README.

Independent annotation review, broader representative and held-out examples,
operator-approved model baseline/candidate runs, variance measurements and a
reviewed comparison are still required. No prompt/model default was changed and
no quality improvement is claimed. The old synthetic comparator is deliberately
not reused for visual reports. The subsequent
[offline review/comparison stage](VISUAL_EVALUATION_REVIEW_2026-09-06.md) supplies
machine-readable review templates and comparison, but no actual human judgments
or real baseline. The original pilot evidence above does not imply those exist.

The CLI is a direct Ollama client, not a Gateway queue participant. Its explicit
flag does not itself allocate GPU admission or establish isolation. Real runs
require a separately approved dedicated endpoint/window; after unknown execution,
an operator must resolve it before retrying. F04 real-GPU acceptance and rollout
remain pending the earlier approval request. F06 and the full product/redesign
goal are not complete.
