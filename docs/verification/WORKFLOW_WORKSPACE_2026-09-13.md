# Models And Workflow Workspace

Date: 2026-09-13. Scope: the Models and Workflow surface of D09. This is local
implementation and verification, not production deployment or completion of
all D09, D10, F14 or the product roadmap.

## Delivered

- A compact compatibility table shows scenario, model/catalog filename,
  manifest version, definition ID, preflight conclusion and graph node count.
  Problems remain before compatible scenarios. A failing optional-processing
  scenario does not relabel every scenario for that model as unavailable.
- Manifest identity is resolved by the exact definition, not a shared template
  ID. Flux2 text has no manifest version and is explicitly shown as unversioned;
  it does not inherit the version of Flux2 edit.
- Required node classes come from the assembled graph. Missing classes sort
  first. Optional branches come from the existing manifest conditions/toggles;
  unconditional branches such as Krea2 identity are not mislabeled optional.
  Branch counts describe class presence in the catalog, not successful execution
  or even full input-schema compatibility of an inactive branch.
- The existing generationExecutionComponents parser supplies names of model,
  encoder, VAE, LoRA and other recognized files actually named by the graph.
  No second filename parser, file inspection, hash observation or GPU run was
  introduced. File names and class/field/node references are in the disclosure.
- Server-side search covers scenario/model/version, files, classes, modules,
  optional branches and diagnostic input names. Family/state filters preserve
  total counts; explicit refresh retains the URL filters. Unknown filters are
  normalized, query length is bounded and output is HTML-escaped.
- Native GET/POST forms and disclosures work without JavaScript. The existing
  admin guard and CSRF-protected refresh remain; no new polling, installation,
  generation request or ComfyUI write is added. All upstream calls in the HTTP
  test are asserted to be GET /object_info.
- Fresh cache, last-known-good, unavailable catalog and empty filtered results
  remain distinct. The stale banner does not claim compatibility after an
  update. Successful schema validation does not claim successful GPU execution.
- admin-workflows.css owns page geometry using common tokens. The old page CSS
  was removed from style.css; the new stylesheet is in production routing and
  the asset-version inventory. Other page ownership is unchanged.

## Verification

| Check | Result |
| --- | --- |
| Targeted compatibility/manifest/HTTP race tests | Passed |
| Full go test -race -p 1 -count 1 ./... | Passed without live PostgreSQL |
| Final Gateway package race after file-list addition | Passed, 7.378s |
| Final go vet ./... | Passed |
| Final Windows/amd64 cross-build | Passed; not installed or executed |
| Existing JS suite | 386/386 passed |
| Final Chromium workflow + neighbouring regression | 30 passed, 6 intentional duplicate-project skips |
| Final Firefox workflow | 21 passed, 3 intentional duplicate-project skips |
| Final WebKit workflow | 21 passed, 3 intentional duplicate-project skips |
| Eight new Chromium baselines | Added after rendered review; final run passed read-only |
| git diff --check | Passed, including documentation |

The SQL tests in the full Go run are skipped without TEST_DATABASE_URL. This
change does not modify SQL/store behavior. The compatibility fixture helper
contains permissive supplemental node schemas; passing it is not proof of the
live ComfyUI installation, model bytes, GPU quality or all optional combinations.
The final file-list addition was followed by the full affected Gateway package,
vet and all three browser engines, not another full release-package test run.

Browser coverage: 390/768/1440/1920, both themes, keyboard disclosure operation,
serious/critical axe checks, filters/reset/reload, explicit POST with retained
context, stale/offline/empty states and operation without JavaScript. Additional
320/640/1280 checks cover long names and containment; 640 is an enlarged layout
proxy, not native 200% zoom. Reviewed mobile, tablet, desktop and wide captures,
including the expanded file/node/optional-branch composition.

Early failures are retained: the first HTTP fixture incorrectly sent a session
cookie on the anonymous case; the first browser run exposed an inherited 720px
table minimum and imprecise select labels. Both were corrected. A subsequent
single browser failure was connection refusal before preview compilation had
finished; readiness was verified before final runs. No failing run is counted
as a successful gate. Artifacts: artifacts/workflows-ui/.

## Operational Boundary

The existing isolated preview was reused. Cached images, the existing shared
Go caches and --rm test containers were used; no new Docker images were built.
No production container, native ComfyUI process or application volume was
stopped, replaced or deleted. Preview: http://127.0.0.1:18095/preview/workflows.

Offline Docker VHDX compaction still requires the pending permission for Docker/
WSL downtime. TRIM and prior cleanup are not proof that the VHDX shrank; see
DOCKER_STORAGE_CLEANUP_2026-09-13.md.
