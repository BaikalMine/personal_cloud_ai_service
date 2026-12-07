# Precise Document Edits

`edit_precise` applies 1-64 literal replacements or explicit line-span rewrites to one existing UTF-8 document
with one guarded atomic publication. Supported documents are `.md`, `.markdown`,
`.txt`, `.rst`, `.org`, and `.tex`. Other file types retain the native edit tools.

## Model Call

Read the relevant current text with the normal read tool first. Submit only the
changed words or short phrases, not their whole paragraph:

```json
{
  "file_path": "draft.md",
  "edits": [
    {"old_text": "quietly", "new_text": "silently", "start_line": 12},
    {"old_text": "blue", "new_text": "green", "start_line": 18, "context_before": "the ", "context_after": " door"}
  ]
}
```

All entries address the ORIGINAL snapshot. They are not applied sequentially
against each other's output. Line bounds are inclusive and one-based.
`start_line` alone selects one line; `end_line` requires `start_line`. Adjacent
context selects the occurrence but is not replaced. Matching is literal, with no
regex, occurrence index, normalization, or replace-all fallback.

`dry_run: true` validates the batch without writing or creating snapshots.
`expected_sha256` may pin the source hash returned by an earlier dry run.

When intentionally rewriting a whole block, read the current range and use
`{"mode":"replace_lines","start_line":78,"end_line":88,"new_text":"New block"}`.
Omit `old_text` and context selectors. Preview the batch with `dry_run: true`,
then pass its `before_sha256` as `expected_sha256` to apply the same edits.
Both line bounds are required. The original terminator of the last selected
line is preserved, as is a leading BOM. A block's internal newlines are taken
from `new_text`; do not append a trailing newline unless you want an extra one.

## Safety And Versions

- Every selector must identify exactly one match. Missing/ambiguous/overlapping
  edits reject the entire batch before publication.
- The model's existing read observation is mandatory. An internal backend read
  does not authorize an unread or externally changed file.
- Raw UTF-8 bytes outside the selected spans are copied exactly. BOM, CRLF/LF
  mixtures, tabs, whitespace, Markdown and final-newline presence are preserved.
- The original version must be privately saved before a write. Archive errors
  block publication. Existing destructive-document checks remain active.
- The candidate is written through the normal filesystem backend with the
  original `replaceIfVersion` guard and effective session sandbox policy.
- The committed bytes are verified against the planned SHA-256. The new version
  is immediately checkpointed. If that later checkpoint fails, the result says
  `applied: true`, `after_version_saved: false` and includes a warning; the
  already-saved original remains recoverable. No blind replay is performed.
- A lost publication acknowledgement is reconciled by content, not automatically
  retried. Unconfirmed outcomes require a fresh read.

`edit_precise_versions` supports `action: list` with `cursor` and `limit`
(default 20, maximum 50). `action: recover` requires an exact version SHA-256 and
creates a NEW restored file; it never overwrites the current document. Both
tools stay inside the calling session's original workspace and profile archive.

Versions use the existing private `DSH_HOME/document-versions` vault. The admin
shares the existing vault instance; ordinary users receive the same per-edit
version protection even when the broader admin document scanner is disabled.
Existing vault limits remain 2000 distinct versions per document and 512 MiB of
compressed archive data per profile.

## Bounds And Verification

Input/output file size is at most 16 MiB; all supplied replacement and selector
strings together are at most 128 KiB. The model receives a compact receipt with
hashes, changed ranges and version status. Stored presentation metadata contains
only the changed fragments, never the untouched full manuscript. Old text
extracted for range diffs is separately capped at 128 KiB per batch.

The byte planner has deterministic and randomized tests. Real SDK tests exercise
ToolRuntime, read observation, stale guards, native atomic writes, concurrent
batches, private snapshot/recovery and per-session sandbox restrictions. The
backend's compare-and-swap/locking guarantees are inherited; this does not claim
cross-process transactional isolation against arbitrary external OS writers.

The policy teaches local models to prefer this tool for small edits. It cannot
force every future LLM decision, and the native edit/write tools remain available
for legitimate broader changes. Reduced argument/output size and fewer tool
round trips are verified with synthetic fixtures; actual model token/s has not
been benchmarked by this change.
