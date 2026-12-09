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
checks remain enforced. The broader saved-version comparison helper in
this tree is not wired to a quote/enqueue route. Do not equate it with the
existing pilot or present it as a new available feature.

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
with the new 107 migration. An image-only rollback to R5 therefore does
not work. Before deployment, require either a backward-compatible
rollback binary or a tested database restore plan including a write
freeze, treatment of intervening writes and revalidation of queued work.
Retain the production backup and the existing images; no rollback is
authorized by this document.

## Harness and merge gates

The three synthetic-tested source overlays are exported independently;
see [Harness reconciled sources](../integrations/harness-reconciled/README.md).
They do not replace the three exact production image contexts. OCI builds
still require the immutable local bases, complete reviewed contexts and
packaged frontend inputs, in an isolated builder without production state.
Before changing main, verify the integrated candidate under the project
gate, the deployable Harness images and the plan for the physical agents.
Do not infer production readiness from a passing synthetic test.
