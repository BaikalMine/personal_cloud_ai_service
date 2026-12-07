# LoRA Execution Passport: Server

Status: implemented and locally verified. F08/D07 remain
in progress. No production rollout or real GPU quality acceptance.

## Recorded Evidence

- A versioned execution envelope records the submitted profile snapshot, its
  digest, normalized actual seed and training parameters, dataset archive hash,
  source base, executed base, VAE, text encoder, tuner source and installed adapter.
  Source and executed base stay distinct when normalization is used.
- The agent executes its saved `ProfileSnapshot`; removal/change of the current
  profile cannot silently replace it. Legacy jobs without a snapshot resolve the
  execution profile explicitly; legacy completed jobs receive no invented hash.
- Inputs are hashed before use and checked again after the synthetic/real training
  process. The dataset archive is checked around extraction. Installed adapter
  bytes are compared with the output before completion is persisted.
- Digests stream through bounded memory, respect cancellation, reject nonregular
  files and detect size/time/identity changes while reading. Capture and final
  verification each have a ten-minute ceiling. Repeated references to one model
  path share a digest only within that capture/verification pass.
- Tuner identity covers Python source and dependency declaration files, labelled
  `python-and-dependencies-v1`: up to 20,000 files / 256 MiB, at most 64 MiB per
  file. Virtual environments and caches are excluded. Source symlinks fail closed.
  Git revision/dirty state is supplementary when Git is available on the worker.
  This is not a hash of installed Python packages, the interpreter or CUDA runtime.
- Model identities contain basenames, sizes and SHA-256, not host paths. The
  execution envelope is detached on status reads and persisted before launch and
  before publishing completion. Progress/cancellation writes remain ordered under
  the controller lock so stale status copies cannot overwrite the passport.
  Status files are flushed and replaced with `os.Rename`, without deleting the
  last committed file first. Go 1.26.6's Windows implementation was inspected:
  it uses `MoveFileEx(..., MOVEFILE_REPLACE_EXISTING)`. Corrupt persisted envelopes
  are rejected on reload instead of being presented as evidence.

## Gateway Contract

- Migration 73 adds nullable, size-bounded JSONB evidence to the training row.
  There is no backfill with guessed data. Old agents can omit the new response
  field; old Gateways ignore it. The submission protocol is unchanged.
- Store writes bind evidence to the source job/profile/family/base and exact
  effective parameters. A captured envelope is immutable except for adding final
  artifact evidence. Missing older responses preserve evidence; conflicting
  updates are rejected transactionally. Requested and normalized seeds remain
  separate, including historical 63-bit seeds normalized by the agent.
  The public requested seed is a decimal string, preserving integers beyond
  JavaScript's exact numeric range; the actual seed stays in the 32-bit range.
- `GET /api/lora-training/passports/{id}` is owner-scoped even for administrators.
  It checks training access, disabled/expired accounts and returns private/no-store
  JSON. Unknown and foreign jobs are indistinguishable. It never calls an agent,
  executes a model, changes a dataset or reveals raw logs, dispatch tokens or paths.
- Responses distinguish `not_recorded`, `inputs_recorded` and `artifact_recorded`.
  These are provenance states, not claims of visual quality or exact reproduction.
  Snapshot availability requires the recorded owner and hash; it does not replace
  a missing source with the current working dataset. Training job JSON links to
  this endpoint without embedding every passport into a list response.

## Verification

- Domain tests: malformed hashes/roles/version/path fields, completion shape,
  detached copies, immutable core and adapter, and stale/missing response merges.
- Agent tests: saved-vs-current profile, actual tiny-file hashes, component and
  tuner changes, source scope, cancellation, persistence and status copies.
- A synthetic shell executor runs the complete controller path without Python,
  GPU or models. It writes a tiny fixture adapter. Completion survives record
  reload; changing the base during execution prevents verified completion.
- PostgreSQL tests: NULL legacy records, normalized seed binding, conflicting
  updates, final evidence, old-agent responses and owner isolation.
- API tests: authentication/method/privacy envelope, revoked/expired access,
  foreign IDs, legacy meaning, no private fields, recorded snapshot hash and
  deletion. They are included in `scripts/test.ps1`; its PowerShell syntax passed.
- Full sequential Go/database regression passed after fixing two test fixtures
  to match existing minimum ID length and five-image training constraints.
- Linux race detector passed for all domain and training-agent tests, including
  concurrent progress/provenance writes and reads of the last committed file.
- Four native Windows tests passed from the cross-compiled Go 1.26.6 test binary:
  recorded profile selection, actual file hashes/mutation, tuner source scope and
  persistence/status-copy concurrency. No Python/GPU executor ran on the host.
- Final post-refinement `go test -p 1 -count=1 ./...` with the isolated PostgreSQL
  passed. `go vet ./...` passed. There are eleven new top-level tests, with
  additional invalid-input, mutation and synthetic-execution subcases.
- The temporary PostgreSQL and its isolated network were removed. Only tiny test
  files were used for provenance hashing and synthetic training. Production
  Gateway, ComfyUI, Ollama, mining and the real training agent were not restarted
  or invoked. No browser acceptance is claimed for this backend-only stage.

## Remaining F08/D07

LoRA library/details UI, current model/adapter availability and hash comparison,
pre-submission profile drift handling, explicit Train Again with source snapshot,
costed A/B plans through normal batches, stored comparison membership, and the
viewer are not implemented by this server stage. Runtime dependencies beyond the
labelled tuner source scope remain outside this passport version. Real GPU visual
evaluation and production deployment still need their separate acceptance gates.
