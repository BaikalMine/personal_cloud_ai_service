# AIHUB Production Release

Installed 20 September 2026 at 17:30 MSK, on the user's explicit production
deployment instruction. This is deployment evidence, not real-GPU qualification.

## Installed

- Version: v2026.09.20-aihub.1.
- Image: ai-gateway-ready:20260920-aihub1.
- Immutable image: sha256:05b36fdca65580ad09f2505f19c9410758d7a3f9a8c338f7ad122c21d1858b42.
- Gateway container: 202ed2ee971f20242c10066eb3fe84bf34016e9ae7cc6c6e446ef4c62c2a6e34.
- Database schema 95, no new migrations.
- Frozen source copied from the verified owned1 production snapshot, with an
  explicit 24-file AIHUB allowlist. The unreleased model-manager feature and
  migration 96 are not included. Existing owned inference remains in service.
- Video-reference and photo-carousel modes enabled. Both currently require
  a video reference. Photo-only generation and both DLSS options are not exposed.

Artifacts: artifacts/production-release-20260920-aihub1/.

## Deployment Checks

Frozen Linux tests passed for gateway, promptassistant, inference, mining, store
and config against a disposable isolated PostgreSQL. Gateway built successfully.
Frozen frontend unit tests passed. Earlier AIHUB/upload/draft browser tests passed
20 scenarios across 390/1440 widths; those are preview tests, not production login.

Gateway admissions were stopped by stopping only its container after idle checks;
checks were repeated before activation. A private custom-format PostgreSQL dump
was restored into a network-isolated tmpfs database and schema/user/generation/
assistant counts compared. The temporary database was removed. The backup and
prior configuration are ACL-protected in private-backup. No production restore
was performed and no existing work records were rewritten.

The three historical direct-inference uncertain receipts were explicitly matched
to the documented 20 September incident IDs, old finish times, generation zero
and cancelled GPU work. They remain unchanged; they are not fabricated successful
executor receipts. New uncertain/running/queued work still blocks deployment.

Only Gateway was recreated. PostgreSQL container, ComfyUI process 51964, native
executor process 71756, and SRBMiner process 217844 were unchanged. At 17:32 MSK:
zero active generation/assistant jobs, zero waiting/held/uncertain GPU work,
zero mining leases, GPU utilization 100%, 6882 MiB used, about 489 W.

Public HTTPS readyz reports ready=true. ComfyUI, moderator, monitoring, mining
agent and owned executor are online. The separate global Ollama endpoint 11434
is offline, as it was before deployment; this causes optional degraded=true.
The owned executor reports ready=true/owned=true independently. No attempt was
made to start or reroute global Ollama as part of this release.

All five changed public assets match frozen SHA256 values over HTTPS. The running
binary's version-json matches the candidate. Original author workflow SHA256
remains 920d380163e88e82381d7b4c87ccea696014628de8d4904fd12f8cbf38d2b4dd.

## Limits And Rollback

Authenticated production UI/catalog verification awaits the user's session.
The browser tool fails before opening because of its Windows sandbox ACL error;
no session was fabricated and no account/password was changed to bypass login.
Real video/carousel output, heavy branches, cancellation and mining resumption
after actual AIHUB GPU work remain untested.

Previous image owned1 is retained. Before rollback, drain and confirm all new work;
then switch only Gateway back using no-deps/no-build semantics. Do not restore the
database over new user data, restart the legacy executor, or clear uncertain work.
Old owned1 does not understand the new AIHUB preset, so repeating AIHUB history
after rollback is not qualified. Preserve new job data for a forward fix.

## DLSS Follow-Up

The user's proposed Blueforcer/ComfyUI-DLSS5-Enhancer was reviewed. Its setup
downloads Merserk/dlss5-visual-enhancer v3.0, a third-party runtime containing
NVIDIA/ReShade/RenoDX components. It is a different worker protocol and node
contract from RH_DLSS5Enhance, not a drop-in change of its default setting.
The package was not installed/executed, no antivirus exclusions were added,
and existing runtime DLLs were not overwritten.

The earlier local RH-DLSS5 path/memmap fixes remain on disk, with 19 CPU tests
passed and 3 FFmpeg-dependent tests skipped. ComfyUI was not restarted, so no
claim is made that its already imported module has reloaded these changes.
