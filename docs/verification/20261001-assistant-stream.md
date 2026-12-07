# Durable Assistant Streaming, 2026-10-01

## Released

- Gateway: `ai-gateway-ready:20261001-assistant-stream3`.
- Gateway source snapshot: `d5e861a60201878b8f95ebd7388094306e888c5e`.
- Windows owned worker: `20261001-assistant-stream2`, source `b9ba6ecbba0f6d7e4833798ba9ac26244a6107fc`.
- Migration 97: encrypted, expiring, run-token-fenced inference progress.
- Deployment snapshot contains only reviewed changes over the preceding Qwen/mode-switch release. Main dirty checkout was not released or reverted.

## Behavior

- The executor reads Ollama NDJSON while maintaining native process ownership and physical-stop evidence. Saved immutable requests remain non-streaming; the dispatched transport copy enables streaming.
- Only user-facing prompt text is presented, including plain text and fenced JSON. Dedicated thinking chunks and inline think blocks are not displayed.
- Live snapshots are encrypted and periodically saved. Owner-scoped job GET retrieves them; the existing controller remains the sole submit/recovery/polling owner.
- During execution the UI displays elapsed time. Final token counts and generation speed come from Ollama completion metrics, not estimates. The live output never focuses an input or permits applying an unfinished answer.
- Original AIHUB LTX text is saved with the original prompt, returned by durable recovery and preserved in drafts and generation source parameters. Restoration includes an originally empty LTX field.
- Keeping the current applied prompt after reopening the assistant preserves provenance and the original restoration action.

## Verification

- 61 Node assistant lifecycle/progress tests passed; 10 payload tests passed.
- 12 Playwright scenarios passed across mobile 390px and desktop 1440px, including LTX restoration, Keep after Apply, delayed saves, failure retries, reconnect and focus.
- All `TestDurableAssistant*` integration scenarios passed on a temporary isolated PostgreSQL instance. The live test verifies encrypted storage, ownership, intermediate visibility, reconnect, final usage and exactly one model call.
- The inference package passed its full test suite, including native-stop evidence for streaming. Prompt-assistant and inference-worker package tests passed.
- An initial combined database suite exhausted a 180-second suite timeout; it is not claimed as fully passing. The actual-process assistant rollout test passed separately on the exact release snapshot (19.5 seconds).
- Production static-route regression verifies the progress module is served with JavaScript content type. This caught a difference between the permissive preview static server and production's explicit asset allowlist.
- A real production test under the previously authorized test account completed with live output, one POST, no page errors, no answer-field focus, 447 input tokens, 101 output tokens and factual speed 204.9 tokens/second. No user prompts or media were used.
- Existing production smoke checks confirmed both Qwen models, primary video settings and prompt-clear control.
- Gateway and owned worker were switched only with no active GPU work. ComfyUI was not restarted. Previous worker binary is retained for rollback; temporary test containers were removed.

## Video Limits

- Output budget: 2400 tokens normally, 4096 with reasoning; this covers the whole response rather than only the final prompt.
- User input and final video prompt are limited to 7000 characters by the Gateway contract.
- The assistant request does not explicitly set `num_ctx`; the model/Ollama configuration determines context capacity.
