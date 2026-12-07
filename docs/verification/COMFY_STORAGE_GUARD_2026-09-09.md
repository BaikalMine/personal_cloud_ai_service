# ComfyUI Storage Guard Participant - Local Verification

Follow-up: [host executor acceptance](COMFY_STORAGE_EXECUTOR_2026-09-09.md) adds
the actual Windows-agent peer and resolves the native Python verification gap
below using a separate workspace-only test environment. The full Gateway/backup
and installed-core boundaries are still open.

## Scope

F11 repository-only implementation in `integrations/comfyui_gpu_guard/guard.py`.
The optional `storage_enabled` flag defaults to false. No installed configuration,
ComfyUI launcher, Python environment, agent, production service, GPU work or
mining state was changed. No delete/retry UI or Gateway endpoint was enabled.

The guard now offers a private storage-window participant backed by its existing
SQLite receipt database. It binds operation ID, request hash, executor identity
and persistent journal identity. A hold requires healthy hooks and no admitted
GPU ticket, pending receipt, queued/running core item or accepted mutating HTTP
handler. New prompts, direct queue/executor entry and mutating HTTP handlers are
excluded while held. GET/HEAD/OPTIONS remain available.

SQLite FULL synchronous transactions retain holds across restart and keep closed
IDs indefinitely. A closed ID cannot reopen; closing an unknown ID fences a late
hold. A late close cannot affect a different current hold. Journal identity
changes, storage I/O failure, interrupted writers and changed hooks fail closed.
Normal HTTP 4xx rejection is distinct from an uncertain writer failure. Existing
GPU status consumers accept the additive fields without treating a storage hold
as loss of GPU hooks.

## Evidence

- All 62 Python tests passed in an unpublished, network-disabled disposable
  Linux container with source mounted read-only and ResourceWarning promoted to
  errors. This includes the existing 19 GPU scenarios repeated with storage
  enabled, plus storage protocol, replay and concurrency tests.
- Tests cover accepted uploads, queued/running work, unfinished prompt admission,
  pending GPU receipts, unknown queue items, authentication, bounded/invalid
  input, exact identities, lost hold response, restart, close-before-hold,
  16 concurrent distinct holds with exactly one winner, old-close/new-hold,
  cancellation, writer failure, journal failure and attempted opt-out while held.
- Focused Go `TestComfyGPUGuardProbe|TestStripComfyGPUHeaders` passed, including
  the extended status response with an active storage hold. No PostgreSQL was
  required or used for this focused compatibility check. Earlier F11 database
  verification remains separate; a full Go/PostgreSQL run was not repeated here.
- `git diff --check` passed for the changed files. The standard
  `scripts/test-comfy-gpu-guard.ps1` now includes both Python suites.
- Native Windows HTTP/SQLite tests could not run: the bundled Python lacks
  `aiohttp`, and the earlier `C:\Work\Python312` interpreter is unavailable in
  this environment. No packages were installed into a working application.
  Installed-core tests and browser tests were not run for this stage.

## Required Integration

The guard's `close` operation requires `executor_fenced: true` from its trusted
orchestrator. This assertion is not independently verified host evidence. The
future Gateway/update-agent integration must obtain a durable executor result or
fence before making it. The guard does not delete files and cannot by itself
prove that an agent will never execute a delayed unlink.

One owning ComfyUI process and audited, handler-scoped writes are required. Local
shell writes, other processes, detached custom-node tasks and GET handlers with
side effects are not covered. Cancellation keeps the process unhealthy because
an accepted handler may still own a background thread. No force unlock exists.

Backup/restore of this separate SQLite journal is not implemented in the current
training-agent archive. A fresh journal has a new identity, but rolling back an
older copy with the same identity cannot establish continuity. Preserve holds
and closed IDs through coordinated backups/upgrades before any rollout.

The next required work remains durable Windows-agent execution/fencing,
Gateway admission and result settlement, input references across all queued
generation paths, journal backup/restore, installed-core and native Windows
acceptance, then the storage workspace. Existing automatic cleanup is unchanged;
the full F11/D09 and broader roadmap are not complete.
