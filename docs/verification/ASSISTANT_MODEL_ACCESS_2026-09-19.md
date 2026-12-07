# Assistant Model Access: Server Enforcement

Production update: Gateway/executor and the catalog were deployed on 19 September;
durable mode is enabled. See `ASSISTANT_PRODUCTION_2026-09-19.md`. The sections
below preserve implementation/test evidence; real authenticated phone/model
acceptance remains open.

## Requirement and Scope

The user requested a more capable prompt-assistant model only with administrator
authorization. This increment implements explicit per-user, per-model grants in
the durable execution path, administrator controls and user selection. These are
locally verified changes included in the subsequent production release.

The working decision is a persistent administrator grant, not approval for every
request. A catalog ID is an opaque lower-case identifier, not an arbitrary Ollama
model tag. The empty ID retains the configured default and never grants access to
all alternatives. Existing generation-model policies cannot be reused because
their empty list means unrestricted access.

## Implemented Locally

- Additive migration 95 creates `prompt_assistant_model_grants` and adds
  `prompt_assistant_jobs.model_id`, defaulting existing jobs to the empty choice.
- Grant/revoke writes require an active administrator in the store transaction.
  The user must exist. Each successful operation writes an audit record in the
  same transaction. Grant changes take the same GPU resource lock as enqueue and
  executor claim, serializing revocation with the final dispatch decision.
- New durable submissions check the model grant alongside existing account and
  generation-mode rights. Named choices are persisted and bound to the encrypted
  snapshot and request identity. Idempotent reuse cannot change the model ID.
- The source worker checks the grant before resource preparation. Executor claim
  checks it again; background GPU reconciliation can fence a queued request even
  when the executor is offline.
- Revocation does not turn an already running request into completion evidence.
  The GPU remains held until the executor finishes. The resulting response is
  still saved and retrievable by its owner after Gateway restart.
- The new inference-worker binary requires migration 95 before startup. The
  coordinated production release has now installed that schema and both binaries.

## Evidence

Five PostgreSQL integration tests pass in
`internal/gateway/prompt_assistant_model_access_integration_test.go`:

1. Deny missing grants and self-grants; reject disabled/expired administrators and
   raw model-tag IDs; enforce model-specific access; preserve the default choice;
   record grant/revoke audit; reject altered idempotent model identity.
2. Revoke before source preparation: cancel without inference dispatch.
3. Revoke after handoff but before executor claim: no model call, terminal request,
   GPU released.
4. Revoke after the executor starts: retain GPU until completion, save the response,
   restore it after Gateway restart, execute the model exactly once.
5. Revoke with the executor offline: Gateway fences the unsent request and releases
   GPU without invoking the model.

The first four also passed alongside all 15 existing durable assistant tests and
two GPU-coordinator tests (21 top-level tests, including their subtests). The final
five-test run includes the offline case. The full `internal/domain`,
`internal/database`, `cmd/inference-worker` and `internal/inference` Go package
tests passed under Linux with PostgreSQL, sequential packages (`-p 1`).
These runs do not claim native Windows runtime acceptance or real-model quality.

Tests used `gateway-assistant-grants-test-db`, a disposable PostgreSQL container
with no external network and tmpfs data. Executors were synthetic; no production
GPU work, model download, grant change or schema migration was performed.

## Catalog and HTTP Selection

- `PROMPT_ASSISTANT_MODELS` is now a strictly parsed JSON catalog, empty by default.
  At most 16 entries/16 KiB are accepted; IDs are unique, unknown fields and trailing
  JSON are rejected. Each choice binds a label, exact text model, optional exact
  vision model and optional timeout of 15..900 seconds. Global token limits remain.
- HTTP `assistant_model` accepts only a configured ID with an active user grant
  (administrators may use configured choices). Unknown IDs return 400, missing
  grants 403. A raw Ollama tag cannot bypass the catalog.
- Named choices require durable mode. An accepted job waits for an executor
  advertising `assistant_model_access: 1` before GPU admission. An offline
  executor does not prevent saving the recoverable job. The legacy endpoint returns 503 for a
  named choice; it never silently runs a larger nonrecoverable request. Existing
  default-model requests remain compatible.
- Selection clones the client per request. It does not mutate shared defaults;
  a text-only choice cannot silently use the default vision model.
- The exact selected model and choice ID are saved in the encrypted request
  snapshot. Before preparation, removal or replacement in the catalog cancels an
  unsent job. Audio/video context is not incorrectly treated as an image input.
  Already dispatched results remain recoverable after removal from the catalog.
- The source worker rechecks executor capability before handoff. An incompatible
  executor leaves the accepted job waiting without reserving GPU; a compatible
  executor continues the same ID. The build report advertises the additive
  `assistant-model-access` contract, version 1.

Verification: the final Gateway run passed 24 top-level tests matching
`^Test(DurableAssistant|AssistantCatalog)`, including HTTP permission/selection,
idempotent submission, catalog change/removal and compatible-executor recovery.
Full `internal/config`, `internal/promptassistant`, `internal/buildinfo` and
`internal/inference` package tests also passed. Request-local selection was tested
with 20 concurrent preparations, both text and images, with unchanged defaults.
The compatibility tests reject missing, zero and unknown access-capability versions.
Tests used the disposable, network-none `gateway-assistant-catalog-test-db`.
These are synthetic executor tests, not production activation or model-quality
measurements. No production settings or model grants were changed.

## Administrator Controls

The working tree now includes a per-model permission section on the user's
access tab. Each native form changes exactly one configured model, independently
of generation permissions and other model grants. Empty catalog and unavailable
saved grants have explicit states. A retired model can still be revoked.

The existing administrator route provides authentication, CSRF, target lookup,
no-store responses and protected administrator profiles. The new action reads
only POST fields, rejects duplicate IDs/actions/booleans and malformed choices,
and rejects grants for unknown catalog IDs. Store authorization and atomic audit
remain authoritative. Runtime model tags are not rendered in the form.

Verification on 19 September:

- 30 top-level Gateway tests matching
  `Test(AdminAssistantModel|AdminUserProfile|DurableAssistant|AssistantCatalog)`
  passed with isolated PostgreSQL. New HTTP coverage includes non-admin requests,
  missing CSRF, malformed/unknown/duplicate values, protected admin targets,
  independent grant/revoke, revocation of retired models, query-string tampering,
  target-not-found and exact audit count. Template tests cover empty catalog,
  escaped labels and absence of editable grants on admin profiles.
- 20 browser tests passed on 390, 768, 1440 and 1920px widths, both themes,
  independent persistence, permission POST contents, retired-model visibility,
  administrator view, accessibility and native forms without JavaScript.
- Existing profile regression: 25 browser tests passed, one project-specific
  no-JavaScript test skipped. Existing quotas, tabs, access changes and sessions
  remain covered. The mobile light-theme screenshot was visually inspected.
- `cmd/ui-preview` compiled. Browser evidence is in
  `artifacts/playwright/assistant-admin-models-final/` and
  `artifacts/playwright/assistant-admin-profile-regression/`.
- The disposable `gateway-assistant-admin-test-db` was removed. The synthetic
  `gateway-assistant-admin-preview` remains at `127.0.0.1:18098` for inspection.
  No production schema, configuration, grants, GPU work or services changed.

## User Selection and Recovery

- The assistant panel lists only authorized catalog choices while durable mode
  is enabled. Runtime model tags are not exposed. The choice is saved in drafts,
  request identity and recovery context. Switching it invalidates an old proposal.
- A saved choice removed from the catalog remains visibly unavailable, without
  silently selecting the default. Previously completed results remain accessible.
  Text-only choices cannot submit image references without an explicit switch.
- Definitive pre-acceptance failures (disabled queue, unavailable client or failed
  permission lookup) use 409 in durable mode, leaving no phantom browser job.
  Unknown enqueue failures remain conservative and recover by polling the same ID.
- Offline-executor recovery now fences proven-unsent reserved/resources-ready
  preparation before checking readiness. It releases GPU and marks the linked
  mining lease resume-ready. Unconfirmed resource preparation remains held.
  This proves database recovery behavior, not physical mining resumption.

Verification on 19 September:

- All 462 Node tests passed. The default request/context format remains compatible.
- 34 top-level Gateway tests passed with isolated PostgreSQL, covering model
  access, administrator routes, durable recovery and draft serialization.
  A subsequent targeted run passed the strengthened mining-lease assertions and
  GPU reservation recovery tests.
- New selector scenarios passed in Chromium, Firefox and WebKit at 390, 768,
  1440 and 1920px: 24 tests per browser, 72 total. These include both themes,
  lost receipt/reload, no forced focus, revoked choices, permission rejection,
  image compatibility and legacy-mode hiding.
- Combined assistant/payload browser regression: 39 passed, five deliberately
  skipped viewport-duplicate wire checks. Mobile screenshots were inspected.
- Evidence: `artifacts/playwright/assistant-selector-{chromium,firefox,webkit}`
  and `artifacts/playwright/assistant-selector-regression`.
- The disposable `gateway-assistant-selector-test-db` was removed. Preview
  `http://127.0.0.1:18098/preview/generate?assistant_models=available` uses synthetic
  choices and does not run real models. No production services or grants changed.

## Required Next Work

The real Gateway/worker process flow now passes on a frozen release candidate:
authenticated admin grant, user selection, first POST with a lost receipt,
revocation while running, journal recovery across crashes and owner-only cached
GETs. The model remains synthetic. Container migration and schema-compatible
rollback have also been rehearsed. See
`ASSISTANT_RELEASE_CANDIDATE_2026-09-19.md`; the original UI5 image cannot run on
schema 95, so its separately built schema-compatible rollback is required.

- For future releases, older workers ignore this additive database field. A readiness capability check
  does not prove that no older worker is concurrently attached to the database.
  Stop/remove all old executors during coordinated rollout before enabling named
  choices. Update Gateway and worker together, with rollback fencing and the
  persistent outcome journal.
- Verify the complete admin-to-user flow, permission revocation, real-model
  quality/latency, mobile disconnect recovery, and mining resumption in the enabled
  production mode. The authenticated local flow is verified with real binaries
  and a synthetic model; real-account/model production completion is not claimed.
