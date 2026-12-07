# Lonecat Krea2 Full Graph Adapter

## V29 Encoder Selection Guard

`web/gateway_krea_pro_guard.js` is an independent local ComfyUI extension. It is
installed into the already served LC123 `web/` directory under its own filename;
no upstream file is overwritten and a server restart is not required. Reload the
browser to load it. Keep this file when updating the node pack.

For the recognized Pro Grade encoder selector only, the extension sets the LC
bypasser restriction to `always one`. Existing choices, prompts and node modes
are not changed. Before queue submission, it checks the actual serialized graph
and rejects a missing conditioning branch or a known CLIP/MODEL bypass with a
specific recovery message. It does not queue work, use the GPU or affect other
workflows. Direct HTTP callers still need their own workflow validation.

The reported CFGGuider 2686 failure was traced structurally to switch 3541 with
no `any_*` inputs: all three encoders were bypassed and both remote toggles were
off. Enable `Base Prompt Encode` for text generation; use `Image Reference Edit`
for reference editing. The service/Harness exported graphs already explicitly
select their encoder and do not rely on these browser toggles.

Test: `node --test integrations/comfy/krea2-full/test-conditioning-guard.mjs`.

Final production checks and real job IDs: [VALIDATION.md](VALIDATION.md).

Production preset: `krea2-pro` (Krea2 Ultra, full). The old `krea2-ultra`
sampling-core preset remains separate for compatibility with saved jobs.

## Source And Coverage

Original Civitai model 2726952, version 3401757, Lonecat v26.3:
https://civitai.com/models/2726952?modelVersionId=3401757

SHA-256: `3ffa2d3c752892f95b2b586bccdf9fa8dd6ffe16d7a0809d7991bd075512c018`.
332 source nodes / 428 links are retained. Audit categorizes 219 backend node
instances, 53 virtual routing nodes and 60 UI-only nodes. Original mode, widgets,
properties and connections are preserved in `coverage.json`; no node is silently
removed from the audit because it is bypassed.

Installed packages:

- LC123 1.49.25: `6be1ab3fc8f14e6cf69f9d1eedc8567ac11cdc57`.
- MaskMaker 0.19.0: `4b8d959113dd0ceecd23f140e23dcda51f5633c0`.
- Vision 1.3.4: `c60adb321e50cb9693e26be906c049f3058ab184`.

The saved workflow's historical Vision commit was unavailable from the repository;
the current commit above is explicit rather than pretending an exact match.
All backend classes in the source resolve against the installed schemas.
The source pack licenses and notices are retained in their staging repositories.

## Browser Export

`scripts/export-krea-full.cjs` uses ComfyUI's actual frontend export, including
Get/Set, Use Everywhere, dynamic pipe sockets and bypass semantics. It does not
guess widget positions from a flat object_info list. Each adapted UI graph still
contains 332 nodes; its executable graph naturally contains fewer nodes.

Supported service operations: text generation, reference editing (1-4 photos),
Identity Edit (1-2 photos), Depth ControlNet (1 source), inpaint (Photo 2 is a
white-on-black mask), outpaint, VOSR2, lighting and face/eye/hand detailers.
50 blocks expose 341 typed controls, including Moodboard, reference balance, background
removal, skin processing, optical/color/film effects, crop, text and watermark.
Optional effects default off except VOSR2. Reports identify individually verified
CUDA runs; not every possible parameter combination or catalog model is claimed
to have been GPU-tested.

Generation POSTs are blocked by the browser harness. The staging-only validator
calls `execution.validate_prompt` and requires output `4071` specifically; a
valid side preview must not mask a broken final output. It never queues work.
The validation endpoint must NEVER be installed on production.

## Service Bindings

The production service keeps user selection of compatible Krea2 models,
encoders and VAEs. The author's file paths are not mandatory. The staging defaults
use the installed Turbo FP8, Qwen3VL BF16 encoder and Krea2 Real VAE only as test
choices, not hardcoded user model restrictions.

Positive prompt feeds `1302.inputs.text`, overriding the author's saved
caption; otherwise the serialized `text_0` may preserve an unrelated old scene.
The existing prompt assistant feeds the same binding and uses its editing profile
for photo operations. Negative prompts feed `2910` when CFG is greater than one.
Apply/restore retains both fields. LC Vision's package is installed, but its model
is not implicitly downloaded or loaded: Gateway's explicit Ollama assistant
provides that semantic path without a second hidden LLM or a return to Q8.
Main LoRA rows are empty in the tests; user-selected LoRAs remain optional.

Sampling settings bind to `3014`, seed to `3761`, dimensions to `3481`, models to
`3857`, detail settings to `3907`, optional Speed Boost to `3981`. The API graph
is exported for branch-state changes, not by guessing arbitrary widget positions.
Encoder panels and their target modes are restored together. The fourth reference
is explicitly connected to the encoder; it was only a preview in the saved source.
Speed Boost off sets growth step zero; `auto=false` alone selects manual growth.
Primary images are resized to the requested canvas. Optional source-aspect matching
and VOSR2 scale are reflected in the studio's output dimensions. Outpaint geometry
mirrors percentage padding, rotation, aspect and snap rounding before admission.
Only save `4071` is archived, using a job-scoped filename and Gateway-owned folder.

## Assets And Deployment

AnyPaint and depth-control utility LoRAs are installed with pinned revisions,
file sizes and SHA-256 checks in `assets.json`.
They are separate from the user's selected main model and optional style LoRAs.

The manifest covers 18 installed auxiliary files: SAM 3.1, the complete VOSR2
bundle, segmentation, matting and depth/normal/background-removal weights. They
are in canonical ComfyUI models directories. DINO was safely converted to
safetensors; the raw checkpoint is not installed. Existing primary resources
and the skin upscaler are resolved from the installed catalog. Hashes are verified
before copying; runtime readiness checks resources before the GPU lease. No
auxiliary model is silently downloaded halfway through a production generation.

Production integration:

- Service controls and persisted settings for jobs, drafts, recipes and repeats.
- Backed-up dependency update after an idle check; the Comfy server runs hidden.
- App-only Gateway releases with readiness checks and rollback, without replacing
  Harness or native agents.
- Real GPU tests through Gateway admission, never direct Comfy submission.
- Graph tests assert reference, identity and control nodes reach the final output.
- Schema validation covers all optional effect branches; individual GPU results,
  final dimensions and cancellation checks are retained in validation reports.

`scripts/verify-krea-pro.ps1` uses temporary admin sessions and neutral media,
then deletes its own session. UI mutations are blocked to preserve user drafts.
Reports and final images are under
`artifacts/production-release-20261013-krea-pro-r1`. Test suites cover Gateway,
store and mining; JavaScript checks cover dimensions and assistant state.

## Local Checks

```powershell
& C:/Work/Python312/python.exe scripts/audit-krea-full.py --cpu-schemas
& C:/Work/Python312/python.exe scripts/test-audit-krea-full.py
& ./scripts/start-krea-full-stage.ps1
node scripts/export-krea-full.cjs --full --variants --matrix
node scripts/prepare-krea-pro-graphs.cjs
```

The CPU stage listens only on `127.0.0.1:18188`, has independent base/user/SQLite
paths, and never replaces the production server on 8188. Stop the recorded stage
PID after verification; confirm its executable and `--cpu --port 18188` arguments
before stopping it. Do not recursively delete junction targets.
