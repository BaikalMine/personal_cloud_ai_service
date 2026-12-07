# Assistant Reference Roles: Candidate, Not Deployed

## Findings

- The assistant request includes all supplied picture bytes in order, followed by the video storyboard. A new regression test uses distinct payloads for identity, wardrobe, and video and verifies each attachment exactly.
- H3 reference instructions contained a conflict: they required clothing and other visible attributes for person references, and instructed the model to carry retained attributes into the final subject. This conflicted with the identity-only role.
- The video input to the assistant is a four-frame storyboard. It does not contain audio or complete temporal evidence. Audio transcription, sound analysis, and exact action/lip tracking are not implemented by this change.

## Candidate Changes

- Identity explicitly excludes clothing, pose, background, and lighting.
- Source analysis uses attributes appropriate to each selected role, with no invented attribute quota.
- When identity and wardrobe references coexist, explicit source priorities follow their assigned roles rather than their order. Exact first/last keyframe workflows are excluded from this override.
- The response example and instructions request per-source observations before composing the final prompt.
- No changes to the GPU executor, cancellation, leases, media processing, schema, or generation graph.

## Verification

- Windows `go test ./internal/promptassistant`: passed.
- Frozen Linux candidate tests passed: gateway, promptassistant, thumbnail, inference, mining, store, config, and cmd/gateway.
- Frozen production-based release contains exactly six changed files in `internal/promptassistant`.
- Candidate: `ai-gateway-ready:20260921-aihub7`, version `v2026.09.21-aihub.7`.
- Build artifacts: `artifacts/production-release-20260921-aihub7`.

## Pending

At 2026-09-21 04:39 MSK, production generation `fed78a0177a7ca655bb89028` was running (started 04:29 MSK), with one active GPU work record. Deployment was NOT attempted. Production remains release 6.

`reference-smoke.cjs` is prepared but NOT run. It submits one controlled test through the authorized test account and durable assistant queue, using the user's two pictures and video. The user prompt does not name the expected black outfit. Inspect the actual model output for correct identity/wardrobe separation before claiming a quality fix. The script writes its job ID before polling and rejects a duplicate run if its journal already exists.

Release remains gated on idle production queues, verified backup restore, and unchanged service identities. Do not restart an active render. No background deployment or monitoring was scheduled.

The video/audio follow-up needs a separate bounded, cancellable media-analysis stage. It must distinguish speech transcription and timing from environmental audio understanding, and must not promise exact lip/action reproduction based on text alone.
