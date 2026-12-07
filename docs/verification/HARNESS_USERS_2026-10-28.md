# User Harness, 2026-10-28

## Deployed

- Gateway: `ai-gateway-ready:20261028-harness-users-r1`.
- Separate user service: `ai-gateway-harness-users:20261028-harness-users-r1`.
- Schema migration 103 adds `users.can_use_harness` and `invites.grant_harness`, default false.
- Existing users can be granted Harness in the administrative user access editor.
- The invitation composer has a `Только Harness` preset. It grants neither Studio generation nor training, mining control, administration or the admin Harness Agent API.
- Existing admin Harness, its history, workspace and image tools are unchanged.

## Isolation And Retention

The single-user upstream is not shared between accounts. A separate manager starts one Harness process tree per account with a distinct Linux UID/GID, private 0700 history/workspace roots and distinct model/bootstrap credentials. The manager controller credential is never included in agent child environments or browser responses. Browser cookies cannot choose the upstream identity. Model requests revalidate current account status, and task/session identities are namespaced before reaching the shared inference worker.

The service has no published ports, Docker socket, host workspace, admin data mounts or image-broker credentials. Agent UIDs have no effective capabilities; host/LAN/private network connections are blocked by service-local owner firewall rules. Public IPv4 internet remains available. Only the trusted manager has the narrowly enumerated capabilities needed to manage UIDs, files, process groups and those firewall rules. The root filesystem is read-only, with no-new-privileges enabled. The service is limited to 6 GiB, 4 CPUs, 2048 processes and 16 simultaneously active account runtimes. Idle runtimes can stop after an hour only after confirming no running native sessions; persisted history is retained.

Uploaded native attachments and workspace uploads expire after 24 hours. Workspace uploads are acknowledged only after durable registration in a manager-owned SQLite ledger. Native attachment objects are discovered every 30 seconds. Cleanup therefore has up to approximately one scan interval of scheduling granularity. Registration is immutable across rename/re-registration and persists across manager restarts. Cleanup runs under the owning UID, never root. Chat history and non-upload generated workspace files do not share this TTL. A retention notice is visible on mobile and desktop. This policy applies to the new ordinary-user environment, not pre-existing administrative files.

## Verification

- All tests in affected Gateway/config/database/domain/store packages passed from the pinned release source.
- All repository packages compiled with tests disabled. An exploratory full Windows test run was interrupted after failures in unrelated existing native mining/runtime tests involving Windows short/long temporary path aliases; this is not represented as a full-suite pass.
- Full store integration tests passed on an isolated PostgreSQL, including migration 103, Harness-only invitation registration, user/login/list reads and permission revocation.
- Seven admin-access JavaScript tests passed, including Harness-only capabilities.
- Two real upstream Harness processes were tested with synthetic accounts and no GPU/model execution: private sessions, foreign-session rejection, native/workspace uploads, cross-UID file/proc access denial, zero agent effective capabilities, actual private-network denial, model-token separation, scoped begin/touch/end lifecycle and immediate account revocation.
- The real retention worker removed artificially expired synthetic uploads while retaining their chat history. A separate fake-clock/restart/rename test checked immutable 24-hour expiry.
- Eleven retention/workspace tests passed, including streamed 500 MiB integrity, truncation, cancellation and cleanup, symlinks, traversal, exclusive publication, versioned editing and safe preview.
- Chromium at 390x844 and 1440x1000 showed the user retention notice, without horizontal page overflow or JavaScript errors. No messages were submitted during the UI check.
- All QA containers were removed after testing.

## Deployment Checks

Gateway and the new user service were deployed only after Gateway/Harness/Ultra/Comfy idle checks. A PostgreSQL archive and Compose backup were saved under `C:/ai-access-gateway/backups/20261028-harness-users-r1`. A schema-compatible rollback image was prepared because older Gateway binaries reject migration 103.

Production readiness returned 200, schema is 103, and the new service is healthy. Its internal Gateway readiness returned 200 and a signed access check for an unknown account returned 403. The published admin permission script contains both Harness grants. The new service has no published ports. Protected container identities, native process identities, main environment and mining configuration hashes were unchanged.

Production inference was not triggered as a smoke test. The existing administrator history was not inspected or moved. Existing ordinary accounts are not granted new permissions automatically; the administrator can grant Harness or issue the new preset invitation.

Evidence: `artifacts/production-release-20261028-harness-users-r1/`, `artifacts/harness-users-runtime-qa.log`, and `artifacts/harness-users-ui-20261028/`.
