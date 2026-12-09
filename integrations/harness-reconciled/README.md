# Reconciled Harness review sources

Normal and Users have separate overlays because their installed modules
differ even at the same path. The memory fixes from PR #1 are carried in both.
Ultra keeps the verified parity check and the public forward fix for a
confirmed output while GPU finalization remains pending; copying the old
running server.py over it regresses that route.

Use `sh scripts/export-harness-reconciled.sh normal /absolute/new-directory`
(or `users`, `ultra`). Each export starts at pinned public PR #2 and applies
only that service's public review overlay and applicable build inputs. The
script does not replace the default Compose sources or access images.
These isolated exports do not contain the exact immutable runtime bases,
private layers, installed package trees or packaged frontend bundles.
Passing their synthetic fixtures does not prove a clean OCI build, nor
authorize deploying them.
