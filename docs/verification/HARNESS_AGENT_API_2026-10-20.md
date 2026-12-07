# Harness Agent API, 20 October 2026

Status: deployed at `https://ai.neurodock.ru/api/harness/v1`.
Gateway image: `ai-gateway-ready:20261020-harness-agent-api-r1`.
Image ID: `sha256:0783b563f3da88257e626d2039e22afb4209babeac17d6f292fb878f662ebfbd`.
Baseline: `20261020-model-catalog-errors-r1`.

## Scope

The authenticated REST adapter uses the installed Harness 0.2.1-alpha.2
session RPC. Tasks, tool execution, compaction and durable history remain
Harness-owned. There is no second executor, database migration, background
poller or automation. The existing local model proxy and task-retention
lifecycle continue to own GPU admission and mining reservations.

The release adds only the agent API files, a route, App synchronization fields
and the optional distinct `HARNESS_AGENT_API_KEY` configuration. Comparison
against the pinned source showed 6 configuration lines, 1 route line and
3 App fields outside the new modules/tests. The rest of the dirty checkout
was not included in the production build. No frontend asset changed.

API capabilities and caller responsibilities are documented in
`docs/HARNESS_AGENT_API.md`. A separate protected key is installed on Gateway,
not in Harness's environment. Its local CLI file has a protected DACL with
three access rules for the current Windows user, SYSTEM and Administrators.
No key value is included in repository artifacts or this report.

## Verification

- Focused API/config tests passed, including authentication, disabled routes,
  scope isolation, header/cookie stripping, deterministic task creation,
  ambiguous HTTP outcomes, invalid inputs, file transfer and terminal states.
- Existing Harness tests passed. The first sandboxed run could not connect to
  httptest loopback sockets; the identical command passed with local socket
  access enabled. These were environment failures, not bypassed assertions.
- Pinned-source regression tests passed for `./internal/config`,
  `./internal/gateway` and `./internal/inference` with `-count=1`.
- `TestHarnessAgentAPIIntegration` passed against the installed Harness image
  and a synthetic model in an isolated internal Docker network. It exercised
  native shell-tool execution, durable task reads from a fresh Gateway API
  instance, model catalog, file upload/download, history, duplicate creation
  and cancellation. No GPU or production data was used. The initial test's
  published ports were unavailable on the internal network; the final fixture
  uses a second internal runner and publishes no ports. Both fixtures were
  cleaned up by exact container IDs and ownership labels.
- Production `/models` returned HTTP 401 without a key and HTTP 200 with it.
  The catalog contained five models. An empty verification task remained
  `created` with zero turns, model tokens and GPU requests. Its synthetic file
  roundtrip matched exactly, and its durable events were readable through the
  public API. The local `harness-agent.ps1 -Action status` call also passed.
- Public Gateway readiness returned HTTP 200. Gateway, Harness and Ultra were
  healthy; aggregate Harness running turns remained zero.

## Deployment And Recovery

Only Gateway was recreated. Before and after checks verified unchanged IDs,
images and start times for Harness, Ultra, egress, both PostgreSQL databases,
moderator, InterMiner Fleet and the ComfyUI proxy. Existing native Python and
mining processes retained their process identities. The production `.env`
and mining-agent configuration hashes were unchanged.

The initial deployment stopped before changing Compose because the PowerShell
Set-Acl path requested an unavailable audit privilege. The successful attempt
updates only the access-control section through the .NET filesystem ACL API;
it does not weaken the DACL or request Windows auditing privileges.

The successful deployment keeps a private Compose backup under
`C:\ai-access-gateway\backups\20261020-harness-agent-api-r1-*` and includes
an app-only rollback path. No application volumes or native configurations
were removed or rewritten. No real production model call was sent, to avoid
interrupting mining merely for verification.

Evidence: `artifacts/production-release-20261020-harness-agent-api-r1/`
contains the pinned source, build hashes, Go test output, sanitized deployment
receipt and `verification/production-api.json`. The empty test task is
`hapi-80b4fc148dd60fe868b5772444e9b355`, titled
`Agent API connectivity verification`; it contains only the synthetic
`api-verification.txt` file and no user prompt or media.
