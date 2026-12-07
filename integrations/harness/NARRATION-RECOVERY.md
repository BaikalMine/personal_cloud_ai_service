# Narrated Edits Without Native Calls

Some local-model responses promise a concrete file edit, finish normally and
contain no structured tool call. The native loop correctly treats such text as
a completed response; it is not evidence that the edit happened. This guard
provides one model-facing execution check for a deliberately narrow subset.

Staging update `empty-completion-r5` also handles a distinct structural case:
a normal stop whose entire assistant content is reasoning, optionally with blank
text, and no native call or other output. It never reads reasoning text. This
branch does not require a file-edit keyword: a plan/question can also need its
missing user-facing answer. Its neutral reminder is not edit authorization.

## Boundaries

- Local `ollama-local` root agents only. Delegated children and other providers
  do not acquire this behavior. Changing providers clears transient authority.
- The request must be an admitted human `source.kind=user` message. The narrated
  edit classifier additionally requires explicit file-mutation language.
  Queued/rejected input, goals and internal messages cannot grant or refresh
  authority. Each newly admitted human request gets at most one shared check.
  Standalone stop/pause commands also veto recovery when admitted in a batch.
- Detection requires bounded, unambiguous RU/EN mutation requests plus targeted
  future-edit prose. Plans-only, examples, quotations, uncertainty, completion
  reports and printed code are excluded. Each classifier input is limited to
  16 KiB UTF-8. False negatives are intentional; this is not a general detector
  of unfinished work or an authorization parser.
- The assistant must have a normal `stop`, no native tool-call block, matching
  live turn/step and a non-aborted signal. Length/error/abort outcomes are not
  recovered here. Existing token-limit continuation remains independent.
- Session publication is read-only. Injection occurs on the matching committed
  assistant-stream end, after append returns and before the loop can release its
  turn lease. There is no direct execution, command parsing, new tool or GPU API.
- The reminder is bound to the request ID, turn and AbortSignal. At consumption,
  new human input in either inbox, a paused/completed/blocked goal, a changed
  provider or stale identity suppresses it. Idle/disposal cleanup removes an
  unconsumed reminder, including after rejected-input restoration.
- If the admitted check again receives a reasoning-only normal stop, a scoped
  stream guard reports `empty_assistant_completion` as a normal durable error,
  not task success. It does not retry again. Visible answers, native calls,
  compaction, changed/ambiguous ownership, aborts, late human input and stopped
  goals are excluded. Child lifecycle events cannot clear the parent's state.

The constant reminder copies no user content, filenames or assistant prose. It
requires rechecking actual state and still-needed authorized changes using native
tools. Existing sandbox, approvals, native observation, CAS and private document
version rules remain in force. The guard never marks a task successful.

## Verification

`narrated-edit.test.mjs` covers the pure classifier. `narration-recovery.test.mjs`
covers lifecycle and admission guards with synthetic hooks.
`narration-recovery-sdk-022.test.mjs` uses the real SDK AgentLoop, synthetic model
adapter, native read/precise-edit/version tools and temporary files. It checks
successful edits and snapshots, one-turn lease retention, bounded repetition,
queued correction precedence, reject/cancel cleanup and child-agent exclusion.
It also verifies the failed-unread-edit/read/reasoning-only/resume sequence,
exactly one successful versioned write, an explanation with no tool actions,
and a repeated empty response becoming a durable attempt/turn error. Error
settlement is checked against the existing turn/end lease-release fallback.
No model inference, network, production volume or real conversation is needed.

This does not prove that a particular private response lost its reasoning
channel. Reasoning is never reclassified as an answer or executed as a tool;
normal reasoning followed by text/calls is unchanged. Live-model effectiveness requires a separately
authorized synthetic inference run; tests here prove control flow, not model
compliance. Deployment requires an explicit user command.
