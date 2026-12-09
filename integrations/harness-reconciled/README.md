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

### Optional offline forward-overlay receipt (not a deployment)

`offline_overlay.py` can prepare a **thin OCI delta** in a private, isolated
builder. It needs one pre-approved, **single-manifest linux/amd64 OCI v1**
layout for the **currently recorded runtime image**, not the earlier parent
from the reasoning rollout, a Docker tag, or a manifest-list digest. Config
IDs are pinned separately in the tool. A Docker archive must first be
converted by the isolated builder without rewriting the image config.
Do not export a production image to obtain inputs. If no approved local
base is available, stop at the synthetic tests. Never push the thin delta
or the private config it inherits to a public registry or attach it to a PR.

After exporting the service source as described above, in the isolated
builder, use a **new output directory** (output will contain private image
metadata). For example:

```sh
python3 integrations/harness-reconciled/offline_overlay.py prepare normal /path/to/normal-export /private/base-layout /private/new-delta
python3 integrations/harness-reconciled/offline_overlay.py verify normal /path/to/normal-export /private/base-layout /private/new-delta
```

The layer contains four hash-pinned memory modules for normal/Users, or
one hash-pinned Ultra server module; the variant-specific base provides
everything else. Paths, ownership (1000:1000), file permissions (0644),
timestamps, layer order, input bytes and resulting config/manifest digests
are checked. The verifier rejects unreviewed module hashes or extra image
configuration changes. Historical image reproduction is a different task.
The receipt covers **base metadata and the forward layer only**. Inherited
layers are referenced, not copied or read: this is **not a standalone
loadable image or a verification of private base-layer bytes**. A separately
approved builder must validate its complete base and assemble a complete
image, run container-level tests, then obtain independent deployment approval.
This tool does not contact a daemon, mount volumes, run the image or deploy.

Tests (synthetic metadata, source and payloads; Python 3.11+):

```sh
(cd integrations/harness-reconciled && PYTHONDONTWRITEBYTECODE=1 python3 -m unittest -v test_offline_overlay)
```
