# Assistant History Lineage

Installed at 06:07 MSK on 20 September 2026: `v2026.09.20-history.1`.
Image: `sha256:0a23b0e110ac78be9157ef9d4db5a37ec2341a352cd3f69e24683c90afd31674`.

The reported history card displayed an applied final prompt but empty original
request and assistant response. Read-only diagnosis of linked events 2529/2530
confirmed that the assistant event retains both encrypted texts (136 and 734
characters). Its metadata also retains both. The generation event retains the
applied decision/profile but intentionally omits duplicate assistant text during
execution preparation. No plaintext prompt or response was exported during the
diagnostic check; only field lengths and decision metadata were printed.

The presentation selected generation metadata as primary, then merged only the
model name from the linked assistant event. Because an Assistant view already
existed, its empty text fields stayed empty despite retained source data.

The fix fills missing original/suggestion fields from the linked assistant event,
including its dedicated prompt/response columns when metadata is absent or
incomplete. It preserves the generation's decision, applied state, profile,
reasoning setting, final edited prompt and any already retained text. It changes
read-time presentation only; no database backfill, schema or retention change is
needed. Existing retained history benefits on its next fetch.

Verification: 101 focused top-level Gateway tests, 451 Node tests and the existing
actual-process assistant recovery test pass on the frozen source. New regression
covers both event orders, full/partial/absent assistant metadata, preservation of
existing text and rendering all three stages into the inspector's actual HTML.
Production authenticated visual readback has not been performed.

Only Gateway was recreated. Schema 95 and the executor container remain unchanged;
the miner PID was unchanged across deployment. Both source events remain present.
Post-deployment activity included one active GPU reservation and mining lease;
these were not treated as stale or forcibly cleared.

Artifacts: `artifacts/production-release-20260920-history1/`.
Rollback: after draining current work, use `ai-gateway-ready:20260919-video1`
without restoring a database or restarting ComfyUI/the executor.
