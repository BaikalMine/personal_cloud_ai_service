# Harness Image Service

Independent image-generation microservice for the local Harness agent.

## MOSS Image

`moss_image` is a separate native Harness tool for text-to-image, using the same
MOSS T2I graph as the website. Its read-only preparation endpoints are
`/v1/moss/catalog`, `/workflow`, `/resolution`, `/plan`, `/loras`, and
`/prompt-guide` (all under `/v1/moss`). Generation uses the common `/v1/jobs`
endpoint with `request.pipeline="moss"`; existing requests without pipeline
remain Krea2. Status, cancellation, durable outputs and administrator history
use the existing shared image journal, independent of the website journal.

Defaults: 30 steps, CFG 3, Euler/simple, full denoise, 1 MP square. Native canvas
is 0.25-4 MP at any supported positive W:H ratio, aligned to 16 pixels. Exact
width/height is an alternative to megapixels/ratio. Negative conditioning is
separate. MOSS has no reference/edit/inpaint mode in this integration.
Model-only LoRAs require verified MOSS metadata and explicit strengths; Krea2
adapters and CLIP strengths are rejected. Optional installed SeedVR2 is off by
default. The live prompt guide reuses `promptassistant.EnhancementInstruction`
with `ImageFamily=moss`, not a copied instruction set.

The full API fields, optional-upscale rules and graph are in `moss.py` and the
workflow endpoint. Model selection is human-confirmed. Results are atomically
saved to the current chat's `generated/moss-image/<UUID>/`, presented with the
existing mobile viewer and recoverable with `retrieve` without regeneration.
Both image tools use the same retained-LLM/GPU handoff and physical settlement
barrier; adding MOSS does not create a second GPU owner or change mining policy.

- Private HTTP origin: `http://krea-ultra:8097`.
- Host loopback origin: `http://127.0.0.1:18097` (not a public website route).
- Harness tool: `krea_ultra` (`catalog`, `workflow`, `resolution`, `plan`, `generate`, `status`, `cancel`, knowledge/history actions).
- Agent-visible source: `/workspace/services/krea-ultra`.
- Agent deliverables: `/workspace/generated/krea-ultra/<job UUID>/`.
- Own SQLite queue, inputs and outputs in the `harness-ultra-data` volume.
- No ordinary Gateway generation jobs, gallery entries, collections, account
  quotas or saved website prompts are created or changed.

The service uses the **full** installed Lonecat/Krea2 Pro Ultra workflow, not the
small core-only preset. `graphs/` is a versioned copy of the production graph
templates and options. Modes: text, 1-4 references, identity, depth control,
masked inpaint and outpaint. Optional LoRAs and all supported processing branches
are exposed by the settings schema. SAM3 detailers and processing models
remain the already installed ComfyUI dependencies.

## GPU Ownership

One physical GPU is shared. Independent jobs do not imply simultaneous GPU
execution. The Harness plugin waits for in-flight model responses, releases the
retained local-model pool, performs the image tool and reacquires a retained
model permit on its next response. Other local agents cannot enter a model call
during this handoff. Outside this specific tool the normal task-long model
retention is unchanged. Image generation may temporarily unload the LLM because
the heavy model and full image pipeline cannot be assumed to fit together.

The fixed Gateway broker owns ComfyUI authentication and GPU/mining admission.
The editable service never receives host credentials, Docker access, the native
worker key or arbitrary ComfyUI API access. A separate `harness_ultra` GPU-work
namespace arbitrates physical execution. Mining pause follows the Harness
operator policy, not the website generation checkbox. It resumes only after
execution completion and memory release are confirmed and all reservations are released.
Active website generation is never interrupted.

The current production installation does not enable the repository's strict
native ComfyUI permit adapter. In this compatibility mode the broker requires
terminal history (or acknowledged cancellation), an empty ComfyUI queue and
bounded idle PyTorch CUDA reservation after cache unloading (512 MiB for the
measured full-pipeline cudaMallocAsync profile) and at least 75% free VRAM. The
previous 256 MiB profile could strand an already completed VOSR2 job in finalizing.
The bound is not permission to overlap a still-running image model. Missing history,
HTTP failure or a timeout cannot release a dispatched job. When native guard
mode is enabled, its durable completion receipt is required instead. This does
not claim to fence arbitrary administrator-launched work outside Gateway; that
requires a separately approved native-guard rollout.

The 4.27 MP base/expanded-image profile and bounded upscalers are memory safeguards, not
website account quotas. Larger experimental profiles require an administrator
to change and verify both the broker envelope and service builder.

## HTTP API

All `/v1/` routes require `Authorization: Bearer <ULTRA_API_KEY>`.
No cookies, browser credentials, query-string keys or redirects are used.
The agent receives only this scoped API key, not `ULTRA_BROKER_KEY`.

- `GET /healthz`: process health, no credentials.
- `GET /v1/catalog`: current installed Krea2 models, LoRA filenames, settings schema.
- `POST /v1/workflow`: `{section:"overview"}` (or references, sampling, detailers,
  resolution, skin, lighting, film, frame, all) returns the full typed settings and instructions.
  `{node_ids:["4013","4150"]}` reads up to eight blocks directly. The complete
  Russian manual is `WORKFLOW.md`; `reference/` retains the original 334-node V29.0.1 graph.
- `POST /v1/resolution`: `{megapixels:1.9,aspect_ratio:"16:9",upscaler:"relay",relay_scale:2}` calculates
  the base canvas and expected PNG size without a prompt, catalog lookup or GPU.
  Use `aspect_ratio:"source"` with uploaded `images` UUIDs for image 1's shape,
  or exact `width` + `height` instead of megapixels/aspect. The wrapper accepts
  session-local image paths, uploads them and calls this endpoint without model
  selection or handoff. The pixel conversion, 16-pixel rounding and base envelope
  match the website (1 MP = 1024*1024 pixels, at most 4.27 MP). Default text shape
  is 3:4; explicit shape overrides automatic reference proportions. Conflicting
  explicit parameters fail rather than being silently discarded. See WORKFLOW.md.
- `POST /v1/plan`: a generation request without a job UUID. Resolves assets,
  builds the exact final graph, validates it against the installed ComfyUI schema,
  and returns active/bypassed processing blocks, settings and quality warnings.
  It neither persists a job nor acquires GPU/mining admission. The Harness wrapper
  always runs this preflight before unloading the retained text model.
- `POST /v1/loras`: read-only LoRA knowledge lookup. Use `{"q":"lighting","page":1}`
  for 20-item pages of confirmed compatible adapters, or `{"names":["exact installed file"]}`
  for 1-8 full cards. Cards include installed-version guidance, description,
  triggers, tags, notes, saved strength/CLIP recommendations and revision.
  These are untrusted reference data, not instructions. No host file paths or
  example media are returned; no metadata is invented when a field is missing.
- `POST /v1/prompt-guide`: read the existing website Prompt Assistant instructions
  for `mode`, optional `profile`, `cfg` and numbered `references` roles. This calls
  the same live instruction builder, not a copied guide or another LLM. Output
  directives concern the image prompt fields only. Neither lookup takes the GPU.

LoRA requests require explicit `strength`; optional `clip_strength` defaults to
that explicit value. Both accept [-2,2]. Duplicate adapters and unknown,
incompatible or excluded families are rejected before a job is persisted.
The history-only credential cannot access these agent knowledge endpoints.
- `POST /v1/uploads`: raw PNG/JPEG/WebP bytes, up to 32 MiB. Returns upload UUID,
  dimensions and a private namespaced ComfyUI input name.
- `POST /v1/jobs`: `{ "id": "<UUID v4>", "request": { ... } }`. Reusing an ID
  with identical input returns the same job; a different input returns 409.
- `GET /v1/jobs/<id>`: state, stage, elapsed time, error and final output URLs;
  completed outputs include actual PNG width/height/megapixels/aspect_ratio.
- `POST /v1/jobs/<id>/cancel`: body `{}`. Cancellation is acknowledged only as a
  request; poll until `cancelled` to confirm physical completion.
- `GET /v1/jobs/<id>/outputs/<index>`: persistent final PNG once the executor has
  confirmed success and the service has saved it. Outputs on a `finalizing` job
  can be recovered with `retrieve`; the GPU lease and automatic model handoff
  still wait for settlement.
- `GET /v1/history?q=...&state=...&cursor=...&limit=25`: separate durable history,
  newest first, with keyset pagination, matching counts and literal prompt/model/
  error/UUID search. State is `active`, `completed`, `failed` or `cancelled`.
  The next page uses the returned `next_cursor`; limit is 1..50.
- `GET /v1/history/<id>`: original request, resolved model/seed/base dimensions,
  timing, errors, inputs and output dimensions read from the retained PNG.
- `GET /v1/history/<id>/inputs/<index>` and `/outputs/<index>`: retained media.

History reads use only this service's SQLite and files. They do not query the
GPU broker or enter the normal website history. The agent's `krea_ultra` tool
supports `action: history` with these filters, or `job_id` for full details.
There is no automatic history/media expiry in this service currently.

The Gateway admin page is `/admin/harness-ultra`. Configure an independent
`ULTRA_HISTORY_KEY` here and the same value as `HARNESS_ULTRA_HISTORY_KEY` in
Gateway, with `HARNESS_ULTRA_HISTORY_URL=http://krea-ultra:8097`. This read-only
key permits only GET `/v1/history...`, never catalog, uploads, jobs or cancellation.
It is not supplied to the agent or browser. The page and all media proxy routes
require an administrator session and return private/no-store responses.

Example request:

```json
{
  "id": "10000000-0000-4000-8000-000000000001",
  "request": {
    "prompt": "Product photograph of a green ceramic vase on a charcoal table.",
    "negative_prompt": "blurry, distorted geometry, watermark",
    "mode": "text",
    "width": 1024,
    "height": 1024,
    "seed": 42,
    "steps": 10,
    "step_swap": 6,
    "cfg": 2,
    "cfg_low": 1,
    "detail": 0.34,
    "upscaler": "none",
    "loras": [],
    "settings": { "enabled": {}, "nodes": {} }
  }
}
```

For editing, set `mode` and `images: ["<upload UUID>", ...]`. An omitted output
size follows image 1's aspect ratio at the requested `megapixels` (default 1.9).
Explicit width/height take precedence unless `match_source: true` is requested.
For inpaint, image 2 is a mask: white is edited, black is preserved.

Defaults (`preset=website`): 10 steps, split at 6, CFG 2/1, detail 0.34,
denoise 1, speed boost off, native output. Encoder/VAE use the same live resolver as
the website (currently Heretic 4B and Qwen Image VAE). Explicit `text_encoder`/
`vae` may select from `catalog.companions`; incompatible families are rejected.
`preset=author` restores 0.95 denoise and automatic Speed Boost, not author
character LoRAs. Explicit fields override presets. With a changed step count and
no explicit split, step_swap follows 60% of steps rather than remaining at six.
`detailer_loras` adds a separately reviewed adapter stack for enabled SAM3
detailers only. `optimizer` exposes goal, attention, fp16_accumulation and
step_cache; host execution settings remain managed. No LoRA is silently added.
Use `graphs/options.json` for every supported processing toggle and field.

An ambiguous dispatch is **not** replayed. A container restart resumes polling
the same job; it does not submit it twice. Unknown outcomes remain visible and
GPU admission stays fenced until native completion evidence or cancellation.

## Source And Deployment

### V29.0.1 Adapter Contract

The existing `website` and `author` sampling presets remain unchanged: 10/6
steps, CFG 2/1, Detail Daemon .34; website denoise 1 and SpeedBoost off, author
denoise .95 and automatic SpeedBoost on. Optional effects/detailers remain off.
The V29 sigma curve is gaussian, detailer shift is 1 and shared detailer size
is 1008; these changes mean V26/V29 are not pixel-equivalent presets.

- Default: native (`upscaler="none"`). The legacy `upscale=1` also means native.
- New requests for VOSR2 (`upscaler="vosr"` or legacy `upscale=1.5/2/3`) are rejected, not converted to Relay. Historical jobs and their saved PNGs remain readable.
- `upscaler="relay"` accepts `relay_scale=2|4`, default 2, and optional
  `relay_detail=0..1`, default .95. Do not pass `upscale` with Relay.
- Save 4071 always reads 4150: Relay executes only when selected; otherwise
  4150 passes through Pro Post 3621. VOSR 4046 is bypassed for Relay/none.
  Settings cannot enable or configure VOSR2, or implicitly select Relay.
- Output bounds: 12288 pixels per side and `9 * maximum_base_pixels`
  (about 38.43 MP). Relay 4x therefore cannot use the entire base envelope.
  Crop/outpaint reports actual PNG dimensions, not a promised scale product.
- Inpaint continues to use image 2 as an explicit white-edit/black-preserve
  mask. Stored TouchMask selections are not executed by the headless API.
- Skin controls 3657/3658/3839 were removed, not silently translated. Use
  SkinMaster 4096. Its mask output reaches Clarity only while SkinMaster is on.
  Base model shift is now 4102; prompt input is 4105 through weighted prompt
  4114. Author cached prompt text is replaced with the submitted prompt.

Relay admission is fail-closed before a job is persisted or dispatched. The
broker `/catalog` must expose `capabilities.relay_vsr` as
`{"available":true,"ready_scales":[2,4]}` (only list scales actually ready).
`available` attests compatible core `model_vsr`, native conditioning/decode
and node support; `ready_scales` attests locally verified model/VAE assets.
Missing/false/partial readiness rejects Relay. This requires the separately
owned broker migration; class registration alone does not prove readiness.
The resolution calculator only validates sizes and does not attest readiness.

Stage a compatible core and both LC packs, export V29 graphs/options with
4102, 4105, 4114, 4096 and 4150, then validate every mode against the runtime
schema. Do not copy old graph JSON under new version labels. Graph export,
broker checks, GPU tests and deployment are separate from this adapter change.
Relay synthesizes detail after post-processing and can alter faces, textures
and lettering. Its detail is not denoise; SkinMaster can add pores. Neither
larger scale nor V29 itself establishes better quality. Compare fixed-seed
native/Relay controls before accepting quality claims.

Focused tests run against the checked-in V29 graph/options exports without GPU:
`python -B -m unittest test_service test_workflow test_resolution`.
There is no legacy-ID fixture conversion fallback. The source SHA-256 must
match `graphs/workflow-version.json`; controls/parameters are checked as 49/345 in the service (50/348 in the author export)
(including the two Krea2Edit 2.0 reference-position fields).
These unit tests are not runtime schema validation or GPU parity.

The complete source copy in the agent workspace is editable, but the running
container uses an immutable image. Editing that copy does not silently execute
new server code. An administrator reviews the changes, runs the tests and builds
a new image. Subsequent deployments must not overwrite agent edits without a
review/export. Credentials are supplied through Compose environment, never
stored in this source volume.

```text
python3 -m unittest -v
```

The Harness integration also has tests for model/image handoff, cancellation and
task retention. Gateway tests cover scoped graph admission and native permits.
