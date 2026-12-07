# F09 Authenticated Postprocess Quotes

## Scope

`generation_postprocess_quote.go` connects the bounded full source decoder,
allowlisted planner, live node schemas and configured file observations to the
existing durable postprocess receipt store. This is internal preparation, not
an exposed endpoint. No ComfyUI upload, GPU operation, quota reservation, queue
admission or submission is performed. F09 and the overall roadmap remain open.

## Authenticated Contract

- Dedicated purpose/version envelope, encrypted with AES-GCM and AAD binding
  the purpose, owner ID and request ID. Ordinary generation ciphertext cannot
  be interpreted as this operation. The receipt stores the SHA-256 of canonical
  plaintext; its owner, request, expiry and exact source snapshots must match.
- IDs remain decimal strings in JSON, including values above 2^53. Parsing is
  size-bounded and rejects unknown fields, trailing values, duplicate fields
  and noncanonical representations. There is no caller-supplied graph, prompt,
  seed, sampler or model-family field.
- Source and optional independent image reference carry the exact parent/media
  identities, measured SHA-256, separate archive hash, MIME/size and complete
  decoded measurement. The actual producer calls the real bounded decoder, not
  a client-provided facts adapter. Returned private materializations are closed
  on both success and failure. A measured legacy source hash is never dropped.
- The operation options, resulting planner values, versioned workload policy,
  image/video template and own cost of one are bound. The graph is regenerated
  from the allowlist and checked against its digest, never loaded as arbitrary
  saved graph JSON. Base sampling quality ceilings do not restrict final RTX;
  the independent 2x, geometry, frame/FPS and tensor-workload guards still apply.
- Only schemas of used nodes are bound. Runtime input-upload choice lists and
  display/category/fingerprint metadata are removed on a deep clone; shared
  catalog maps are not modified. Operational fields, module identity, dynamic
  options, output types and video encoder settings are retained. Unrelated
  nodes or changed upload lists do not invalidate the plan.
- New preparation requires a successful live catalog read. Last-known-good
  fallback is not accepted as current availability. RIFE additionally requires
  a configured observer with a complete, exact-request response and nonempty
  verified file observations checked within one minute of quote creation.
  Filename choices alone cannot authorize automatic downloads. Operations with
  no declared file components carry no synthetic model-file attestation.
- Quote creation/expiry use UTC microsecond precision and a five-minute window.
  Existing identical requests return the original ciphertext and deadline,
  including after a Gateway restart without consulting the current catalog.
  Changed intent under the same ID conflicts. A concurrent winner is recovered
  only if its stored intent matches. Cancelled receipts remain cancellation
  fences. Current account/service/family rights gate replay.
- Expiry is a confirmation deadline, not an execution deadline. Expired quoted
  receipts cannot be reused; accepted receipts can be inspected for recovery.
  Saved quote readback is not a fresh source-availability assertion. Store
  confirmation and eventual dispatch must perform their own current checks.

## Evidence Boundaries

Quote input names are deterministic logical owner/request/hash references. They
are NOT proof that those paths were uploaded or read by ComfyUI. The subsequent
input-preparation increment uses separate per-dispatch-attempt runtime names and
records the exact source-to-copy mapping; see `GENERATION_POSTPROCESS_INPUTS_2026-09-08.md`.
The schema binding
does not attest installed Python implementation bytes or RTX engine internals.
RIFE observations bind configured checkpoint file bytes, not all GPU runtime code.
Pixel decoding still does not validate audio. No rendered GPU output is asserted.

The store copies the exact quote ciphertext into the accepted child, retaining
the postprocess template/workflow and source sensitivity. The child is deliberately
not dispatch-queued yet. Output sensitivity inheritance and final sink selection
remain dispatcher/collector work, not a claim made by this quote increment.

## Verification

Targeted quote tests passed, including a real retained PNG source and independent
PNG color reference through native decoding and isolated PostgreSQL. The initial
integration fixture incorrectly inserted two prompt events for one parent job;
it was corrected to use a separate reference parent, and the rerun passed.

Covered cases: image/video envelope roundtrip; exact large IDs; authenticated
owner/request/purpose separation; altered sources, options, policy, cost, graph,
schema and component evidence; malformed/extended JSON; source proof versus
stream metadata; schema drift scope and cache immutability; RIFE missing/stale/
empty/mismatched observations; accepted versus unaccepted expiry; persisted
restart recovery; changed intent; stale-catalog rejection; hidden source; account
revocation and discard during preparation; sensitivity from a separate reference;
unchanged ciphertext in the child; no early child, upload, submission or spool leak.

Full uncached `go test -p 1 -count=1 ./...` passed with the isolated PostgreSQL16
database (gateway 50.671s, store 20.474s, database 17.568s). After consolidating
the unchanged planner/policy limit constants, all targeted postprocess tests
passed with `-race` and the same database (gateway 5.160s). `go vet ./...` passed
with networking disabled. Final `gofmt -l` returned no filenames; the tracked
whitespace check passed (only existing Windows CRLF-conversion warnings).

After all commands completed, network inspection showed only the temporary
PostgreSQL attached. `gateway-f09-quote-db-20260908` and
`gateway-f09-quote-tests-20260908` were removed successfully. No required test
command remains running. No browser test was run for this non-UI increment.

## Remaining Integration

- Shared dispatch preparation, current access/schema/file checks, own quota and
  GPU/mining admission, namespace upload and readback hash verification, execution
  evidence and existing uncertain-response recovery. No second transport lane.
- Bounded HTTP API and aggregate in-flight quote/materialization limits, durable
  pending limits, expiry cleanup with tombstones, confirmation/recovery UI.
- Intended output sink 6, sensitivity/lineage projection, actual output dimensions,
  FPS, audio and source preservation, browser/user acceptance and rollout.

Production, existing previews, ComfyUI, mining and GPU execution were untouched.
