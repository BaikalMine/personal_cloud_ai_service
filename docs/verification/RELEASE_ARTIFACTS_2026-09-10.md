# F14 Release Artifact Packaging - 2026-09-10

Status: packaging and offline verification are verified locally. F14 remains
open. No production release was created or installed; no running service,
user ComfyUI, installed agent, mining process or production database was changed.

## Implemented Contract

- `scripts/build-release.ps1` exports the explicitly selected Git commit, not
  the working tree. It builds from a separate temporary context and refuses an
  existing destination. Failed builds remain available for diagnosis, not use.
- Validated version, full revision, UTC build time and clean-source identity are
  embedded in ten binaries. Actual Linux and native Windows `--version-json`
  reports are collected before packing; agent main loops are not started.
- The package contains Linux gateway/inference-worker/release-tool, seven
  Windows binaries, their report sidecars, source archive, two Docker archives
  and a versioned manifest with lengths, SHA-256 hashes and all 92 migrations.
- Manifest validation checks identities, component contracts, platforms, paths,
  duplicate entries and ordered migration identities. Binary inspection checks
  Go version, target, main package and trimpath. CLI reports must agree.
- Verification hashes files without extracting or executing them. Image checks
  support classic Docker config IDs and OCI index IDs, selecting one Linux
  amd64 runtime and validating its config/layer digest and size chain. Auxiliary
  attestation branches are not claimed as independently validated attestations.
- Schema comparison permits binary rollback on the schema dimension only when
  catalogs are identical. Forward migrations require a prepared restore. An
  older candidate or changed migration identity is rejected. This does not read
  the live database or prove other runtime/data contracts are rollback-safe.
- Default Docker builds remain development builds: `dev`, unknown modification
  state and absent revision/time. Partial, malformed or injected release stamps
  fail before linker flags are assembled.

## Verification Evidence

- Full Go suite passed, with Python guard integration enabled. PostgreSQL was
  intentionally not configured, so this is not a new database integration pass.
- Release/database race checks passed; final OCI and real exported archive
  verification passed twice under race detection. `go vet ./...` and the full
  Windows/amd64 cross-build passed.
- End-to-end synthetic repository build passed: both Docker images, all ten
  executable reports, pack, verify, committed-source isolation, exclusion of
  untracked test data and refusal to overwrite an existing package.
- Accepted fixture: `artifacts/f14-release-package-20260910-accepted`, version
  `fixture-release-2026.09.10`, synthetic commit
  `635bdd51d91334135ea596d0f8326ba6a4d2986c`, build time
  `2026-09-10T00:00:00Z`. This commit is NOT a production repository release.
- Manifest SHA-256:
  `154fc51f87974607c374c9841ffbef7239e524a8667e5e46977b38eb85dee5fe`.
- Native Windows verification of the accepted package passed independently.
- Default Docker build and network-disabled, read-only `--version-json` passed:
  `dev`, `modified=unknown`, no revision or build date, Go 1.26.6/linux-amd64.

Two earlier fixture attempts were not acceptance runs. The first exposed an
incorrect assumption that Go 1.26 trimpath binaries retain ldflags in build info;
verification now uses actual report sidecars plus binary build information. The
second exposed a manifest read-permission failure for the container app user;
the final verifier runs with a read-only mount, dropped capabilities and no
network. Both incomplete directories were retained. The final complete fixture
passed after these corrections. An initial development metadata probe was
blocked by Docker pipe permissions, then passed with the authorized Docker call.

## Limits And Next Work

Hashes establish consistency, not publisher identity. The manifest is not signed;
the release commit, tool and independently recorded manifest hash must be trusted.
Untrusted packages must not authorize execution. Existing unpinned ffmpeg package
resolution means this does not claim bit-for-bit reproducibility across unrelated
package-repository updates; the produced image IDs and archives are recorded.

[Release runbook](../RELEASE_RUNBOOK.md) covers build/verify/compare only. Managed
installation, live preflight, authenticated route smoke, workload fencing,
consistent backup, migration-aware rollback and CI release integration remain
open. The legacy Gateway git-reset/rebuild rollback has NOT been made safe by
this change. F15, D10, real-GPU/quality acceptance and rollout also remain open.
