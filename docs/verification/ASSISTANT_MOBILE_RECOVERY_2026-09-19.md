# Mobile Assistant Recovery and Model Access

User requirements recorded on 2026-09-19:

1. Completion must not automatically focus an editable field or open the phone
   keyboard. Editing remains an explicit user action.
2. Offer more capable assistant models only with administrator authorization.
3. Lost connections must recover a temporarily stored model response without
   duplicate execution or leaving mining blocked after confirmed completion.

## Implemented Changes

- Removed the result callback's forced textarea focus. Existing Edit action
  still focuses the editor. Both desktop and mobile panel tests check this.
- Durable assistant polling resumes immediately when the page becomes visible
  or the browser reports reconnection. Legacy synchronous mode is not silently
  treated as recoverable.
- Native fetch/timeout failures in durable mode show a recovery message rather
  than raw `Failed to fetch`. The saved request ID is polled; no second POST is
  issued. Existing expiry, cancellation and account scoping remain in force.
- Extended the server restart test to fetch the same completed response through
  the HTTP handler three times and compare exact response bodies. A different
  user receives 404; the model invocation count remains exactly one.

## Verification

- 38 Node tests passed for assistant session and durable request controller.
- 10 Playwright panel tests passed across mobile-390 and desktop-1440, including
  both themes, explicit editing, closed-panel late responses and accessibility.
  Artifacts: `artifacts/playwright/assistant-no-keyboard-20260919`.
- All 15 top-level `TestDurableAssistant*` PostgreSQL integration tests passed
  with simulated executors. These cover encrypted result restoration, atomic
  completion, owner checks, cancellation, expiry, priority, corruption and no
  replay of unconfirmed requests. The network-none test database was removed.
- A real HTTP connection test withholds the receipt for an accepted idempotent
  POST, disconnects the client, then recovers the completed response twice by ID
  after a simulated Gateway restart. The fixture creates the job before that
  POST; this verifies a lost repeat receipt, not first creation over the socket.
  The model executes once and the GPU reservation is released. The disposable
  `gateway-assistant-socket-test-db` database was removed after the passing run.
- A later actual-process test now also covers first creation over HTTP, rather
  than a pre-existing job: it withholds the first acceptance receipt, disconnects
  the client, kills Gateway, blocks completion writes, and kills/restarts the
  executor after its encrypted journal receipt is persisted. GET recovery after
  both restarts returns the same owned response with one model call and no held
  GPU. This passed three times on the frozen candidate with a synthetic model.
  See `ASSISTANT_RELEASE_CANDIDATE_2026-09-19.md` for scope and image evidence.

## Production Status

The server pair was deployed at 19:48 MSK on 19 September, and durable assistant
mode enabled at 20:01 MSK. Schema 95, the private compatible executor, persistent
journal and public frontend hashes were verified. Existing tabs need a refresh.
Real authenticated phone/model acceptance remains pending; the automated login
attempt did not create a job. See `ASSISTANT_PRODUCTION_2026-09-19.md`.

UI3 (`v2026.09.19-ui.3`) was deployed on 2026-09-19 at 17:09 MSK. The forced-focus
removal and durable client recovery changes are included in its verified static
assets. Batch-count editing was also fixed. Twelve frozen-release browser tests
passed across mobile and desktop. See `UI3_RELEASE_2026-09-19.md`.

## Remaining Work

Production now enables durable assistant mode. The server disconnect fix also
protects the legacy synchronous path still used by previously opened pages.
The pre-existing durable implementation stores encrypted results for
24 hours and checks ownership on reads. The executor and persistent journal are
deployed; synthetic process restart/rollback tests passed. Real phone/model and
mining recovery acceptance still remains. See
`ASSISTANT_DISCONNECT_2026-09-19.md` for the tested synchronous disconnect fix.

The durable server now has explicit per-user, per-model administrator grants,
checked at enqueue, preparation and executor claim. Revocation tests cover queued,
running and offline-executor cases while preserving completed cached results.
The catalog, HTTP checks, compatible-worker gate and both administrator/user
interfaces are implemented, tested locally and enabled in production.
Named choices are deliberately rejected in nonrecoverable synchronous mode.
The selector preserves model identity across drafts and lost receipts without
silent fallback. Definitive pre-acceptance rejection clears browser pending state;
unknown submission outcomes continue polling the same ID. Accepted offline jobs
wait without new GPU admission. Proven-unsent preparation is fenced before the
readiness check; unknown preparation remains held. Linked mining leases become
resume-ready only when release is established, not merely on client disconnect.
The coordinated worker rollout is complete; authenticated real usage remains. See
`ASSISTANT_MODEL_ACCESS_2026-09-19.md` for evidence and
the mixed-version constraint. The working choice is a persistent per-user grant.

Required acceptance remains: mobile hide/reopen and offline/reconnect against
the enabled durable endpoint, delayed/lost POST receipt, gateway/worker restart,
cached-result expiry, no duplicate model calls, explicit cancellation, permission
revocation, and mining resume only after executor completion evidence.
