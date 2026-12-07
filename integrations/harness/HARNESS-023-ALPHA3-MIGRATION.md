# Harness 0.2.3-alpha.3 migration

Status: compatibility work only. The alpha dependency image, audit, and
provisional patch outputs are not deployable Harness images. No live state is
copied, shared with a parallel instance, or changed by the preparation tools.

## Build and audit

- Pin DSH with `locks/harness-023-alpha3/package-lock.json`; build with
  `Dockerfile.023-alpha3-deps` against the locked Node 24.22.3 Alpine image.
  Install without package lifecycle scripts. This image is used only to test
  the upstream code.
- Run `tools/audit-023-alpha3.mjs` against the installed containers. It records
  public package metadata, code hashes, image IDs, mount destinations and the
  Compose override hash. It does not read process environments or live volumes.
  Compare against the exact pristine rc.4 dependency image, not the historical
  rc.1 audit JSON files.
- Run `tools/probe-023-alpha3.mjs` in an ephemeral, network-disabled alpha
  container. Mount the integration source read-only and a new output directory
  under `artifacts/harness-023-alpha3`. Keep patch groups independently
  inspectable; for the agent loop use the combined group, since continuation,
  inbox and archive changes touch the same bundle.
- Treat anchor and syntax checks as preconditions, not behavior or security
  acceptance. Do not overlay the old compiled web bundles onto the new runtime.

## Verified so far

- The pinned dependency image resolves 641 npm packages. DSH's CLI reports
  0.2.3-alpha.3 on Node 24.22.3 with networking disabled.
- Eleven server patch groups applied to alpha's published files and passed
  syntax checks. The separate combined agent-loop check also passed.
  The port selects alpha's scoped Native Tool Registry for local agents and
  respects explicit inbox discard during cancellation. Do not reuse the first
  provisional patch output; use the version under `verified-runtime`.
- The isolated suite passed 31 checks on alpha dependencies; one older
  settings check that requires rc.5 was skipped. The 14 original inbox checks
  also passed against the existing baseline fixture.
- `tools/verify-023-alpha3-history.mjs` passed a real upstream JSONL round trip
  in three sequential containers: rc.4 wrote a synthetic turn, alpha resumed
  it and wrote another turn, and rc.4 read both and wrote a third turn. This
  does not cover migrated attachments, memory or real user profile layouts.
- The installed admin and user roles produce the same package-delta counts.
  The audit found 59 changed upstream files with deployed patches and three
  removed paths in scope. Alpha has Cordis 4.2.0-alpha.2 and no
  `dsh-tool-executor-native`; it ships `dsh-tool-registry-native` instead.
- The synthetic history round trip also passed with each of the exact live
  rc.4 role images on either side of the upstream alpha image. This still does
  not exercise the integrated alpha plugin or a real user's profile.
- `tools/probe-023-alpha3-ui.mjs` checks the current rc.4 native patch anchors
  without emitting runnable overlay assets. Six inputs matched their anchors;
  chat, conversation, goal and the native web diff require an explicit port.

## Database-only backup

The production chat stores use concatenated Zstandard session journals and
JSON indexes alongside the SQLite memory and upload metadata databases.
`tools/backup-db-only.py` reads only the two Harness data volumes and writes a
single archive to a private backup folder. It retries if raw chat/index files
change during copying, uses SQLite's online backup API, then re-extracts the
archive and checks each SHA-256, every SQLite integrity result and all compressed
chat frames with libzstd. It does not back up attachments, workspaces, model
files, training data, credentials files, or other services.

## Remaining before switch

1. Port the native web hooks against alpha's published assets and React 19.
   Keep both entrypoints distinct. Verify Russian and English copy, message
   queue and input, deliverables, attachments, history and memory views, file
   review and managed settings. Reconcile removed plugin-settings bundles with
   the new settings layout; do not restore old files just to satisfy selectors.
2. Exercise the actual Gateway plugin with alpha's runtime and bundled plugins.
   Verify admin/user isolation, scopes and approvals, local-model routing,
   cancellation and no lost queued input, Krea/MOSS delivery, text-to-image
   GPU handoff, memory/Mnemon, Story Writing, and the REA toolchain. Each test
   uses synthetic accounts/sessions and stub services unless explicitly
   exercising a disposable GPU QA environment. Compare native tool restrictions
   in the admin and regular-user paths before declaring compatibility.
3. Extend the passing JSONL round trip to both integrated roles. Check
   attachments, account/profile layout, memory indexes and action/approval
   state. Keep the default storage; do not enable SQLite, indexing migrations
   or new externally connected features in this release.
   A compatible package or healthy HTTP endpoint does not establish a safe
   rollback after writes.

## Operational boundary

Use the two exact live roles as the rollback pins, not the historical rc.4
deployment script's image IDs. The admin retains its read-only Story Writing
bind and the separate nested Krea Ultra workspace volume. The user manager
retains its own data and workspace volumes. The retention process also uses
the admin workspace; include it in the writer inventory, but do not recreate it.
Recheck image IDs, Compose hash, mounts, idle Harness sessions and the
GPU/Ultra queues immediately before a separately authorized switch. Change
only the two Harness image pins, with the same mounts and existing profile
roots; do not run two versions against those volumes simultaneously.

No second production instance or full state copy is planned. To rely on an
image-and-config rollback, the round-trip test above must pass and compatibility
of the actual profile layout must be verified. If a write or conversion is not
backward-compatible, stop before cutover and agree on a recoverable state
strategy. Do not claim that the old Docker image alone can undo migrated data.

## Compaction cap retry

The alpha.3 candidate applies `ui/patch-compaction-retry.mjs` after the verified
memory-compaction overlay and records the final bundle hash in its build receipt.
Only a `max-tokens` stream finish triggers a retry. The same route, hard token
cap and history are used with a shorter checkpoint request; the discarded output
never reaches the journal. A second cap, cancellation or another failure leaves
the selected history unchanged.

`tools/verify-023-alpha3-compaction-retry.mjs` runs in the candidate's `/opt/harness`
directory as `node <script> baseline` before the patch and `node <script> patched`
after it. Use a disposable container with no network or data volumes. The test
uses the real agent loop, compaction engine and synthetic sessions with a scripted
model adapter; no model download or GPU is required.
