# Qwen Catalog and Generation Mode Switching

## Scope

- Recognize Qwen Image 2.1 diffusion models under `Qwen 2.1`, `qwen2.1`, and both legacy folder names, with either path separator.
- Preserve the exact ComfyUI model name/ID; do not move or rename installed files.
- Synchronize workflow field visibility after every workflow selection, including missing-model selections and scenarios with no available workflow.
- Add explicit positive/negative prompt clearing and one-step undo. Keep media, workflow and generation parameters intact. Disable clearing while the assistant is busy.

## Evidence

ComfyUI advertises the updated model:

`Qwen 2.1\realistic\redqw21UNLOCKEDV2TI2I_redqw21UNLOCKEDV2_3258921.safetensors`

The prior classifier accepted only `QwenImage2.1` and `Base_Qwen_2_1`, excluding that model. Tests cover the actual new filename, directory nesting, slash/backslash paths, legacy names and rejection of unrelated versions/encoders.

The video-field regression is reproduced on the deployed baseline when ordinary MiniMax is unavailable and AIHUB has no matching model option: duration stays hidden. The candidate shows the controls without incorrectly marking the editor ready to launch. Normal image/video transitions, AIHUB, return transitions and Qwen editing are also tested.

## Verification

- Go catalog/Qwen workflow tests pass on the isolated release source.
- JavaScript syntax checks pass.
- Six new mobile/desktop mode-switch and prompt-clear tests pass.
- Eight existing mobile/desktop Qwen UI tests pass.
- Five existing payload golden tests fail against stale snapshots on both baseline and candidate. Actual candidate/baseline launch payloads have identical SHA256 hashes for all five cases. No goldens were overwritten.
- Mobile prompt controls inspected in the rendered screenshot; overflow checks pass.
- Authenticated production smoke using the previously authorized `workflow-test` account confirms two available Qwen models, including the updated model, enabled/visible video duration and quality controls, the prompt clear action, and zero page errors. Temporary authentication session removed in `finally`.
- Gateway reports healthy; `/healthz` and `/readyz` return HTTP 200. ComfyUI remains responsive with no queued/running requests.

No real GPU generation was launched for this catalog/form fix.

## Deployment

Image: `ai-gateway-ready:20261001-qwen-mode-switch`

Source snapshot commit: `8e366c435f0468bd8fdf1cb1cd6d10d74b00e360`

Prepared from the exact deployed `production-release-20260925-model-folders-r5/source` snapshot, overlaying four runtime files and two focused test files. Unrelated current worktree changes are excluded.

Only Gateway was recreated after checking there were no active generation/assistant/GPU tasks. ComfyUI, mining and other executors were not restarted. No database schema changes or model-file changes.

Compose override: `artifacts/production-release-20261001-qwen-mode-switch/docker-compose.override.yml`.

Rollback: use the previous `production-release-20260925-model-folders-r5/docker-compose.override.yml` with `C:/ai-access-gateway/docker-compose.yml` and recreate only `app` after checking active tasks.
