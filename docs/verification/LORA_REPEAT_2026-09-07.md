# Exact LoRA Train Again

Status: implemented and verified locally for F08/D07. Production Gateway,
Windows agents, ComfyUI and mining were not updated or started by these checks.
This is a new complete training run, not checkpoint resume or a promise of
bit-identical GPU results.

## Delivered

- A terminal LoRA card with a retained dataset version offers Train Again.
  The confirmation shows the source, exact dataset revision, base model,
  trigger, sample count, resolution, steps, rank/alpha, learning rate and seed.
- The server reconstructs the archive from the encrypted immutable snapshot,
  verifying its manifest and asset integrity. It never restores or resaves the
  editable working copy to perform the repeat.
- Recorded execution parameters take precedence. Legacy records preserve their
  numeric requested values and the existing 32-bit seed normalization. Their
  missing historical component hashes are explicitly disclosed.
- Migration 75 adds an owner/request-keyed repeat receipt. Receipt and ordinary
  training job commit together. Eight competing retries produce one job; reuse
  with a different source contract is rejected. Receipts preserve public source
  and child identities after job deletion.
- The quote is authenticated, purpose/owner/request/source-bound and expires
  after ten minutes. Enqueue rechecks rights, active training, profile and source
  identity. An already committed receipt is recoverable after quote expiry.
  An uncertain database commit retains the spool archive for recovery.
- The ordinary training worker still owns GPU admission, handoff, cancellation
  and mining leases. It passes the saved execution constraint to an agent that
  advertises repeat protocol 1 and the matching public profile hash.
- The agent checks the profile and numeric settings before execution, then
  verifies captured model/tuner identities before any cache/train command.
  Repeated artifacts have a separate job-specific filename; the source adapter
  is not overwritten. The new passport retains a link to the source training,
  including a named unavailable state after source deletion.
- The browser saves the owner-keyed request ID before enqueue. A lost response
  leads to lookup, not automatic re-enqueue. A 404 lookup can be followed by a
  new confirmation using the same ID. Blocked local storage prevents sending.
  Late responses, revoked access, dialog close/reopen and deleted receipts have
  explicit states. An unresolved request remains retained until recovery.

## Verification

- Complete `go test -count=1 ./...` without a database passed.
- Complete `go test -p 1 -count=1 ./...` with isolated PostgreSQL 16 passed.
  Packages run serially because integration fixtures reset their test schema.
- `go vet ./...` passed. Targeted domain/agent/gateway repeat tests passed with
  the race detector. A Windows/amd64 training-agent cross-build passed; the
  executable was neither installed nor run.
- The upgrade test applies version 75 over 74 twice and verifies unchanged
  historical training rows and no invented repeat receipts.
- Store tests cover atomic/concurrent recovery, changed numeric settings and
  snapshot/hash, conflicting request reuse, disabled users and source/child
  deletion. API tests use five real encrypted PNGs and original captions after
  changing/excluding every image in the editable working copy; the queued ZIP
  still contains the original five image/caption pairs.
- Agent tests use a synthetic shell executor with no GPU. Changed profile,
  parameters, base, VAE, encoder and tuner fail before its first invocation.
  The successful synthetic path preserves the original adapter bytes.
- Chromium: 64 library/repeat checks passed across 390/768/1440/1920 px, plus
  four final source-lineage checks. Firefox and WebKit: 24 repeat checks each.
  Tests cover both themes, native keyboard close/focus, serious/critical Axe
  findings, lost responses, storage denial and late responses. No failures.
- Additional 320x568 screenshots keep the complete launch action visible.
  Desktop and narrow-screen screenshots were visually inspected; the facts
  scroll independently of the action footer. Two final visual checks disable
  theme-transition animation so the captures show settled control colors.
- The final focused database/domain/store/gateway/agent run passed after the
  source-lineage addition. Temporary PostgreSQL, its volume, the preview
  container and their isolated network were removed after verification.

Browser artifacts are in `artifacts/lora-repeat-chromium-final`,
`artifacts/lora-repeat-firefox`, `artifacts/lora-repeat-webkit` and
`artifacts/lora-repeat-lineage`; settled screenshots are in
`artifacts/lora-repeat-visual-final`. Browser API responses are fixtures; the
separate PostgreSQL/API and synthetic-agent tests provide server evidence.

## Release Boundary

Deploy the compatible agent before enabling the new Gateway, and replace old
Gateway workers together; mixed old/new queue consumers are not an accepted
release configuration. An old agent cannot advertise exact repetition. Apply
migration 75 only as part of the agreed release process and backup policy.

Real GPU quality evaluation, the four-step editable training screen, broader
F08/D07 acceptance and production rollout remain open in the main plans. This
report does not close those plans.
