# Postprocess Quote API

Date: 2026-09-08. F09 remains open. Local API preparation only; no UI, HTTP
confirmation/dispatch route, production deployment or actual GPU run is claimed.

## Implemented Contract

- `POST /generate/postprocess/quote` accepts a bounded URL-encoded form with
  `request_id`, exact `source_job_id`/`source_media_id`, width, height,
  interpolation multiplier and allowlisted RTX/RIFE/color options. Color matching
  requires separate `reference_job_id`/`reference_media_id` and strength.
- `GET /generate/postprocess/status?request_id=...` reads the owner's durable
  receipt. It does not reserve quota, publish an accepted job or repeat decoding.
- `POST /generate/postprocess/discard` takes `request_id` and CSRF. It persists
  the existing cancellation fence even before a slow preparation has stored its
  quote. An already accepted child is returned, not cancelled or recreated.
- All routes use the existing quick-generation middleware. Mutations check CSRF,
  fresh account/service access and single-valued fields; request bodies/queries
  are limited to 8 KiB. Unknown fields, repeated fields, malformed encoding,
  mixed body/query input and unsupported content types are rejected.
- IDs remain canonical decimal strings on the wire; JavaScript-unsafe integers
  are neither parsed as floats nor emitted as JSON numbers. Public IDs retain
  the existing 16..96-character allowlist. No graph, sampler, seed or input path
  is accepted from the client.
- The response distinguishes verified source dimensions/cadence from the
  requested output plan, includes cost, expiry and confirmation digest, and
  excludes encrypted payloads, internal namespace/input paths and node schemas.
  Responses are `no-store`. Source access, retention and identity are checked
  again before returning a pending quote, including on an idempotent retry.
- Existing IDs retain the original stored plan/digest/expiry across restarts.
  Changed intent is a conflict. Expired quotes are not renewed. Accepted receipts
  survive expiry and child deletion; status retains the same child public ID.

## Resource Bounds

One quote preparation per App can retain decoded source spools. The slot is held
through both source decodes and node/component inspection, and released only
after all deferred source cleanup. The existing single native-decoder slot still
applies separately to dispatch. Total quote preparation has a two-minute timeout.
Each input retains its established 512 MiB cap; at most two are held by a quote.

New HTTP preparation attempts are admitted at most once per three seconds per
App. Reading/retrying an existing receipt and discarding do not consume this rate
budget. Busy responses are HTTP 429 with `Retry-After`. Under the owner DB lock,
at most four pending quotes may persist. On the next successful quote creation,
expired pending payloads are replaced by lightweight cancelled-ID fences, never
deleted IDs; accepted execution evidence is not scrubbed. If no further work is
requested, at most four old pending envelopes remain per owner. These bounds do
not replace the separate quota/GPU checks required at confirmation and dispatch.

HTTP responses use stable error codes for unavailable source, forbidden access,
expired confirmation, changed/cancelled intent, unsupported input, busy resources
and pending-confirmation limits. Internal errors and upstream diagnostics are not
returned to the browser.

## Verification

- Initial postprocess Go/PostgreSQL tests passed: gateway 21.100s, store 11.061s.
- Full `go test -p 1 -count=1 ./...` with isolated PostgreSQL passed, including
  gateway 68.566s, database 19.296s and store 20.970s.
- HTTP integration uses a genuinely decoded retained PNG and a GET-only fake
  catalog. It covers CSRF, exact media ID 9007199254740993, persistence/retry,
  changed intent, rate rejection, hidden source, revoked account, foreign owner,
  discard-before-create, accepted/deleted receipt status, no quota/queue mutation,
  no upstream upload/prompt and no leaked plaintext spool.
- Admission tests cover 32 concurrent attempts and idempotent release; the slow
  catalog hook verifies that a retained spool still holds the quote slot.
  Twelve concurrent store writers admit exactly four pending quotes. Expired
  payload reclamation preserves its cancellation fence and blocks late confirm.
- Final expiry/foreign-receipt guards and their unit tests were added after the
  full run. Final `go test -race -p 1 -count=1 -run Postprocess` passed for gateway
  (25.578s) and store (13.416s), including those guards and all postprocess tests.
- Final `go vet ./...` passed with networking disabled. Final read-only `gofmt -l`
  was empty. Two write-formatting approval reviews timed out before execution;
  the remaining whitespace change was applied from a read-only formatter diff.

Temporary infrastructure: `gateway-f09-http-db-20260908` on the dedicated network
`gateway-f09-http-tests-20260908`, tmpfs PostgreSQL16, no published ports. Sources
are mounted read-only for tests. Both the test database and network were removed
after final checks; network inspection confirmed only this test DB was attached.

## Remaining

Typed gallery/task/history projections must avoid ordinary-generation recipe,
seed and repeat assumptions before exposing confirmation/publication. Then add
the explicit confirm/recovery cycle and the actual user interface. This increment
does not claim those contracts are implemented. Unknown-upload reconciliation,
real GPU/audio/output acceptance, the full F09 matrix and rollout remain open.
