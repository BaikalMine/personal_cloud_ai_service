# F14 Persisted Docker Preparation Plan - 2026-09-13

Status: locally verified preparation primitive, not an installer, activation
recipe or deployment approval. The full F14 coordinator remains open.

## Implemented Boundary

`ObserveDockerHostPlan` verifies both complete package directories against their
exact manifest byte hashes and checks the selected Gateway artifact/contracts.
It binds the original directory file identities around a complete live Docker
observation. Symlink-resolved package paths are refused, not silently adopted.

The private immutable plan contains the explicit local Engine endpoint and ID,
full container/image IDs, process IDs and start time, executable hash, restart
count, selected port/origin, and complete canonical Docker Config, HostConfig,
Mounts and NetworkSettings. These configuration bodies can contain passwords.
The ordinary admin session cookie used for observation is not saved.

Database identity is obtained on the exact physical connection that owns the
short-lived runtime-binding challenge. It includes PostgreSQL system identifier,
database OID/name, server address/port and postmaster start time; it is checked
before and after the normal-admin HTTP proof. A killed connection cannot be
replaced by a healthy pool connection. Missing permission fails without granting
access. PostgreSQL's control identity is cluster-wide, not unique to a database
or proof that a physical clone is a different installation. See the official
[PostgreSQL 16 control-data documentation](https://www.postgresql.org/docs/16/functions-info.html#FUNCTIONS-CONTROLDATA).

`DockerHostPlan.Operation()` derives the host operation's plan digest from the
entire canonical private plan. JSON and ordinary Go formatting expose no private
configuration, database name, endpoint, path or session token and explicitly keep
`deployment_authorized=false`. This is host-trust binding, not hostile-host
cryptographic attestation.

The explicit scope is `docker_gateway_preparation_v1`, selecting Gateway only.
It MUST NOT be accepted as a complete deployment recipe by a future driver. DB
login resolution, backup/restore destinations, candidate private listeners,
native/worker obligations, migrations and activation are not represented yet.
The saved Docker environment is historical configuration, not an instruction to
reuse its credentials or recreate a container blindly.

## Persistence And Recovery

The caller begins the host operation with the exact computed operation spec.
`PrepareDockerPlan` then flushes an intent, creates the private file exclusively,
protects/writes/flushes it, reads it back, and records its byte-hash receipt.
Protection binds purpose, installation, original root/journal/file identities
and the full operation. Windows uses current-user DPAPI plus restrictive ACLs;
Linux uses verified owner-only local filesystem permissions, not encryption.
The plan-file limit is 4 MiB; the existing recovery-token limit remains 32 KiB.

`ReadDockerPlan` requires a committed matching receipt and original context.
It never repairs, overwrites or regenerates missing material. Reading a plan is
historical evidence only, including while another effect is unresolved.

`ReconcileDockerPlan` resolves only the exact interrupted preparation. Absence
is recorded as not_applied without retry. Complete valid bytes are flushed and
reread before an applied observation; partial, replaced or mismatched material
remains unresolved. Reconciliation of runtime-controller credentials now also
re-establishes file/directory durability before committing recovered evidence.
Neither API clears a runtime fence or resolves an external service action.

`Revalidate` requires a fresh caller-selected DB handle and normal admin session.
It repeats the package and complete live binding checks, then requires the exact
saved digest. It cannot revise the plan or resolve aliases. Even a legitimate
container/PostgreSQL restart invalidates the previous plan. Revalidation is a
point-in-time observation, not ownership or authorization for a later mutation.

## Verification

- Initial focused Go/PostgreSQL tests passed: release 12.156s, database 0.573s.
- The two-pass race run passed release 66.846s and release-tool 1.029s. The new
  database denial test initially failed because it assumed pg_control_system
  was not PUBLIC-executable. The fixture now explicitly revokes access only in
  its newly created database and checks that the API does not grant it back.
  The final two-pass RuntimeBinding database race run passed in 2.961s.
- Native Windows gate passed, including a real Docker/compiled Gateway/
  PostgreSQL plan observation, persistence, reopen and live revalidation. After
  a real Gateway restart on the same port, the saved plan failed while a fresh
  plan produced a different digest. The actual Engine test took 26.06s.
- Native Windows and Linux tests killed real journal-owner child processes
  after preparation, after a complete file but before its observation, and
  before file creation. New owners recovered exact plans, not substitutes.
- Missing/truncated/replaced files, wrong receipts, scope/hash changes, database
  identity changes, wrong DB/session, package corruption, changed configuration,
  mounts, processes and restarts are covered. Linux checks mode/hardlink/symlink
  boundaries; Windows checks DPAPI context, non-plaintext storage and broad ACLs.
- HostPlan fixtures exceed 32 KiB, exercising the larger protected-plan format
  without weakening the existing token-store limit. Journal/recovery regressions
  and the native token/PostgreSQL process-death gate also passed.
- Full `go vet ./...`, Windows/amd64 `CGO_ENABLED=0 go build ./...`, targeted
  gofmt checks, PowerShell parsing for both modified CI scripts and
  `git diff --check` passed.

The actual Docker test uses a genuine compiled executable and exported image
with a synthetic release package, not a production OCI installation attestation.
The CI scripts include the new plan tests in their existing PostgreSQL/native
gates; execution in hosted CI is not claimed. UI/browser/GPU acceptance was not
rerun for this backend-only change. Full-repository Go regression was not started
in the initial attempt: automatic permission review timed out twice. A subsequent
attempt without escalation was denied access to the local Docker pipe. This is
an unexecuted regression gate, not a failing Go test or an unsafe-action finding.

Production containers, installed agents, ComfyUI and real GPU work were not
changed. Native fixtures and the isolated tmpfs PostgreSQL were removed after
verification. Exact service control, coherent backup/restore, activation, rollback
and the full isolated deployment drill remain required.
