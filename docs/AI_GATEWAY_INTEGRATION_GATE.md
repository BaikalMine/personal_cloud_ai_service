# AI Gateway R5 forward integration

This is a forward review candidate, not an instruction to merge or deploy.
Do not merge PR #1 and PR #2 independently. PR #2 supplies the development
baseline; reviewed memory changes from PR #1 are carried forward separately.
The original production binary is represented by the byte-verified snapshot
in branch `dot/ai-gateway-r5-recovery`; this tree adds development changes
and will not reproduce that original binary.

## LoRA behavior

Production R5 has the original manual verification routes and an enabled,
admin-gated checkpoint comparison pilot on an agent profile that advertises
support. Authorization, eligible held-out references and request-time GPU
checks remain enforced.

The result page now previews a comparison plan for at least two verified
intermediate checkpoints from the same completed run. The server uses
owner-scoped inventory, rejects changed, stale or duplicate checkpoint
content, and constructs the same prompt and seed for each chosen version
plus a baseline without LoRA. The route is CSRF-protected and returns
metadata only; it creates no generation job and yields no file paths.

Independent generation from saved intermediate checkpoints is not enabled.
The training agent verifies file identity but does not publish an executable
reference for private checkpoints. Do not construct one from the displayed
filename or mount them into a shared model library. To add execution safely,
first implement an owner-scoped adapter reference or an equivalent isolated
training-agent execution path that rechecks the exact digest at dispatch.
Then bind each result to the verified adapter, frozen generation settings
and owner in the durable batch, with no-duplicate quote/enqueue, cancellation
and cleanup tests. Verified installed final adapters can use the existing
inspection and generation APIs, but cross-version batches still need durable
per-member adapter binding.

Automatic final-LoRA scoring and private selection are separate,
opt-in development workflows. Synthetic tests use local disposable
PostgreSQL, synthetic images and fake endpoints. Never enable the draft
features or apply their standalone SQL to a production database to run
the tests. No real model, training, GPU lease, miner or external inference
service is needed for these fixtures. Retired Flux2 must not start new
generation work; historic comparisons remain a separate read path.

## Schema and rollback

Production R5 has registered migrations 1–106; production’s 106 is
`character_dataset_access`. The candidate only appends
`107 ordinary_mining_resume_claim`. Do not register draft private/vision
migrations or reuse the old draft numbers 106/107. Draft identities in
test fixtures are only for isolation; a real catalog needs dependency
ordering, checksum review and separate end-to-end validation.

R5 checks database versions at startup and does not accept a database
with the new 107 migration. An image-only rollback to stock R5 does not
work. The [R5/107 rollback bridge](rollback/R5_SCHEMA_107_BRIDGE.md) can
retain the 107 database without running migrations and preserved new
writes and pending mining claims in the isolated binary/store drill.
Before deployment, build and verify its image, rehearse the cutover on a
current clone and establish how forward-only jobs and external ownership
will be reconciled. Keep database restoration to 106 as a separate
disaster-recovery path, with an explicit plan for intervening writes.

## Harness and merge gates

The three synthetic-tested source overlays are exported independently;
see [Harness reconciled sources](../integrations/harness-reconciled/README.md).
They do not replace the three exact production image contexts. OCI builds
still require the immutable local bases, complete reviewed contexts and
packaged frontend inputs, in an isolated builder without production state.
Before changing main, verify the integrated candidate under the project
gate, the deployable Harness images and the plan for the physical agents.
Do not infer production readiness from a passing synthetic test.
