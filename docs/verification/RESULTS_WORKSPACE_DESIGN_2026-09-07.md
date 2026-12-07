# Results Workspace Design

## Thinking Gate

- Project: an existing private AI workbench, partly through a product redesign.
  Creators inspect generated images/videos, compare variants and reuse materials;
  the same people may prepare LoRA datasets. This is a library/object inspector,
  not a marketing page or a graph editor.
- Business objects: retained media, source generation, submitted execution,
  observed output, collection, reference role, dataset and dataset revision.
- Entry: Results navigation, a returned generation, or a result deep link.
  First decision: find/select the material. Success: inspect the complete image
  or video and send that exact material to the chosen compatible destination.
- Information priority: media; concise identity/time/type; action; requested and
  observed facts; origin/retention; expandable technical evidence. Human Russian
  labels precede workflow IDs, node classes, hashes, raw JSON and backend states.
- Recovery: retain filters/selection while returning; abort stale reads; explicit
  retry for failure; no automatic generation/import POST after uncertain replies;
  visible missing/expired source. No substitution of another or newer result.
- Mobile primary action: inspect the selected result, then Use or Download.
  Metadata is a separate reachable view; action controls never overlap the media
  or scrolling inspector. Native dialogs provide background inertness and focus.
- Foundation/reference: existing Go templates, shared controls/theme and Lucide;
  follow DESIGN.md/FRONTEND_CONTRACT.md. No framework or visual-system migration.
- Risks: overfull tile actions, hidden filters with invisible effects, disclosure
  menus clipped by card overflow, awkward A/B on mobile, stale async mutations,
  sensitive media requests before reveal, media failing under a fixed timestamp.
- Verification: pure state/geometry tests, server ownership/version/idempotency
  tests for any new import API, real-image/video preview fixtures, both themes at
  320/390/768/1280/1440/1920 and 200% zoom, keyboard/focus/axe, Chromium/Firefox/
  WebKit, retained gallery/repeat/editor regressions. Actual GPU quality is separate.

## Art Direction

Thesis: a quiet contact sheet whose selected result opens into a precise viewing
desk. Neutral shared surfaces keep the actual image/video colors dominant.

System: shared 13px labels, 14px controls, 12px secondary facts, compact page and
section headings; 44px targets, 8/12/16/24 spacing, low-radius media tiles. A
secondary collection rail, compact toolbar and unframed inspector encode the
actual task hierarchy. Mobile reorders decisions instead of stacking every block.

Signature: a media-first full-height viewer paired with a requested/observed
passport and linked A/B view. The deliberate departure from the current design
is removing prompt/seed/tag/action walls from every tile; they remain inspectable
without losing the library position. Motion is limited to direct zoom/pan/play;
no decorative animation or narration of the interface appears in product copy.

## Scope And Boundaries

Preserve collection/tag/pin/favorite/hide/export APIs, saved generation editing
and the checked repeat dialog. Pinning is retention; favorite is organization.
Hide confirmation must explain loss from Results and reuse, not promise immediate
physical deletion. Opening a result or its passport never submits a job.

Use the actual submitted execution and separately observed output measurements;
keep legacy missing evidence explicit. Do not infer old hashes/parameters from
current workflow definitions. Stable media IDs, never array positions, identify
navigation and transfers. The viewer may read full output measurements only for
the currently selected source, not as a per-tile fan-out.

D05 includes compact tiles, visible/resettable filters, multi-selection actions,
neighbor navigation, fit/zoom, inspector, synchronized A/B and compatible reuse
including a LoRA dataset. Independent postprocessing remains F09 backend work;
do not ship a fake Improve action that reruns the main sampler or only changes
the appearance of the preview.

Old gallery-owned CSS and viewer/compare JS must be removed when replaced.
Keep generation/dataset viewers outside this migrated boundary unchanged unless
a shared helper is deliberately extracted with their behavior covered by tests.

## Baseline

The existing 1440px gallery was rendered at the retained local preview. Its first
media row starts about halfway down a 1000px viewport, the tile metadata continues
below the viewport, and the demo uses SVG placeholders. The implementation must
bring actual image/video fixtures into the affected preview, reduce repeated
metadata, and make full details available in the inspector instead.
