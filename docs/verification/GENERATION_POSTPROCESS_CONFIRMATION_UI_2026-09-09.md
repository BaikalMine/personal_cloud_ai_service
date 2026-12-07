# Independent Postprocessing: Confirmation, Recovery And UI

Status: implemented and verified locally. This completes the HTTP/UI connection
to the previously verified quote, source, receipt and dispatcher code. It does
not close F09 or authorize a production/GPU rollout.

## HTTP Confirmation

`POST /generate/postprocess/confirm` accepts only CSRF, the exact request ID and
the quote's lowercase SHA-256 confirmation digest in a bounded 8 KiB form.
Duplicate/unknown fields, query/body mixing, wrong methods and malformed values
are rejected. Authentication and current service/family access remain server-side.

The first acceptance verifies the encrypted owner-bound quote, its expiry,
the exact original source and optional reference bytes, full-frame facts, live
node schemas and freshly inspected RIFE checkpoint hashes. A changed source,
component or schema cannot be silently substituted. The shared preparation slot
also covers these expensive checks. Expiry is checked again before the Store
transaction creates the one durable child.

An accepted retry reads the same receipt and child without repeating expensive
inspection or minting another ID. Child deletion retains its original public ID
and reports `removed`; it never permits a new child through the same request.

## Publication Recovery

Acceptance and queue publication are distinct durable steps. After acceptance,
the handler attempts the existing atomic Store publication operation: current
rights, source identities, quota reservation and common dispatch queue insertion.
A transient publication failure does not turn durable acceptance into a false
rejection. When readback succeeds, HTTP returns the accepted receipt with the
same typed job and `publication_pending` state.

The normal generation reconciliation loop resumes accepted, unpublished
postprocessing jobs after the browser leaves or the App restarts. It revalidates
the owner-bound encrypted intent before charging. Status and discard endpoints
remain read-only with respect to queue publication; an unaccepted quote never
enters this recovery path.

Permanent rights/quota/source/intent failures first acquire a Store failure
fence that applies only to the matching unpublished waiting child. Resource
release then uses the ordinary generation lifecycle. The durable error code
survives incomplete release so restart can finish it. A stale failure cannot
close an already queued/submitted/cancelled job or undo another publication.

## Available Operations And References

`POST /generate/postprocess/options` independently decodes the exact source and
reads the live installed node catalog. Bounded exact size pairs, compatible
qualities, color methods and interpolation multipliers go through the same
planner/schema gate as a quote. Interpolation is offered only when the configured
host returns a fresh verified observation for that allowlisted checkpoint.
Missing, stale or mismatched observations do not become available operations.

An operation that needs resizing first carries `requires_upscale` and a valid
exact size/quality pair. These are operation choices, not proof of the resulting
output or a guarantee that every arbitrary combination fits the workload limits;
the combined quote is authoritative. Source access/identity is rechecked after
inspection. No receipt, quota or job is created by this endpoint.

Options and new quotes have independent three-second rate windows so a quick
options-to-quote transition is not rejected by its own preceding request. Both
still share one heavy preparation slot per App, as does first confirmation.

`GET /generate/postprocess/references` returns only owner-scoped, retained,
completed PNG/JPEG/WebP result metadata, filtered by current family rights and
source-size bounds. Hidden, expired, deleted-job and foreign files are excluded.
Search is literal and bounded. A descending media-ID cursor advances across at
most 50 scanned rows even when permission filtering excludes a row. A 51st row
indicates another page. IDs and cursors are canonical positive int64 strings;
they never pass through JavaScript Number. Pending visual classification counts
as sensitive. The endpoint does not materialize or thumbnail every result.

## User Journey

Gallery card actions and the full viewer open the same native Improve Result
dialog. The existing original media is shown with contain-fit, not regenerated.
The user selects size/quality, video-only motion and optional color transfer.
Color exposes a separate searchable/paginated reference picker and strength.
Only the selected reference may load full image bytes, after sensitive reveal
where required. Closing/backgrounding clears image sources, stops video and
aborts disposable reads. Retention deadlines disable stale selections.

The dialog preserves the studio draft. It shows measured original dimensions
separately from requested dimensions/FPS, then the quote's cost and deadline.
Only explicit confirmation creates/accepts work. A successful receipt links to
the same task; delayed publication remains a server recovery responsibility.

An owner-scoped sessionStorage pointer is persisted and read back before both
quote and confirmation POSTs. It includes the original request ID, exact source
and reference IDs, selected options and phase, but no media bytes or credentials.
Unknown responses, reloads and even status 404 cannot silently clear it or enable
a new request. Editing requires a successful discard fence; a concurrent accepted
result is reported as accepted rather than replaced. Storage failure prevents
the outgoing mutation. Closing a dialog does not abort/forget its mutation.

The presentation uses the shared SSR templates, tokens, Lucide icons, native
controls and focus helper. Desktop retains the source while scrolling choices;
phones keep actions outside the scrolling body. The viewer action row wraps its
primary action at 380px and below so all utility controls remain reachable at
320px. New JS/CSS assets are explicitly registered and version-hashed for the
production listener, not only served by the preview.

## Verification

- Full uncached Go suite with isolated PostgreSQL16: passed. The final backend
  run completed gateway in 85.935s, store in 26.209s and database in 19.663s.
- Race checks for postprocessing/common generation dispatch: passed, store
  19.085s and gateway 55.010s.
- Final `go vet ./...`: passed on 2026-09-09 after transient approval timeouts.
- JavaScript suite: 192 passed, including nine pure postprocessing-controller
  tests. Covers persistence-before-send, coalescing, exact large IDs, mismatched
  replies, 404, expiry, discard/accept races and close versus mutation behavior.
- Final Chromium: 187 passed, nine intended skips across 390/768/1440/1920.
  Includes 48 new-dialog cases plus gallery, repeat and typed-view regressions.
- Final Firefox and WebKit: 24 new-dialog cases passed in each engine at 390/1440,
  including explicit 320px cases, video, reference sensitivity, storage failure,
  late responses, reload and the bundled preview without execution.
- Screenshots inspected for both themes, desktop/mobile form composition, full
  source/ref media and the final 320px viewer action row. Serious/critical axe
  violations in the tested dialog state: none. Existing baseline images were
  not regenerated for this increment.

HTTP/Store integration tests include concurrent confirmation, source/schema/
rights/expiry changes, accepted child deletion, injected queue-write failure,
read-only status/discard, App restart and permanent publication failures. Source
options tests decode a real FFmpeg video and call the actual host inspection
client against bounded HTTP fixtures. Reference tests cover 55 IDs above 2^53,
pagination, literal `%`/`_` search, ineligible files and owner/family boundaries.

The local preview is `http://127.0.0.1:18097/preview/gallery`. Its bundled files
are actually decoded for demo source dimensions; installed-operation choices
are presentation fixtures. Its confirmation endpoint explicitly refuses real
execution. It has no production Store, model inspection, GPU or quota effects.

The temporary confirmation-test database and network were removed after all
checks. The preview was recreated on Docker's ordinary bridge network and its
localhost page returned HTTP 200. Other previews and production were untouched.

## Remaining F09 Acceptance

Real operation outputs, exact dimensions/rational FPS/held tail and source audio
still need controlled installed-runtime acceptance through the explicit
maintenance/release gate. Audio is not yet fully decoded by the source admission
path; current frame/pixel evidence must not be presented as audio preservation.
Unknown input-upload reconciliation, full runtime/permission matrices and rollout
remain open. No production service, ComfyUI process or GPU workload was changed.
