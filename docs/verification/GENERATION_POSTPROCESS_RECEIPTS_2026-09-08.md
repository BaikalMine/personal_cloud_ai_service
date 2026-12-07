# F09 Postprocess Receipts And Quota Classification

## Scope

This increment adds the persistence boundary, not a callable product action.
Migration 80 creates `generation_postprocess_receipts`. No HTTP route, UI,
ComfyUI upload, queue admission or dispatch preparation has been connected.
This was the persistence increment; the subsequent connected producer is recorded
in `GENERATION_POSTPROCESS_QUOTES_2026-09-08.md`.

The store accepts an opaque encrypted version-1 quote/dispatch payload. It does
not encrypt, decode, hash or validate the semantic plan itself. The subsequent
gateway increment constructs and authenticates that envelope from verified sources,
options, schema/component evidence, costs, owner, request and exact expiry. The
test strings called ciphertext are synthetic store fixtures, not encryption tests.

## Persistence Contract

- A quote stores an owner/request identity, confirmation digest, immutable
  encrypted payload, one exact source and optional independent image reference.
  The source snapshots include original parent ID/public ID, media ID, family,
  MIME type, byte count, measured SHA-256 and separate legacy archive hash.
- Source IDs in stored JSON are decimal strings, preserving values above 2^53.
  They are snapshots without cascading source foreign keys. The child foreign
  key uses SET NULL, with its public ID retained after job retention/deletion.
- Expiry is supplied by the trusted gateway at PostgreSQL microsecond precision,
  allowing the future authenticated envelope to bind that exact value. Initial
  expiry must be in the future and at most ten minutes away, using database time.
  Same-request retries cannot extend the deadline or replace the stored payload.
- Owner row locking serializes creation, confirmation and discard. Confirmation
  atomically creates one child, generation request, initial transition and receipt,
  and increments task/notification revisions. A repeat returns the original child,
  including after expiry or deletion; it does not create another generation.
- Confirmation locks current completed source jobs, retained events and media.
  It checks owner, hidden/expired state, exact family/MIME/size/archive hash and
  parent-type plus actual-media-family permissions. Account/service rights are
  fresh. Time-based access and expiry are checked again after source lock waits.
- The source/reference content bytes are untouched. Their measured hash is
  preserved even when an old archive hash was empty. This database check does
  NOT re-read bytes; dispatch must re-materialize and compare actual SHA-256.
- Sensitive flags from quote and confirmation are ORed into the retained receipt.
  The eventual output collector must inherit them and recheck current flags; this
  increment alone does not yet project sensitivity into derived output events.
- Discard before quote creation persists a tombstone, fencing late creation and
  confirmation. Discard of a quoted request clears its encrypted plan/sources.
  Discard after acceptance returns the accepted child, never a false cancellation.
- Readback is owner-scoped and informational; returning a saved quote is not a
  fresh availability assertion. Future HTTP handlers must check authentication,
  current permissions and expiry before exposing decrypted content or actions.

## Child And Quota Contract

The distinct internal templates are `postprocess-image-v1` and
`postprocess-video-v1`, with workflow `postprocess-v1`. The child stores the
original quote ciphertext unchanged, a source parent, the exact input count and
only the ComfyUI dependency. Seed 0 is a schema placeholder, not a sampler seed;
no model or diffusion graph is introduced. The child starts waiting for resources
and is not marked dispatch-queued by this store operation.

Each child independently uses the existing durable quota reserve/commit/release
mechanism. The media family controls the image/video bucket, including release
and existing batch accounting through the shared classifier. Reservations remain
idempotent; acknowledged dispatch commits usage, confirmed pre-submit failure can
release it, and committed usage cannot be released. Initial postprocess reservation
checks fresh account and family permissions, preserving admin semantics. It does
not reserve the parent's quota or perform quota admission merely by creating a quote.

## Verification

Full uncached `go test -p 1 -count=1 ./...` passed with the isolated PostgreSQL16
database after correcting a test-only foreign-user fixture's missing required
role. The initial full run failed on that fixture; the failure was fixed, not
skipped. The final full run includes the separate reference, legacy empty hash,
sensitivity, deadline drift, expiry during source-lock waits, admin rights and
migration 79->80 cases.

- Targeted `go test -race -p 1 -count=1 -run Postprocess ./internal/store
  ./internal/domain` passed with the same isolated PostgreSQL database.
- `go vet ./...` passed without network access. Final `gofmt -l` returned no
  changed filenames, and the tracked whitespace check passed.
- Only the temporary PostgreSQL container remained attached to the test network
  after the test runs. `gateway-f09-receipts-db-20260908` and
  `gateway-f09-receipts-tests-20260908` were removed successfully. No required
  test process remained running at delivery.
- No new browser test was run: this increment changes no frontend surface.

Tests include concurrent confirmations with different candidate child IDs,
discard/confirm races, late quote creation, foreign reads/sources, hidden/deleted/
expired or changed sources, disabled/expired accounts, source-type permissions,
atomic rollback on a claimed request ID, child/source deletion, exact IDs and
unchanged original bytes. Migration checks preserve old jobs and invent no lineage.

## Still Required

- The versioned gateway envelope and producer now exist in the subsequent quote
  increment. Dispatch must revalidate its workload, source and current component/
  schema contract. The user's base-generation quality ceiling is NOT a final
  postprocess resolution limit: final RTX up to 2x retains its separate bounds.
- Bounded quote HTTP API, pending-quote limits, expired payload cleanup retaining
  durable tombstones, authenticated recovery, cancellation and UI confirmation.
- Shared dispatcher preparation/upload, immutable materialized byte identities,
  installed checkpoint gate, GPU/mining admission and existing uncertain-send
  recovery. No claim of exactly one outbound prompt has been tested here.
- Intended output sink 6, sensitivity/lineage projection and independent output
  measurements; do not collect LCColorMatch intermediate previews as final output.
- Real GPU output/audio/geometry/FPS validation and browser/accessibility/release
  acceptance. F09 and the full product/redesign goal remain open.

Production, ComfyUI, GPU execution, mining and prior previews were not changed.
