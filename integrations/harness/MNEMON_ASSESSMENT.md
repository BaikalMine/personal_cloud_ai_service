# Mnemon Local Memory Assessment

Date: 2026-11-04. Candidate: `dsh-mnemon@0.5.40`.
Source reviewed: `omdsh-dev/dsh-mnemon` commit
`cce2ab186db2edba30fda25d8b64b1750f0835f0`.
The npm artifact and its complete dependency closure are pinned by
`locks/mnemon/package-lock.json`; lifecycle scripts are disabled during install.

## Decision

Suitable for a restricted local rollout on Harness 0.2.1-rc.5, based on
source review and the focused tests below. This is not a comprehensive
security audit or a verification of external providers.

- Enable runtime memory (user preferences and working facts) and Project Documents.
- Store memory under each process's private `DSH_HOME/mnemon`, in persistent data
  volumes rather than expiring attachment storage. Share across that account's
  chats, never across accounts.
- Disable Memory Spaces: its default native provider requires a separate CLI,
  which was not assessed/installed. Do not present a missing backend as working.
- Disable external providers, embeddings, Git sync, automatic idle review,
  skill evolution, and the duplicate Skills component.
- `trusted-host` enables authenticated browser management, relying on existing
  Harness session authentication and Gateway routing. Tenant processes retain
  their distinct Unix UID, private data root, and existing network constraints.
- The package is trusted in-process JavaScript. Data remembered by the model is
  untrusted context, not authority over current user instructions.

## Evidence

- The plugin boots in a network-disabled disposable Harness, without production
  data, credentials or GPU access. Authenticated memory read/write API works.
- A synthetic user fact survives a full container restart with a dedicated
  persistent test volume; it is read back without rewriting it.
- A newly created chat sends the earlier saved fact in its first model request
  to a synthetic local SSE server. No real model/GPU is involved.
- Two real tenant Harness processes can write/read their own memory but cannot
  read the other account's facts through API or private files.
- Policy test covers separate roots, idempotent bundle installation, private
  permissions and symlink rejection.
- Desktop/mobile Memory System pages render without browser runtime errors
  in a disposable fixture. This is not a real-phone keyboard test. The fixture
  proxy did not establish the main chat connection; the separate authenticated
  RPC/context tests validate memory independently of that proxy limitation.
- Core navigation and memory actions have Russian translations; advanced
  settings and some source/provider copy retain the English fallback.

## Limits And Recovery

Runtime memory is bounded by the plugin's local capacity policy, not an
unbounded archive of chat history. No historical chats or uploaded files are
bulk-imported. Memory created by an explicit save persists independently of
24-hour source attachments. Users can inspect, edit and delete remembered facts.

Cloud/CLI providers, semantic embeddings and background review require separate
validation before enabling. Administrators/users may alter plugin settings in
their own scope; the stated defaults are not a sandbox around third-party code.

Rollout requires idle checks, stopped-profile backups, readiness checks and
image/config rollback plus restoration of pre-install profile manifests.
Memory data itself should be preserved during rollback, not recursively deleted.

## Production Rollout

Deployed `20261104-mnemon-r3` admin/user images after both runtime idle checks.
The previous configuration, data archives and exact profile manifests are in
`C:/ai-access-gateway/backups/20261104-harness-mnemon-r3` with inherited private
ACLs. Readiness and production read-only settings checks passed. Existing
Gateway/image-service/database containers and native miner/ComfyUI processes
were unchanged. The images also carry the previously tested pending mobile
keyboard layout fix. Synthetic containers and their data volume were removed.
