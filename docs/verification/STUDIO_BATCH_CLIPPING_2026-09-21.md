# Studio Batch Clipping

The empty strip between advanced settings and result collections was the clipped
batch-variant switch. The bounded desktop editor used implicit `auto` grid rows;
the batch section's `overflow: hidden` allowed its row to shrink below its content.

The editor now uses `grid-auto-rows: max-content` and `align-content: start`.
This preserves section heights while keeping the existing scroll container and
mobile document scrolling. No controls, generation settings, or backend changed.

Verification:

- New Playwright regression failed for both image and AIHUB on desktop before the fix.
- All eight cases passed after the fix, across 390, 768, 1440, and 1920px.
- Checks cover contained labels/controls, batch toggle, editing the count, and hit testing.
- Desktop collapsed and mobile expanded screenshots inspected.
- All 28 adjacent regression cases passed: mobile dock, notification overlay,
  configuration summary, and batch count editing (36 total passing cases).
- Artifacts: `artifacts/studio-clipping-before`, `artifacts/studio-clipping-after`,
  `artifacts/studio-clipping-regression`.

Deployment is pending: production still has an active generation. This CSS change
is not included in the already-frozen assistant release-7 candidate and needs a
new scoped candidate. Do not edit that candidate's source manifest in place.
