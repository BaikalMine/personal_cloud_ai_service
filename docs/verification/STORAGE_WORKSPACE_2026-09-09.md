# Storage Workspace Verification

Scope: F11 storage UI and the storage surface of D09. This is a local acceptance
record, not a production rollout or completion of the entire product plan.
Direction: [Storage workspace design](STORAGE_WORKSPACE_DESIGN_2026-09-09.md).

## Implemented Surface

`/admin/storage` has separate ComfyUI, Training and Database categories. ComfyUI
provides a registry/backlog, read-only host-file observations and operation
history. Training distinguishes rebuildable caches and normalized copies from
original models, trained artifacts, active inputs and unmanaged files. Existing
database retention, row/byte estimates, cleanup outcomes and audit export remain
available in a server-rendered fallback without JavaScript.

Registry expected bytes, observed host logical bytes, current-page training
bytes, database bytes and host-confirmed deletion are not combined. Backlog age
uses the server's observation timestamp. Unreadable roots and unknown sizes do
not become zero. Partial scans, changed pagination snapshots, unavailable agents,
expired retention, gallery hiding, referenced inputs and mismatches remain
distinct states.

Selected inspection is read-only. Preparing cleanup saves an exact, bounded,
owner-keyed recovery pointer before POST. Explicit confirmation retains the same
operation ID and request hash. The UI checks current file inspection or the
training preview before allowing confirmation. Source paths cannot be entered
as deletion targets. Browser reload, a lost reply, 404 and closing the dialog
never cause an automatic repeat of deletion. Active operations can explicitly
reconcile the same ID. A server preview cancels on the server; only an unconfirmed
preparation may be retried with the same ID or forgotten locally.

The server supplies confirm/cancel/reconcile capabilities using exact int64 actor
comparisons, operation state, expiry, pruning and restore/opt-in flags. Training
GET keeps its previous HTTP 200 behavior for active operations. Mutation response
semantics remain unchanged. Cross-tab changes revoke actions, including when an
older read returns later. Access loss clears private facts and locks further
operation requests. Terminal results clear only a matching local pointer.

## Implementation Boundaries

- Go templates and shared controls/theme/Lucide/native dialogs are retained.
  `storage.css` owns the layout; the old storage section in `style.css` is removed.
  No framework or runtime dependency was added.
- `storage-state.js` is the pure state/recovery model; `storage-operations.js`
  owns the durable operation dialog; `storage.js` owns list and inspection reads.
- All four new static assets are registered in real Gateway handlers and the
  asset-version input list. Tests compare their served bytes with embedded data.
- The synthetic preview has per-session in-memory records and does not connect
  to a database, installed agent, ComfyUI, mining or GPU resources. Preview cleanup
  changes only those synthetic records. It is not host-deletion acceptance.
- Host/Store safety evidence remains in the earlier ComfyUI and Training storage
  verification documents. This stage does not change executor deletion rules,
  journal fencing, backups or production configuration.

## Browser Acceptance

Final runtime sources passed:

| Suite | Scope | Result |
| --- | --- | --- |
| Chromium storage | 390, 768, 1440, 1920px | 60 passed |
| Firefox storage | 390 and 1440px | 30 passed |
| WebKit storage | 390 and 1440px | 30 passed |
| Shared theme regression | all existing routes, light/dark, 390 and 1440px | 4 passed |
| Node pure-state and frontend contracts | all JS test files | 202 passed |

Covered flows include filters, empty results, paging, protected objects, exact
selection, inspection mismatch, missing files with zero freed bytes, cancellation,
expiry, lost preparation, lost confirmation, 404 recovery, reconciliation,
cross-tab changes including a late read, blocked browser storage, unavailable
agents, incomplete scans, changed cursors, malformed inspection and revoked access.

Both themes, 320px confirmation, an enlarged-layout equivalent of a 1280px screen
at 200%, no-JavaScript database facts, keyboard tab navigation, native modal
focus, reachable footer actions, 44px row actions, viewport/text overflow and
serious/critical axe findings were checked. Rendered screenshots were inspected
at mobile, tablet, desktop and wide sizes. No existing screenshot baseline was
rewritten; artifacts preserve the actual rendered states.

Final artifacts:

- `artifacts/storage-ui-accepted/`
- `artifacts/storage-ui-firefox-final/`
- `artifacts/storage-ui-webkit-final/`
- `artifacts/storage-ui-theme-regression/`

Initial visual checks found invalid definition-list notes, lost close focus,
the old mobile table transformation intercepting checkboxes, and clipped row
actions. These were fixed and the full affected suites were repeated. The full
server run also caught omitted production static routes and an obsolete audit
button label assertion; registration and the rendered contract were corrected.

## Server Verification

Exact actor capabilities (including adjacent IDs above 2^53), ownership loss,
expiry, pruning, system operations, read-only restores and disabled new cleanup
are tested in `storage_capabilities_test.go`. Template tests retain database
facts and verify exact owner/CSRF attributes. Real asset handlers/versioning have
their own tests. Full `go vet ./...` and Windows amd64 `CGO_ENABLED=0 go build
./...` passed; cross-built programs were not installed or executed.

Final acceptance with no further runtime edits:

- Full `go test -p 1 -count=1 -timeout 240s ./...` with PostgreSQL and
  `COMFY_GUARD_TEST_PYTHON=python3`: all packages passed. Database 43.246s,
  Gateway 105.291s, Store 40.156s, update-agent 3.498s.
- Addressed `-race -count=2` Gateway storage operation, capability, observation,
  template and asset checks passed in 18.471s with the same isolated PostgreSQL.
- Full vet, Windows build and `git diff --check` passed.
- The final test DB was verified as network `none`, without published ports or
  persistent mounts, with tmpfs-only data, and removed. Shared module/build caches
  and preview services were retained.

The initial repeat exhausted a reused 512MiB tmpfs test DB; that database was
discarded and the accepted full run used a fresh, network-isolated 2GiB tmpfs DB.
No test was disabled or weakened for that environment failure.

## Remaining Rollout

Production, installed agents, real files, ComfyUI and GPU/mining processes were
not changed. Cleanup opt-in remains unchanged/off in the working configuration.
Installed-agent compatibility, production backup/restore and release acceptance
remain in F11/F14/D10. Other D09 surfaces and the later roadmap items remain open.
