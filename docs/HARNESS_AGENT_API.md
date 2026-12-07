# Harness Agent API

Base path: `/api/harness/v1`. This is an administrator-operated service API,
not a replacement model-completions endpoint. Every task is a real persistent
Harness session with its normal tools, skills, compaction, GPU admission and
mining reservation policy. Closing an HTTP client does not cancel accepted work.

## Access

Set `HARNESS_AGENT_API_KEY` on Gateway only: a separate random 32-256 character
ASCII secret, distinct from every Harness internal credential. An empty value
disables all API routes. Send `Authorization: Bearer <key>` over HTTPS, or HTTP
on loopback for a local administrator. Cookies do not authorize these endpoints.
Credentials in query strings and browser Origin requests are rejected. No CORS
access is enabled, and no upstream cookie or credential is returned to callers.

The key can start a tool-using agent and read/write files in its container
workspace. Treat it as an administrator credential. Do not expose it to model
tools, store it in the workspace, include it in prompts or commit it to Git.
Deployment stores a local CLI copy at
`C:\ai-access-gateway\secrets\harness-agent-api.key` with a restricted Windows ACL.
Rotate the Gateway environment value and that local file together.

## Routes

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/models` | Native model catalog and deployment default |
| POST | `/tasks` | Create a durable task; optionally start its first prompt |
| GET | `/tasks?limit=50&cursor=...` | API tasks only, descending ID pagination |
| GET | `/tasks/{id}` | Last-turn state, answer, elapsed time and native projections |
| GET | `/tasks/{id}/events` | Durable tool/message/usage/turn event history |
| POST | `/tasks/{id}/messages` | Continue or queue an instruction in the same context |
| POST | `/tasks/{id}/cancel` | Admit cancellation through the normal agent lifecycle |
| POST | `/tasks/{id}/files` | Upload a file without overwriting an existing file |
| GET | `/tasks/{id}/files?path=relative/path` | Download a workspace file |

API tasks use `hapi-<32 hex characters>` IDs and separate working directories
`/workspace/agent-api/{id}`. They appear in normal Harness history, but this API
does not list or control ordinary browser-created sessions. Agent tools retain
the existing container permissions; a working directory is not a process sandbox.

Creating a task requires `Idempotency-Key` (8-128 letters, digits, `_` or `-`):

```http
POST /api/harness/v1/tasks
Authorization: Bearer <key>
Idempotency-Key: project-analysis-0001
Content-Type: application/json

{"prompt":"Inspect the supplied project and write findings to report.md","title":"Project analysis"}
```

Optional creation fields: `model` (exact installed `ollama-local` ID), `preset`
(`ptc`, `standard`, `cordis`) and `title`. Omitted model/preset use the deployment
defaults. Explicit model choice uses the same native selection operation as the
UI, including its default-selection persistence behavior. No new context or
model-output token limits are imposed by this API. Prompt text is limited to
1 MiB of UTF-8 transport data; the selected model still enforces its context.

Creation returns HTTP 202 with `id`, `state`, `status_url` and `workspace`.
An empty object creates a task without GPU work: upload files first, then send
`{"prompt":"..."}` to `/messages` with a fresh idempotency key. Uploaded files
are placed directly in that task's current working directory, where tools can
read them. Existing browser attachment and vision flows are unchanged.

Creation retries with the same key return the existing session without repeating
model selection or its initial prompt. The first request wins; never reuse a key
for different input. Follow-up prompts use native durable `requestId`
deduplication. Concurrent creation/prompt operations are serialized at Gateway.
There is no automatic network retry of mutations. After a timeout/502, inspect
`task_id` (also returned in `X-Harness-Task-ID` on creation) before deciding what
to send next. A partially configured session remains visible rather than being
silently recreated. Repeating creation does not repair or re-run that session.

## Results And Files

States include `created`, `queued`, `running`, `completed`, `failed`, `cancelled`,
`output_limit`, `stopped` and `interrupted`. Status describes the latest observed
turn; `answer` is its latest committed assistant text, not uncommitted streaming
deltas. `projections` carries native queue, usage and interaction state. A task
waiting for a native human question remains active: answer it in Harness; this
API does not fabricate a human model choice or approval. Cancellation returns
`cancelling` until the native turn actually ends and GPU cleanup completes.

`/events` supports `max_messages=1..100` (default 32), `before_seq` and
`through_seq`. Keep the returned `through_seq` while paging backwards with
`next_before_seq`. Native event envelopes preserve reasoning, real tool calls,
results and measured token usage. Responses are bounded to 16 MiB; use smaller
pages for large histories. `history_truncated` on status means older turns are
not in its latest 32-message window, not that durable history was deleted.

Upload JSON: `{"name":"input.txt","data_base64":"..."}`. Maximum decoded size
is 20 MiB, filenames cannot contain path separators, existing files return 409.
Downloads require a clean relative path inside the task's workspace; the native
file service also checks real paths and rejects symlink traversal. Credentials,
Windows host directories and Docker mounts are not added by this API.

## Local CLI

`scripts/harness-agent.ps1` reads the local restricted key file, or
`HARNESS_AGENT_API_KEY` from its environment. It never prints the secret.

```powershell
./scripts/harness-agent.ps1 -Action models
./scripts/harness-agent.ps1 -Action create -Prompt 'Prepare a project analysis' -IdempotencyKey analysis-0001
./scripts/harness-agent.ps1 -Action upload -TaskId hapi-... -File ./input.txt
./scripts/harness-agent.ps1 -Action message -TaskId hapi-... -Prompt 'Read input.txt and continue'
./scripts/harness-agent.ps1 -Action wait -TaskId hapi-... -TimeoutSeconds 3600
./scripts/harness-agent.ps1 -Action download -TaskId hapi-... -RemotePath report.md -OutputPath ./report.md
```

The CLI's local wait timeout does not cancel server work. Its generated
idempotency key is written to stderr for recovery. Downloads refuse to overwrite
an existing destination. No recurring checks or automation are configured.
