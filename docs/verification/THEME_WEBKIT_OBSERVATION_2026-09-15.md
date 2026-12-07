# WebKit Theme Observation, 15 September 2026

Status at 13:28 Moscow: the reproduced body-CSSOM discrepancy has been
distinguished from an unstyled rendered login page. The theme/CSP test now checks
the rendered canvas owner and visible controls. No product source or release
artifact was changed. This does not complete D01/D10 or production deployment.

## Evidence

The original test asserted the computed background of `document.body`. On
Windows WebKit 2336, Playwright 1.62.1, that object sometimes reported a
transparent background, empty inherited custom properties and default font,
although the root and descendant controls had the expected theme.

A 27-case diagnostic compared direct preview, a loopback proxy without CSP and
the same proxy with the unchanged Gateway CSP, across system/light/dark choices.
Eleven initial mismatches remained after either a delay, a body geometry read or
two animation frames. They disappeared after Playwright's ordinary screenshot.
No page, console or request error was observed in those diagnostic cases.

Reading the installed Playwright source explains why the screenshot cannot be
treated as a passive observation here. `inPagePrepareForScreenshots` inserts a
temporary `body {}` stylesheet when `shouldToggleStyleSheetToSyncAnimations`
is true; the WebKit delegate returns true. This occurs even with animations
allowed and can invalidate computed style. The relevant installed source is
`node_modules/.pnpm/playwright-core@1.62.1/node_modules/playwright-core/lib/coreBundle.js`
at lines 21080-21086, 21309-21313 and 47532-47533. No dependency was patched.

A separate automatic-video run made no screenshot calls and added no page CSS.
It covered 24 cases: direct/CSP, 1440x900/390x844, system/light/dark preferences,
with and without JavaScript. The emulated OS was light. After load and one second
of observation, six JavaScript-enabled cases still had the body-CSSOM mismatch.
All 24 had the expected root canvas, visible login field colors, valid field
geometry, no viewport overflow and no captured browser errors.

Frames were decoded from the recorded WebM files using the already-installed
ffmpeg. Four pixels per final frame checked three unobstructed canvas locations
and the visible input interior against the intended palette, allowing at most
four channel levels for video compression. All 24 frames passed at their exact
configured dimensions. The dark mobile CSP frame and light desktop CSP frame
were also inspected visually: both were styled, readable and correctly laid out
despite their concurrent body-CSSOM mismatch.

This evidence supports an observation discrepancy for this tested setup, not a
general claim that every WebKit rendering issue is harmless. The underlying
WebKit implementation defect has not been isolated or fixed upstream.

## Regression Check

`tests/ui/theme-browser.spec.cjs` now checks the root canvas background and the
visibility, background and foreground of the actual login field before any
screenshot. It checks the live manual change as well as persistence after reload,
and keeps the existing system/manual no-JavaScript fallback cases. The diagnostic
body/style-sheet capture remains available on initial assertion failure. No CSS
injection, screenshot warm-up, retry-on-failure or exception filtering was added.

Final native Windows runs, with no failures or skips:

- WebKit: 20 consecutive repetitions, 45.2 seconds.
- Firefox: 5 repetitions, 21.6 seconds.
- Chromium: 5 repetitions, 8.0 seconds.

An initial command selected no tests because its grep was anchored to the wrong
full-title prefix; that command is not a passing test run. A first diagnostic
launch used the wrong browser directory and was terminated; subsequent runs used
the existing local runtime and closed their browser/proxy processes normally.

## Artifacts And Limits

Under `artifacts/theme-matrix-20260915/`:

- `layout-probe.cjs`, `layout-probe.json`, `layout-*.jpg`.
- `video-probe.cjs`, `video-probe.json`, `videos/*.webm`.
- `video-frame-*.png`, `video-pixel-checks.json`.
- `webkit-canvas-final`, `firefox-canvas-final`, `chromium-canvas-final` reports.

Only fixture data at the existing native preview on port 18096 was used. At
13:28 all 1,107 working application source files matched the frozen candidate's
manifest. Test/docs changes are outside that application snapshot. Docker was
not restarted or used for these checks; its VHDX remained 41,410,363,392 bytes.

The final-frame checks are not first-paint or slow-network flash acceptance.
The subsequent [installed-login delayed-asset check](THEME_FIRST_CONTENT_2026-09-15.md)
records 48 cases and its remaining strict Chromium failures; it does not close
full first-paint acceptance either.
Full theme/state/role/task coverage, real-device keyboard/zoom, usability and
the installed-production smoke remain open. The cancelled UAC attempt was not
reused; no new installation request or service restart was issued in this block.
