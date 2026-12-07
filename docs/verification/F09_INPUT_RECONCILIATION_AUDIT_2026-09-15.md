# F09 Unresolved Input Reconciliation

## Verified Boundary

generation_postprocess_inputs_migration.go retains upload records after job
deletion through ON DELETE SET NULL, with cleanup_blocked initially true.
ReserveGenerationPostprocessInput reserves quota and the uncertainty hold before
transport. Reusing an attempt does not authorize another upload POST.

uploadPostprocessInput can read back an earlier attempt, compare the complete
size and SHA-256, then call VerifyGenerationPostprocessInput. Verification locks
the current authorized dispatch claim before clearing the hold. This recovery
exists; it should not be reimplemented as a generic retry.

The unresolved boundary is a retained record without a usable dispatch claim,
particularly job_id IS NULL. GenerationPostprocessInputForJob joins a live job,
and VerifyGenerationPostprocessInput requires lockPostprocessDispatch. Neither
provides an operator reconciliation path for these orphaned records.

Read-only production counts on 2026-09-15 after the UI release:

- cleanup_blocked postprocess inputs: 0.
- cleanup_blocked inputs with job_id IS NULL: 0.
- all reserved comfy_input_assets: 0.

No current unresolved production input was found. This does not prove future
recovery or justify deleting the retained-record protection.

## Implemented Inventory Boundary

Added Store.AdminUnresolvedPostprocessInputs with exclusive asset-ID pagination,
a 1..100 page limit and nullable owner/job identities. It joins the retained
asset directly rather than requiring a live generation job. It selects only
cleanup_blocked records and performs no mutation. Administrative authorization
is required at the caller.

The local GET /admin/storage/comfy/unresolved-inputs route now enforces admin
access and no-store, rejects mutation methods and malformed/duplicate/unknown
parameters, and accepts bounded limit/after pagination. Responses exclude
dispatch tokens, serialize nullable owner/job IDs as decimal strings, and set
can_cleanup=false for every item. The handler neither contacts ComfyUI nor
modifies the registry. A next_after cursor on a full page may lead to an empty
final page; it does not promise a consistent inventory snapshot.

TestPostprocessInputInventoryHTTPValidation passed in the isolated Go container:
anonymous/user denial, POST refusal, invalid limits, duplicate limits, unknown
parameters, malformed query and unavailable registry.

TestPostprocessInputInventoryHTTPIntegration subsequently passed against real
disposable PostgreSQL, together with the Store and HTTP-validation tests.
It verifies the successful route, two data pages and an empty final page,
exclusion of resolved records, owner ID 9007199254740993 encoded exactly as a
string, null missing owner/job, no dispatch-token disclosure, can_cleanup=false,
no-store and unchanged cleanup holds. The PostgreSQL test container was removed.
Runtime-fenced resolution is still pending. The API is local and not deployed.

## Read-Only Workspace Mode

Added the unresolved mode to the existing ComfyUI storage workspace. It uses
the shared refresh, cursor paging, request cancellation, error recovery, table
and details dialog. Filters without API support are hidden. No checkboxes or
cleanup actions are rendered. Expected sizes are labeled as registry evidence;
no observed file existence or content match is claimed. The frontend parser
rejects invalid identities, duplicate rows, inconsistent cursors and cleanup
permission, and projects only the permitted fields.

storage-unresolved.spec.cjs passed all four Chromium viewport projects
(390/768/1440/1920): exact large owner ID, read-only controls, orphan details,
empty next page, previous page, HTTP failure and refresh recovery, and no
horizontal viewport overflow. The mobile screenshot was inspected. Evidence:
artifacts/playwright/f09-unresolved-ui. API responses in this browser test are
fixtures; real SQL/HTTP behavior was verified separately above.

The autonomous preview now serves two synthetic unresolved records itself,
without a database or installed-service connection. Before this addition the
direct preview URL lacked its endpoint even though mocked browser tests passed.
A new unmocked light-theme scenario prevents that omission from recurring.
Both this scenario and the original interaction/recovery scenario passed all
four viewport projects in WebKit (8/8) and Firefox (8/8), recorded under
f09-unresolved-webkit and f09-unresolved-firefox. This is not a complete
two-theme interaction matrix. Stale-request and broader storage-workspace
regressions remained before the following check. The new mode and API are not deployed.

The existing storage-workspace suite subsequently passed 30/30 Chromium tests
at 390 and 1440, covering cleanup confirmation/recovery, filters/paging,
cross-tab revocation, training protection, missing files, no-JavaScript database
view and malformed responses (f09-storage-regression). A new delayed-response
test materializes the unresolved response before switching back to the registry,
then releases it despite cancellation; it cannot replace the selected view.
All three new-mode scenarios passed 12/12 Chromium checks at four widths
(f09-unresolved-race). No existing application change was required for the race:
the shared request-epoch guard already rejects the late response. This does not
claim the full old-suite Firefox/WebKit matrix or real operator acceptance.

TestPostprocessInputInventoryIntegration passed against real disposable
PostgreSQL: missing owner/job identities, two pages without repeats, exclusion
of resolved records, empty final page, invalid limits and unchanged holds.
The test is selected by the PostgreSQL stage of scripts/test.ps1. This local
implementation is not deployed and does not yet provide the operator workflow
or writer-fenced reconciliation required below.

## Required Completion Work

Added a separate ComfyInputReconciliationRequest contract in internal/updates.
Its purpose is exactly reconcile_input, and its hash binds protocol, operation,
executor, guard journal, per-record version, opaque postprocess input identity
and expected file facts. It accepts only input files up to 512 MiB, rejects
duplicate identities and case-insensitive path aliases, and uses existing safe
path validation. Canonicalization sorts a copied selection rather than mutating
the caller. It is not interchangeable with the numeric-key cleanup request.
The entire internal/updates package passed after these additions, including
canonical stability and rejection tests. No HTTP execution route or permission
to clear a database hold is provided by this contract alone. Executor wiring,
durable observation receipts and atomic database reconciliation remain pending.

The existing integrations/comfyui_gpu_guard storage protocol already blocks HTTP
mutations while held and rejects a hold with active writers, queued execution or
pending receipts. A canceled mutation marks the guard unhealthy even when its
writer counter returns to zero. Reuse this protocol; do not introduce a second
timer-based writer count as proof of quiescence.

Added test_canceled_threaded_upload_can_write_after_handler_exit: a real worker
thread remains blocked after its coroutine is canceled, then creates a file
after the handler exits. Both before and after that late write, storage hold
returns 503 and no maintenance window is granted. The full StorageTests class
passed 24 tests in an isolated network-disabled container. Expected synthetic
handler-failure logs occurred in existing tests. No installed guard or ComfyUI
process was changed. This proves the denial invariant, not operator recovery.

1. Provide a bounded, permission-checked inventory of unresolved records that
   survives job deletion, with exact asset identity and state. Do not expose
   another user's source paths through public endpoints.
2. Bind reconciliation to proof that the relevant upload writer can no longer
   mutate the file. Age, cancellation, one 404, or matching bytes at an instant
   do not establish that proof for ComfyUI's non-atomic upload endpoint.
3. Under that writer fence, observe the exact file and persist an immutable
   reconciliation receipt. Matching bytes and confirmed absence are different
   outcomes; corrupt bytes remain blocked and require explicit handling.
4. Atomically verify asset identity, ownership and unchanged state before
   updating quota/cleanup eligibility. Preserve active-job and external-writer
   protections, and reject stale observations or concurrent replacement.
5. Test late writes, absent/corrupt files, deleted jobs, stale receipts, competing
   reconcilers, access revocation, crash/retry and backup/restore of receipts.
6. Verify the operator flow in an isolated real runtime before production use.

Do not add a timer that clears holds, treat an old HTTP failure as absence, or
weaken the active-dispatch verification method to accept missing jobs. F09
remains open. Real GPU/audio quality acceptance is a separate remaining gate.
