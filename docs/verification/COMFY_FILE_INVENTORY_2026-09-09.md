# ComfyUI Host File Inventory - 2026-09-09

F11 local implementation. Production, installed agents, ComfyUI, GPU execution
and configuration are unchanged. This is a read-only observation endpoint, not
an extension of the deletion candidate catalog.

## Contract

- Authenticated agent GET `/v1/comfy-asset/inventory` scans only configured
  input/output roots. Empty/relative configuration is rejected; a missing root
  is distinct from an empty existing directory. Requests cannot supply a root.
- Admin GET `/admin/storage/comfy/files` accepts kind, case-insensitive search,
  limit 1-100, cursor and snapshot. Unknown/duplicate arguments are rejected.
  Responses are private (`no-store`); ordinary users cannot inspect host names.
- Traversal uses `os.Root`, directory identity checks and bounded directory
  reads. Symlinks and Windows reparse points/junctions are reported as links,
  never traversed. Nonregular/unavailable entries have unknown size.
- The scan stops at 20,000 visited entries and depth 32. Limit, unreadable path,
  observed directory change and root failures set an explicit incomplete state.
  Scanning is bounded by context and the agent's 20-second request deadline.
- Sorted pages share a metadata snapshot digest tied to physical root, kind,
  search and observed entries. Changed metadata/root/search returns 409 instead
  of mixing pages. The client rejects malformed IDs, paths, counts, ordering,
  cursor loops, unknown fields, trailing JSON, oversized bodies and redirects.
- The database classifies each displayed path against input reservations,
  output ownership, pending tombstones and archived ComfyUI media. Comparison
  ignores case conservatively and normalizes historical backslashes. Both
  `registered_path` and `unregistered_path` always have `can_cleanup=false`.

## Meaning And Limits

Counts and logical bytes describe the observed input/output tree, not database
records, physical allocation or freed disk space. Hard-linked files can each
contribute their logical length. Link targets, empty directories and other
ComfyUI directories are not included in file bytes. An incomplete scan reports
only the observed subset; zero does not mean the missing/unavailable root is
empty. Search narrows matching entries, not the whole-root byte total.

Metadata can change during or after an observation. Matching metadata is not a
content hash; a same-size replacement with a preserved timestamp may not change
the snapshot. Registry classification is a later database read, not an atomic
filesystem/database snapshot or proof of ownership. Unregistered paths may be
active, externally managed or historical. Neither classification authorizes
inspection-by-arbitrary-path, deletion, quota changes or journal initialization.

## Verification

- Full Go/PostgreSQL suite passed: database 33.470s, Gateway 107.129s, Store
  41.613s, updateagent 3.566s and updates 0.096s, plus the remaining packages.
- Two addressed race passes succeeded for agent, client, Store and Gateway.
  After the final trailing-separator refinement, agent/client race count 2
  passed again (1.150s/1.103s). No database runtime/schema changes were required.
- Native Windows tests passed three times on the final sources, including
  child/root junctions with and without a trailing separator. Symlink creation
  was unavailable on Windows; real junction tests ran, and Linux symlinks ran.
- Coverage includes 225-file pagination, search, changed metadata/search,
  repeated cursor rejection, read-only bytes/registry, missing/rejected roots,
  entry limits, cancellation, bearer/admin access, malformed queries/responses,
  redirects and input reservation/ownership/tombstone/media classification.
- Full `go vet ./...`, final Windows amd64/CGO-off `go build ./...` and
  `git diff --check` passed. All command sessions completed.

The temporary PostgreSQL container was verified as network-none, no host ports,
no persistent mounts and tmpfs-only, then removed. Existing preview/production
containers and cache volumes were left untouched. No deployment was performed.

The storage workspace and installed-agent/production acceptance remain open.
