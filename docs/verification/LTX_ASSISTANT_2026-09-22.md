# LTX prompt assistant candidate

Status: workspace only, not deployed. The frozen carousel release is unchanged.

## Root cause

The assistant already received aihub_audio_prompt, but the H3 instruction explicitly prohibited rewriting it. The response contract, durable completion payload and Apply callback only handled the visual prompt.

## Changes

- AIHUB LTX requests require a separate audio_prompt response (maximum 4000 characters).
- Preserve quoted dialogue in its original language; keep delivery and ambience outside speech. Do not invent dialogue or claim to hear reference audio.
- Preserve the LTX response requirement in persisted PreparedEnhancement metadata.
- Validate both output fields with generation safety checks.
- Include the soundtrack in encrypted durable results and audit metadata.
- Display a separate read-only LTX proposal and apply it only after explicit confirmation. The studio sound field remains editable.
- Persist the proposal in local/server drafts. Updating the audio field during Apply updates the session context instead of invalidating the accepted result.
- Native audio and carousel modes do not receive this contract or apply soundtrack suggestions.

## Verification

- go test -buildvcs=false ./internal/promptassistant ./internal/gateway: passed.
- generation_assistant_session.test.cjs and assistant_jobs.test.cjs: 56 passed.
- assistant-ltx.spec.cjs: mobile-390 and desktop-1440 passed. Screenshots visually inspected.
- Browser tests use a synthetic completed durable response, not a live LLM.
- No GPU generation or acoustic-quality evaluation performed. Prompt instructions reduce ambiguity but do not guarantee the speech model will never read sound directions aloud.

Preview: http://127.0.0.1:18131/preview/generate
Screenshots: artifacts/ltx-assistant-ui/test-results.
