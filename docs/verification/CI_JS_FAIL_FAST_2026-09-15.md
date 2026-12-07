# JavaScript Syntax Gate Fail-Fast

The syntax loop in scripts/test.ps1 used sh -c. Without errexit, a failure
from node --check on an earlier file could be replaced by a successful exit
status from the last file. The enclosing PowerShell check then passed.

The initial correction used sh -ec. It was then replaced with the portable
scripts/check-js-syntax.cjs runner, invoked directly by Node from test.ps1.
It checks sorted JS files with process.execPath, returns the first failing
status and rejects empty directories. No application runtime files changed.

Verified with the exact pinned Node image from the CI script, network disabled
and the repository mounted read-only:

- All current internal/gateway/static/*.js files passed the corrected loop.
- A loop checking a deliberately missing JS path followed by the valid app.js
  returned 0 with the previous invocation and 1 with the corrected invocation.
  This probes command-failure propagation, not a malformed-source fixture.
- Disposable containers were auto-removed; no new images or volumes created.

Hosted CI was not run. F14 remains open. The full release-package test requires
Windows with Linux Docker support; adding it unconditionally to the current
Ubuntu workflow would fail its explicit platform guard. That integration needs
an appropriate runner or a deliberate split of platform-specific verification,
not removal of native Windows artifact checks.

Automated regression coverage in ci-syntax.test.cjs now creates actual malformed
JavaScript fixtures, not merely a missing-file probe. Three tests passed in both
native Windows Node and the pinned Linux Node container: invalid first file then
valid last file; invalid later file with spaces in its path; valid and empty
input directories. The runner passed on all current application JS files, and
the complete native JavaScript test suite passed 453/453. These regressions are
included by the existing CI *.test.cjs selection. No production rebuild needed.
