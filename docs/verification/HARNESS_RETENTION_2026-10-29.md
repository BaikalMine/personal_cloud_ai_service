# Harness Image Retention, 2026-10-29

Harness image generation stores separate copies in ComfyUI output, the Ultra service and the administrator's Harness workspace. Those copies were outside the main site's retention ownership and had no scheduled cleanup.

An independent, network-isolated, unprivileged maintenance container now checks hourly for completed, settled Harness image jobs at least 72 hours old. It uses the job journal and SHA-256 to identify copies under the job's own `harness-ultra/<UUID>` and `generated/{krea-ultra,moss-image}/<UUID>` directories. It preserves chat/job history, active or unsettled work, unrelated files, modified images, symlinks and hardlinked files. A separate persistent hash ledger supports retries after a partial cleanup. Missing originals without a prior ledger entry are left untouched rather than guessed.

Four synthetic tests cover expiration, in-progress jobs, unrelated files, changed files, hardlinks, symlinks, missing originals, dry-run and partial-cleanup retry. Before deployment, a read-only image dry run identified 95 eligible results and 95 verified copies in each of the three locations. The first production scan removed 95 copies per location with zero reported errors. No protected service or native process was restarted; an active Ultra job was not touched. Production Compose backup: `C:/ai-access-gateway/backups/20261029-harness-retention-r1`.

This policy covers the three known managed generation-copy locations. It does not delete user-exported copies saved elsewhere. Cleanup runs hourly, so expiration can take up to one extra scan interval.
