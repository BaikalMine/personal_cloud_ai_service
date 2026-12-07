# Exact LoRA Train Again

Status: implemented and verified locally; see `LORA_REPEAT_2026-09-07.md`.
This is a new full training run, not checkpoint
resume, and does not claim deterministic numerical output across GPU runtimes.

## Product And UI Gate

- Project: existing AI Gateway for owners creating media and training personal
  adapters. Objects are an immutable dataset snapshot, a training run, its
  execution passport and installed adapter.
- Surface: operational object inspector and a native confirmation dialog.
  Entry is a completed/failed/cancelled training card. Primary task is to start
  another run from that run's exact saved input and numeric parameters.
- First decision: repeat those inputs or open the recorded snapshot to restore
  an editable copy. Success means a new durable run points to the same snapshot,
  with visible source identity and no automatic duplicate on a lost response.
- Priority: source name and dataset, actual/requested parameter evidence, current
  dependency availability, then the explicit launch. Recovery stays in the same
  dialog. On mobile, the confirmation action remains reachable without covering
  its facts; Escape and focus restoration use native dialog behavior.
- Foundation/direction: existing Go templates, native controls, Lucide icons and
  shared neutral/mint/cyan/coral tokens. Compact typography, an unframed facts
  list and source link; no new dashboard, decorative cards or independent queue.
- Vocabulary: Train Again, source dataset, steps, seed and model. Do not call it
  Resume or expose spool paths, agent tokens or invented component hashes.
- Risks: silently switching to today's preset/base, recreating a random seed,
  overwriting an original artifact, losing an unknown submission, stale rights
  or source details, and clipped mobile actions. Verify all with server and
  browser evidence, including both themes and 320-1920 px.

## Server Contract

Quote is an explicit, non-executing action. It requires a terminal owner-scoped
source, the matching retained snapshot/hash, valid included captions/images and
a currently available matching profile. It binds a client request ID, owner and
source digest to a short-lived authenticated confirmation. Missing snapshots or
base components remain explicit; old agents cannot advertise strict repetition.

Use captured execution parameters when present. Otherwise preserve the requested
parameters and the existing 32-bit seed normalization, with an explicit statement
that historical component hashes were not recorded. Never substitute the current
named preset's numeric values.

The ordinary training job and a durable repeat receipt are committed together.
The receipt keeps source/child public IDs after their jobs are removed and binds
the owner/request/source digest. Replays recover the same receipt, including
after expiry/deletion; they do not submit another run. Current rights and source
snapshot identity are checked within the transaction for a new run.

The existing snapshot is used directly, without restoring or saving a new draft
on GET. Its encrypted manifest and assets are verified while reconstructing the
archive. The repeat receipt retains the execution constraint for worker dispatch.
The normal GPU coordinator, training handoff/fence and mining lifecycle remain
the only execution path.

## Agent Contract

Advertise a repeat protocol and public profile hash. The repeat job carries a
validated constraint: source identity, effective parameters, selected profile
hash, and recorded model/tuner identities when available. Validate the profile
before accepting work and compare captured inputs before any GPU cache/train
command. Changes fail visibly instead of silently using a different base.
Rebuilding a ZIP may change container bytes, so historical ZIP bytes are not the
semantic identity of the retained snapshot; its verified content remains the
source. Normal capture/verification still records the new archive's actual hash.

## Acceptance

Domain/migration/store tests must cover invalid constraints, atomic receipt/job,
concurrent retries, conflicting request reuse, rights/source/snapshot changes,
source/child deletion and unchanged exact numeric settings. Agent tests must
prove refusal before GPU commands for changed profiles/models/tuner/parameters.
Gateway tests use encrypted real snapshot assets and isolated PostgreSQL; no
real training is authorized by this implementation work. Browser tests cover
quote before enqueue, no initial launch, recovery, unavailable sources, stale
responses, owner-keyed persistence, errors, full facts, keyboard and mobile.

The four-step editable training redesign, full user acceptance, actual GPU
quality checks and production rollout remain part of the original goal.
