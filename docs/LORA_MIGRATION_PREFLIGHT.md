# LoRA/GPU schema preflight

Migration 106 is the registered `character_dataset_access` migration. Its SQL, name and checksum are immutable once deployed. `lora_auto_verification_inference` is an unnumbered draft and is not in the startup catalog; other staged migrations are not approved merely because their definitions exist.

1. Compare names, versions and checksums read-only against the actual deployed history. Record the deployed image and matching source revision without exporting account or media data.
2. Restore a sanctioned backup to an isolated database. Assign numbers to new migrations only after reviewing the deployed tail and the dependency order of the drafts. Do not edit an applied row or blindly register staged experimental fences.
3. Verify both a new database and an upgrade from deployed history. Include duplicate execution, cancelled verification, unconfirmed dispatch, and restarting an executor while a prior GPU command could still complete. Unknown GPU ownership is not proof of quiescence. Leave GPU rollout disabled until verified on a controlled fixture and explicitly approved.
4. Check downgrade behavior: an older binary can reject a newer schema. Verify a rollback copy, keeping all user data and critical keys private. Document a forward repair or a separately approved restore; don't promise automatic image-only rollback across migrations.

This change does not install a migration, change flags, or authorize deployment.
