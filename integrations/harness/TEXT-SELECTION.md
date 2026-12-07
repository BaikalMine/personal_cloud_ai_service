# Text Selection Boundary

The boundary-clipping version deployed on 2026-11-11 caused an Android
regression: extending a selection could reset its start to the beginning of the
chapter. The replacement described here is staging only; it removes passive
selection manipulation. Historical deployment receipt:
`artifacts/harness-selection-20261111/RELEASE.md`.

The canonical browser implementation lives between `TEXT_SELECTION_START` and
`TEXT_SELECTION_END` in `ui/client.template.js`. It is intentionally inline so
existing overlay build recipes do not acquire a missing-file dependency.

- TXT/code, Markdown, plain fallback, document navigator and conversation have
  independent scopes for explicit Ctrl/Cmd+A.
- File toolbar, filename, tabs and navigator controls are not selectable chrome.
- Native selection endpoints are never rewritten on selectionchange, pointer
  events, scrolling or copying, including transient cross-pane ranges.
- There are no selectionchange or pointer listeners and no cached selection owner.
- Ctrl/Cmd+A uses the focused reader before a stale selection in another reader.
- Inputs, textareas and nested contenteditables retain native editing behavior.
- Hidden/inert content and content behind a modal cannot own a selection.
- No text is logged or transmitted.
- Effect disposal removes the single keyboard listener.

Browser regression test:

```powershell
node --test integrations/harness/text-selection-ui.test.cjs
```

The synthetic test reproduces unbounded Select All before installing the fix.
It checks 390px and 1440px, toolbar exclusion, unchanged page-wide selection
ranges, backward extension, exact mid-chapter starts, native copy shortcut,
modal/focus behavior, editable controls and cleanup. The copy test cancels the
default copy after observing the selected fragment, so it does not alter the
user's system clipboard. These checks do not simulate Android's native
selection handles or certify selection preservation when a live file is replaced.

Candidate overlay: `Dockerfile.text-selection`, based on the currently deployed
selection-r2/r3 images. Replacement tags are `20261111-selection-native-r2` for
both admin/users. This replacement has not been deployed.
