# DeepSeek Harness

The optional [Harness Agent API](../../docs/HARNESS_AGENT_API.md) provides
Bearer-authenticated task submission, continuation, status, history, cancellation
and workspace file transfer. It uses the existing durable Harness sessions and
does not introduce another model executor or alter browser authentication.

Web integration at `/harness/`, using the upstream interface from
`@deepseek-ai/dsh@0.2.1-rc.5`. Regular users run in separate managed profiles;
the admin profile includes pinned context and skills-manager plugins. This preview is not an audited security boundary;
Docker isolation is mandatory. No host directories, Docker socket, GPU or native
executor credentials are exposed to Harness.

## Features

- Persistent sessions and workspace files in `harness-data` and `harness-workspace`.
- Native attachment picker, image input, streaming, cancellation, token statistics,
  workspace tools and model selection.
- Existing local Gemma/Qwen models through the owned Windows inference worker.
- Gateway login and admin authorization on HTTP and WebSocket requests.
- No URL credential in the browser; private bootstrap helper exchanges the native
  launch credential and scopes its cookie to `/harness/`.

The container's network is internal: Internet search, remote providers and remote
plugin/package installation are not available in this deployment. Local workspace
commands are supported. Large documents should be read in parts with file tools;
attaching a file does not guarantee every byte fits the model context. The declared
context budget defaults to 131,072 tokens and output budget to 32,768 tokens per
model call, including reasoning. There is no integration-imposed total chat or
tool-step budget. A model can still end an answer early; a larger cap is not a
promise of a longer answer. The native agent reports `max-tokens` separately from
normal completion. It does not silently auto-submit repeated continuation turns.

### Auto-Continuation Preview

`auto-continue.Dockerfile` builds a version-checked preview of the native agent
loop. It continues a truncated local-model response inside the same turn at most
twice, only when visible text has changed and no tool has executed in that turn.
It skips continuation for queued user input, cancellation, no visible progress,
repeated text, or after 30 minutes. Pending automatic input is discarded on
cancellation or later reattachment. User input and normal tool execution are not
discarded. A turn with any tool call remains manual because previous file or
external changes cannot be guaranteed idempotent. The limit is a safety bound,
not a guarantee that semantic repetition is impossible. This preview is not
deployed by building it; run the isolated synthetic checks before rollout.

`HARNESS_MODELS` entries accept integer `contextWindow` and `maxTokens` overrides
(up to 262,144 context tokens, subject to the model's actual supported capacity).
The pinned native Models settings editor also allows explicit provider-model
budgets. Context declarations must agree with the native runtime configuration;
OpenAI-compatible Ollama requests cannot set `num_ctx` themselves. The owned worker
supports `INFERENCE_MODEL_CONTEXT_LENGTH`, `INFERENCE_MODEL_FLASH_ATTENTION`, and
`INFERENCE_MODEL_KV_CACHE_TYPE`. This deployment uses `131072`, `true`, and `q8_0`.
The context override applies only to `/v1/` calls, not native prompt-assistant
requests. KV-cache quantization is separate from model weight quantization. No
ordinary Ollama process or system-wide environment variable is changed.

On this RTX 5090, a real 128K Gemma 31B Q4 request stayed entirely on GPU (about
28.2 GiB total GPU memory used). Qwen 27B Q6 also stays fully on GPU at 128K;
the measured decode rate was 94.2 tokens/second (Gemma 31B: 60.3). These are
specific benchmark results, not a speed guarantee for every prompt or tool call.
Qwen Q8 weights have been retired in favor of Q6. Startup migrates the local
provider catalog and local default model without overwriting explicit Q6 budgets.
Saved next-turn selections are migrated through Harness's session API; historical
messages retain their original model metadata. Use E4B for lightweight work.
256K is an explicit, separately measured profile, not a universal safe default;
E4B's installed model metadata supports at most 128K.

Automatic compaction keeps the latest 16,384 tokens verbatim, reserves 8,192 tokens
of headroom, and uses at most 8,192 summary tokens. At the default output budget,
pressure starts near 90,112 tokens (token measurement is approximate). Old history
becomes a durable summary, not an exact replacement for source documents. Files
and original session logs remain available. `/compact` also works manually.

Startup upgrades only the old integration-owned 16,384/4,096 model defaults in
the existing YAML/JSON profile patch. Explicit tuning, unrelated providers and
plugins are preserved. Migration is atomic and saves the original with mode 0600.
An existing compaction override is respected. Rollback must restore the saved
profile patch as well as the previous image and worker configuration.

For this shared admin workspace, `HARNESS_PAUSE_MINING=true` and an explicit
`HARNESS_MINING_USER_ID` (an enabled admin) opt in to automatic mining management.
Generation priority settings are not changed. Each local model request retains a
durable mining reservation until its native process owner confirms shutdown;
Gateway/worker recovery uses the same evidence before restarting the selected BAT.

## Story Writing

Admin Harness makes `story-writing-v2` available for native model invocation on
fiction and revision tasks. `/story-writing-v2` still works explicitly, and the
legacy `/story-writing` remains in the manual picker but not in the model's
automatic catalog. The optional Story M1 checkpoint is separate: it needs the
agent-loop overlay as well as an explicit V2 invocation. Tenant Harness is not changed by
`deploy-story-v2-default.ps1`. Both versions are instruction bundles, not models.

The legacy package below includes craft, revision, long-form and erotic-writing references.
It differs from the supplied archive in two ways: the `description` frontmatter
is quoted to make the YAML valid, and the entrypoint and long-form reference now
require separate explicit consent for reading and writing persistent Mnemon memory.
Without the relevant consent or an available store, they use only supplied context
and do not make a memory update a condition of completing a chapter. These are
instruction-level safeguards, not enforcement by the installer or memory provider.
The erotic reference contains explicit and coercive material. Skill instructions
do not override the host's safety policies or grant permission to access or modify
user material.

The installer validates the package with the Harness YAML parser and refuses to
replace an existing different or invalid skill, including a user-authored version
with malformed YAML. A fresh install is staged outside the watched skills directory.
This package preparation does not authorize deployment or production access.

### Explicit Replacement Procedure

The normal installer always refuses to replace a different or invalid skill. The
separate replacement mode must not be run without explicit user authorization for
the specific replacement. This document is not authorization to access or change
production. Do not run the deployment script as part of package preparation.

1. Obtain authorization, identify the exact candidate and `DSH_HOME`, and stop all
   processes that can read or modify the skill, its parent directories, or backups.
   The confirmation flag is an operator assertion; the tool cannot enforce this
   quiescence. All directories involved must be trusted and remain unchanged by
   other processes until verification or recovery is complete.
2. Confirm that the existing tree contains only regular files and directories,
   with no symbolic links, hard links, or special files. Confirm sufficient free
   space and that the skill, transaction directory, and candidate can be renamed
   on the same filesystem. Paths to the home and candidate must not traverse
   symbolic links. The backup directory must be private and owned by the operator.
3. From a reviewed environment with the Harness YAML dependency installed, run
   `node install-story-skill.mjs <candidate> --replace-existing --confirm-quiesced`
   with `DSH_HOME` explicitly set to the authorized home. Both flags are required;
   this is an explicit replacement, not a fresh-install or deployment command.
4. The tool copies the entire old tree into a private transaction under
   `DSH_HOME/.story-writing-backups/`, verifies every file's contents, the tree and
   mode bits, and rechecks the original before moving it. It stages and validates
   the candidate, moves the old directory to `original`, installs and verifies the
   candidate, and reports both `backup` and `original` paths. Keep both: `original`
   is the exact renamed directory, while `backup` is a separate verified copy.
   Verify the result before restarting the stopped processes.
5. On an ordinary failure after moving the original, the tool moves any installed
   candidate aside and restores and verifies the original. It never deletes the
   transaction. On rollback failure or interruption, keep processes stopped and
   preserve the transaction and any current target. Inspect their paths and contents
   without following links; only when the target is absent and `original` is known
   to be the old tree, rename `original` back to `skills/story-writing`, then verify
   the entire restored tree against the independently saved `backup`. If a target
   is present, do not overwrite it: quarantine it under a new unused name only
   after identifying it. If any state is ambiguous, stop for manual review. A copy
   interrupted before verification must not be treated as a verified backup.

The copy verification covers file bytes, names, directory structure and Unix mode
bits, not ACLs, extended attributes, ownership, or durability across power loss.
The retained renamed `original` preserves filesystem metadata, but neither a
filesystem failure nor interference by other processes can be ruled out by this
script. If those limitations cannot be accepted, do not replace the skill; first
arrange and verify an independent filesystem-level backup and recovery method.

## GPU Admission

The private model proxy permits only `/v1/models` and `/v1/chat/completions`.
It authenticates to the native worker using a credential not available to Harness.
The worker obtains a durable GPU permit from `/internal/gpu/harness/permit` before
starting its own Ollama process. It never proxies to ordinary Ollama directly.

Mining and other jobs block new inference. Harness cannot directly control mining;
the Gateway's explicitly configured mining reservation policy owns pause/resume.
The model adapter's general retry policy remains disabled. The Gateway waits up
to four minutes only for the native worker's exact, pre-dispatch `gpu_busy`
refusal. Network failures, executed requests and 5xx responses are never replayed.
Cancellation holds the permit until the owned process tree has stopped. Windows
stop proof includes descendant process handles, not only job accounting.
For successful OpenAI SSE calls, the native worker withholds `finish_reason`,
usage and `[DONE]` until physical stop and durable permit closure. Text deltas
remain live; the next agent step cannot outrun the previous stop receipt.

## REA And Ghidra

`HARNESS_REA_ENABLED=true` adds an image-owned stdio MCP bridge, pinned to
`rea-agents@6.3.0`, and its `reverse-engineer-anything` skill. The MCP client uses
the existing pinned Harness package, not a second host or Docker connection.
REA sees the container workspace, including files uploaded to Harness, but no
Windows host directories. The REA npm dependency tree lives separately in
`/opt/rea`; the existing Harness dependency versions are preserved. Its pinned
Koffi 3.1.1 loader receives an exact-match build patch to select the musl binary
on Alpine; with gcompat, the upstream glibc-first fallback aborts instead of
throwing a recoverable import error. A changed version or source fails the build.

`mcp__rea__catalog`, `mcp__rea__tool_schema` and `mcp__rea__invoke` expose the
complete 139-tool backend through paged discovery. The agent loads a tool's full
schema on demand and passes its raw name plus a JSON object to `invoke`. Loading
all schemas eagerly made pi-ai estimate 176K tokens and clamp output to one token
even at a 128K context; compact discovery reduces the initial estimate to 11K.
No model context size or output budget is falsified to work around that clamp.

Ghidra 12.1.4 and a full OpenJDK 21 are bundled for headless native analysis.
The official release archive is verified with SHA-256
`ddac49f903da9d5bac833e5cc79395098b9c33cfd3279be5f31bd00387d2d4db`.
Ghidra uses a 2 GiB heap and the Harness container receives 4 GiB total memory.
Its PID/thread cap is 256: the previous 128 cap was insufficient for concurrent
Harness and Java native analysis. Root/capability/filesystem restrictions remain.
The Alpine deployment is outside REA's general supported host baseline; the
Ghidra path is verified separately with a real ELF import and decompilation.
Browser-runtime, IDA, Hopper, JADX and remote Internet access are not bundled.
Do not assume all 139 discoverable tools have their optional external runtimes.

`tools/rea-check.mjs` checks discovery, pagination, schema lookup and malformed
invocation rejection, then actually imports/decompiles/closes
the image's Java launcher through Ghidra. `tools/rea-profile-check.mjs` checks
the active MCP plugin and skill through the authenticated Harness RPC. Its
opt-in `QA_AGENT=true` mode is only for a dedicated synthetic test profile.
`tools/gpu-stream-check.mjs` performs two real, short model calls, cancelling
each response immediately after the terminal frame like the model adapter.

## Configuration

Use `compose.yml` as an overlay to the site's base Compose configuration. Generate
four distinct random credentials, each at least 32 ASCII characters:
`HARNESS_BOOTSTRAP_KEY`, `HARNESS_MODEL_KEY`, `HARNESS_CLIENT_KEY`, and
`HARNESS_ADMISSION_KEY`. Never reuse the Gateway session secret.

The native worker needs `INFERENCE_OLLAMA_ADDR`, `INFERENCE_OLLAMA_CLIENT_KEY`,
`INFERENCE_OLLAMA_ADMISSION_URL`, and `INFERENCE_OLLAMA_ADMISSION_KEY`. Bind only to
the trusted server LAN address. Deploy while no inference/generation is active.
Do not enable the unrelated global Ollama or ComfyUI guards merely for Harness.

Back up both Docker volumes and the production/native configuration. Preserve the
Harness image and native worker build together during rollback. A normal container
recreation preserves sessions, workspace, settings and the browser-auth secret.

## Russian And Mobile UI

The image includes `@ai-gateway/harness-ui`, an external plugin using the native
locale and slot APIs. Russian is the default; the selected language persists in
browser localStorage. The maintained dictionaries include the pinned context
and skills-manager plugin interfaces. Model IDs, commands, protocols and app names remain
literal. No model prompt or user content is translated by this UI plugin.

Below 720px the sidebar becomes a drawer, chat uses the full width, settings use
scrollable horizontal navigation, and the composer follows the visual viewport
above the keyboard. The upstream right panel keeps its native mobile fullscreen
behavior. Page zoom is not disabled. CSS-module selectors must be reverified
when upgrading Harness.

Build all three candidates with `pwsh -File scripts/build-harness-rc5.ps1` from
the repository root. The script verifies the pinned Ghidra archive in
`artifacts/rea-6.3.0-inspection` (or `-GhidraDirectory`), builds Harness, the
user image and image-service image, and runs offline test suites. Node packages
and plugins use checked-in lockfiles; Alpine packages are not pinned to a
repository snapshot. Building does not deploy or restart production.
The old incremental Dockerfiles and release scripts refer to historical images;
they are not the rc.5 build chain.
For the historical `rea.Dockerfile` only, use the repository root as the build
context and pass `--build-context ghidra=<archive-directory>` to BuildKit.
Use the same pinned archive as above; do not copy it into the source tree.
`ui/build.mjs` assembles human-maintained dictionaries and styles without a new
production dependency. `tools/extract-locales.cjs` reads the public installed
client bundles through Acorn; `tools/verify-locales.cjs` verifies exact key and
placeholder coverage against that extraction. Development npm dependencies are
installed with `--ignore-scripts` and are excluded from the image.
`tools/verify-plugin-locales.mjs` checks plugin dictionary coverage, placeholders,
versions, and client hashes during the image build. Re-extract and review those
dictionaries when either pinned plugin changes.

The rc.5 upstream settings mirror uses the host settings API. Its exact verified
client hash is checked at build time; unexpected changes fail the build. The
legacy alpha patch remains supported for its exact input only. Origin strings
are validated as exact HTTPS origins; these checks do not replace Gateway
authorization or origin checks.

`ui-test.https.compose.yml` uses a self-signed TLS test carrier and an internal
Docker DNS alias, without connecting to production. `settings-check.cjs` reproduces
the old error, then checks provider catalog reads, durable theme writes, reload and
welcome acknowledgement. `tools/managed-settings.test.mjs` covers the exact-origin
policy and deny-by-default cases. Mobile QA now asserts the catalog contents, not
just the visibility of the Models tab.

`mobile-check.cjs` uses the dedicated `ui-test.compose.yml` fixture: Russian and
English persistence, mobile settings/models, attachments, streaming, cancellation,
history reload, drawer behavior, dark/light screenshots and reduced viewport
height. It never submits work to a real GPU. Browser viewport resizing approximates
keyboard geometry; a physical Android/iOS keyboard is still a separate device test.

Only recreate the `harness` service for this UI release; do not run the original
full integration installer (which also changes the native executor). Back up the
profile manifest and Compose override first. Startup adds a single image-owned
profile dependency and symlink; existing profile bundles/settings/history stay
intact. On rollback restore the prior profile manifest and remove only the exact
image-owned addon symlink, then recreate Harness with the prior image.

## Harness Task Retention

`HARNESS_TASK_RETENTION=true` enables task-scoped retention only for local Harness
agents. The image patches the pinned Pi AI adapter to pass a private session header
and installs lifecycle hooks in the server addon. Each turn registers a task before
its first model request, refreshes it every 10 seconds (including tool execution),
and releases it on completion, cancellation or disposal. The private model proxy
also allows `POST /harness/task`; this endpoint is not browser-accessible.

The native worker accepts retention only on its Harness admission listener. Live
agents share a single serialized executor pool, so delegated tasks cannot deadlock
behind their parent's GPU permit. The owned Ollama process and loaded model survive
between model steps; ordinary inference requests retain their existing one-shot
lifecycle. Explicitly switching models may replace the resident model: the runtime
still permits only one loaded model, not several large models at once.

The last task release cancels outstanding HTTP, physically stops the owned process
tree, and only then closes the durable GPU permit. Mining can resume after that
receipt. Missing heartbeats expire after 90 seconds; an unconfirmed physical stop
fences the executor rather than declaring the GPU free. A crashed native worker
retains the existing Windows process-owner and durable recovery protections.

The Windows worker also keeps a read-only RAM cache of the last successful
Harness chat model's local weight files for up to 15 minutes after the latest
response. It maps the existing Ollama blobs rather than copying them or retaining
the Ollama process. The cache holds at most one model (32 GiB of weight files),
skips or releases the mapping under memory pressure, and never owns a GPU permit.
The OS can reclaim file-backed pages earlier and can retain ordinary file cache
after the mapping is closed. Cache preparation failures leave model loading unchanged;
chat context and KV state are not cached by this feature.

Deploy the gateway, native worker and Harness image together using
`scripts/deploy-harness-retention.ps1`, only while both GPU work and Harness turns
are idle. The script backs up the prior binaries/Compose override, verifies exact
candidate hashes, preserves model configuration and unrelated host processes, and
rolls back on failed readiness. Do not run it over an active user task.

`ui/task-lease.test.mjs` checks heartbeat, cancellation and ambiguous admission.
`tools/task-retention-fixture.mjs` and `tools/task-cancel-check.mjs` exercise the real
Harness lifecycle in an isolated container without GPU work or user files. Native
Windows tests prove process reuse and physical stop; PostgreSQL tests cover permit
retention, delegation, cancellation, lost heartbeat and denied non-Harness scope.

## Ultra Image Handoff

The private `krea_ultra` tool requires a human model choice before generation
or GPU reservation. Preparation may upload references without GPU use. The native Harness question lists installed Krea2
models with readable names and exact filenames. A model supplied by the LLM only
orders the choices; it cannot confirm one on the user's behalf. Skipping the
question starts no image job. The choice is reused within the turn, can be changed
with `select_model`, and is cleared when that turn ends.

The shared GPU gate drains active text responses and releases every retained local
agent lease before image dispatch. The native worker physically stops its owned
Ollama process before acknowledging release. Ultra reports completion only after
the image executor has unloaded its models and measured idle Torch memory. The
next Harness model request reacquires the GPU and reloads that agent's original
text model, preserving the conversation and tool result. Cancellation or an
unconfirmed unload does not authorize overlapping GPU ownership.

`ui/image-model-choice.test.mjs` covers human confirmation, reuse, cancellation,
stale choices and concurrent requests. `ultra-choice-test.compose.yml` exercises
the native question through the real Harness UI on an isolated fake HTTP service.
`scripts/verify-ultra-handoff.mjs` is an opt-in, neutral production probe for the
real text/image/text sequence; run it only while user tasks are idle.

## Shared Prompt Guides And LoRA Knowledge

`krea_ultra` action `prompt_guide` reads the exact
`promptassistant.EnhancementInstruction` used by the website assistant, including
its existing style profiles, Krea2 edit-profile mapping, reference roles and
CFG-dependent negative instructions. There is no second prompt-writing guide in
the addon. Its format directives apply to image prompt fields, not the agent's
entire conversation. New or changed guidance is returned before image dispatch.

Actions `loras` and `lora_info` read the local LoRA Manager catalog and the
installed version's card through a private broker. Search results are paginated
and contain only confirmed Krea2, non-excluded files; details expose descriptions,
version guidance, triggers, notes, saved usage tips and a revision without host
paths, credentials or example media. Missing recommendations remain missing.
The addon makes the agent review new/updated cards and choose explicit weights
before GPU handoff. The microservice independently checks family compatibility
before queuing a job. Ordinary website catalogs and generation policy are unchanged.

## Integration Verification

`ui-check.cjs` runs against the opt-in `TestHarnessUIIntegration` fixture and a
synthetic OpenAI streaming server in a dedicated internal Docker network. It checks
file attachment, session reload, streaming cancellation, workspace shell execution
and desktop/mobile screenshots. It does not use a real model or GPU.

Go tests cover authentication, host/origin restrictions, cookie filtering, model
route allowlists, busy errors, durable GPU permits and native cancellation receipts.
Database tests require a dedicated `TEST_DATABASE_URL`, never the production DB.
The UI fixture pins an internal `10.253.240.0/24` network. Do not let Docker
auto-allocate a test subnet: after exhausting its 172.x pools it can choose
192.168.0.0/20 and shadow the Windows executor's LAN address. Before overriding
`HARNESS_UI_TEST_SUBNET`, verify it does not overlap any host/LAN/VPN/Docker route.
Run one fixture project on the pinned subnet at a time and clean up only its
explicitly named Compose project after verification.

## Image Delivery And Preparation

Use `krea_ultra` action `prepare` for one combined model-catalog, workflow-overview,
shared-prompt-guide and resolution response. A separate `plan` remains available
for complex settings, but `generate` always validates its live plan internally.
Do not request the full 341-control schema for a normal generation. No quality
defaults, GPU ownership checks or human model confirmation are bypassed.

Identical reference bytes are uploaded once per active task (SHA-256, bounded
10-minute cache). The broker reuses its verified ComfyUI schema rather than
rebuilding the unrelated website model catalog for every Ultra action.

Finished PNGs are published atomically inside the current chat's working directory
under `generated/krea-ultra/<job_id>/`. A successful tool result appends the native
`deliverables/presented` event without an additional LLM `present` call. The image
appears in the live tool row and as a large permanent attachment after the turn
closes, with authenticated original download, full-screen pan/zoom and mobile
pinch. Composer reference thumbnails and non-image deliverables are unchanged.
The pinned SDK extension is shape-checked by `ui/patch-ultra-ui.mjs` during build.

If output delivery fails after GPU completion, use `action=retrieve` and `job_id`.
This restores files to the current workspace without another GPU generation.
Old service outputs and histories are not deleted or moved. Preview/download use
the same session workspace boundary as file management; preview is PNG-only.

Results report preparation (including any model-choice wait), GPU handoff, image
job, output delivery and total tool times. These are measured durations, not model
inference speed claims. `ultra-images-test.compose.yml` and `ultra-images-check.cjs`
verify delivery before the final LLM reply, reload persistence, original bytes,
mobile pinch, desktop wheel zoom and four responsive viewport widths without GPU.

The standard/PTC/Cordis presets isolate their own compaction engines. Root-profile
compaction settings do not configure those instances. `patch-compaction.mjs` adds
the same integration defaults to these image-owned presets while preserving
explicit preset tuning and YAML JavaScript tags. It reserves 8192, not 65536,
tokens for the auxiliary summary; 128K context and ordinary reply budgets remain
unchanged. `compaction-calls.mjs` keeps auxiliary compaction under the shared GPU
handoff gate, including after an image unload, and disables extra reasoning only
when the exact model advertises `none`. Idle manual compaction releases its lease.
