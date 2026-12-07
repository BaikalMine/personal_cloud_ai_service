# Assistant Disconnect Recovery

Status: tested fix deployed with `v2026.09.19-assistant.1` on 19 September.
See `ASSISTANT_PRODUCTION_2026-09-19.md` for deployment and remaining acceptance.

The synchronous assistant path used the browser request context for the model
HTTP call. A disconnected mobile client therefore discarded completion evidence
and retained its GPU/mining leases. The model call now uses a detached context
with the existing policy timeout. GPU lease heartbeat/cancellation behavior is
preserved. This does not classify transport errors or timeouts as completion.

Completion/error audit writes use a separately bounded ten-second detached
context so a disconnected browser does not suppress content history or usage
metrics. No execution timeout was increased and no automatic lease expiry was
introduced.

## Evidence

`TestInferenceMiningCompletionIntegration` passed all ten subtests on a new
network-none PostgreSQL container with simulated model and mining agents:

- Assistant normal completion, upstream 504, and browser cancellation.
- Caption normal completion, upstream 504, and cancellation (unchanged).
- Retry after restart/lost mining reply, final-work-only resume, external Comfy
  work blocking resume, and abandoned pre-dispatch reservation recovery.

The cancellation test holds the model response after cancelling the browser
context, verifies the handler is still waiting and mining has not restarted,
then supplies `done=true`. It verifies the mining lease is removed, exactly one
start occurred, and one completed content event plus one assistant run exist.

Negative control used Go overlay to substitute the actual UI2 production
handler while retaining the new test. The assistant cancellation subtest failed
with HTTP 502, `context canceled`, and retained mining lease, reproducing the
reported defect. Overlay metadata is in
`artifacts/assistant-disconnect-20260919/production-overlay.json`.

The test database was removed. No production workload, mining process, or
ComfyUI process was changed during these tests.

## Remaining Scope

This is not durable browser-result recovery: a closed connection cannot receive
the final HTTP response. The pre-existing durable assistant/inference path still
has been deployed but still needs real authenticated phone/model acceptance.
Process crashes, model transport errors,
and policy timeouts can still leave genuinely unconfirmed executor work and
must not trigger blind lease release. Cancellation during resource preparation
and a real HTTP socket-disconnect acceptance test remain to be covered before
claiming complete mobile lifecycle coverage. F04/F06 and the overall plan stay
open. This backend change was excluded from UI2, then included in the assistant
server release.
