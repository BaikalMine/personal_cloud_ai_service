# Storage Workspace Design

F11/D09. Existing private AI Gateway, administrator operations surface.
The user arrives from Operations or navigation to diagnose space consumption,
choose a category, inspect records, review a precise cleanup and confirm it.
Success is a host-confirmed outcome or an honest unresolved operation, never
an inferred deletion. Mobile retains selection actions and uses native dialogs.

Keep Go templates, shared theme/controls/shell, Lucide and native tables/dialogs.
Replace only the old database-only storage composition and its page CSS owner.
No framework migration, deployment, agent installation or real file deletion.

## Direction

Quiet technical workbench: unframed category tabs, compact facts and grouped
rows. Neutral surfaces, semantic mint/cyan/amber/coral accents. The signature is
the explicit separation of database records, observed host files and confirmed
physical deletion. Do not add a combined byte total across these scopes.

The deliberate layout choice is a full-width table with an on-demand inspector,
not a permanently narrow secondary column. Long filesystem labels need width;
mobile opens the same facts in a bounded dialog with reachable actions.
Motion is limited to loading feedback; no auto-refresh of large inventories.

## Behavior

- ComfyUI: tracked registry/backlog, read-only host-file observation and durable
  operation history. Retention and gallery hiding remain distinct. No untracked
  host file becomes a deletion candidate. Missing sizes are not zero.
- Training: observed objects by kind, source models and trained artifacts
  protected, rebuildable objects selectable only when the host allows it. Page
  totals are explicitly page totals; no all-host claim from partial scanning.
- Database: existing byte/row/policy/cleanup facts remain server-rendered and
  accessible without JavaScript, in a separate category.
- A selected dry-run is read-only. Cleanup creates a durable preview under a
  browser-generated ID; explicit confirmation sends that exact request hash.
  Persist the owner-keyed recovery pointer before mutations, verify readback,
  and retain it after ambiguous responses, 404, reload or closing the dialog.
- Recovery reads the same operation or explicitly reconciles it. No automatic
  resubmission of deletion. A preview cancel is a server decision; local removal
  never masquerades as cancellation. Cross-tab pointer changes revoke actions.
- Action capabilities come from the server, not lossy numeric actor comparisons.
  Raw hashes/IDs are secondary details, never the primary state labels.

## Verification Plan

Pure state/recovery tests; real handler capability tests; preview APIs with
synthetic records; Playwright interactions, lost replies, readonly/offline,
empty/partial/long lists and lifecycle outcomes. Check light/dark at
390/768/1440/1920, 320px, keyboard/focus, 200% sizing, axe, and Firefox/WebKit
critical flows. Review screenshots before updating intentional baselines.
