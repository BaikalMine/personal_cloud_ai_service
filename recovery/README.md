# AI Gateway R5 recovery (review only)

This records the production baseline and separate review candidates. The root stays at the public PR #2 revision. Do not deploy from this branch or merge it as a substitute for reconciling the root Go module.

## Gateway

Checkout `0cf2dab53e2b197fab7bd2b03cc7d6697f27dd6d` to verify the reconstructed R5 baseline. With Go 1.26.6 for Linux/amd64, run `sh recovery/rebuild_gateway_r5.sh recovery/gateway-r5 /tmp/r5-binary-check` from that checkout. The SHA-256 must be `199047897ed35144902565294c888e2702d6d64652b6ca2cc58ebb058d85652a`. This is a new record of verified source bytes, not a recovered historical production Git commit.

The next commit clarifies the native video resolution limit and fixes ambiguous mining resumes. Its migration 107 (`ordinary_mining_resume_claim`) follows production R5 schema 106 (`character_dataset_access`). Do not combine it with the development branch's migrations. Separately packaged agent binaries, deployment configuration and production data are not included.

## Harness

The three patches in `recovery/harness/` must be applied to **separate checkouts** of `d264f8950f6640da68fdd940dcb182090ea32d6a`. Normal and Users include the reviewed memory fixes from PR #1. The patches cover the reviewed public modules; they are not full image build contexts.

| Service | Local base image ID (sha256) |
| --- | --- |
| normal | 27f4c764f22aa9d8c3a71633b4bb7cc1232d51e8c20069770a48b241c95e2b7f |
| Users | 757d902c7a8f811a15fcdfe09012478f91ee5cd986cab3bed6c826e79ca7ea58 |
| Ultra | 559e11461c3ebb7054bd666d04201a7fa99f9c4308593069cf8f34b027f7bbda |

These IDs were verified as layer prefixes of the running images. Normal and Users used the pinned 0.2.3-alpha.3 reasoning overlay; the last Ultra layer copied ten Python, test and documentation files. These are local image IDs, not registry pull references or proof of a clean build from public Git.

## Before merging

Verify the three final Harness images in isolation using exact build inputs. Reconcile R5 with the root development tree by feature and migration, without replacing the root wholesale. Run the full Go, PostgreSQL and UI gates on that integrated tree. Do not directly merge both old PRs. Plan future GPU and agent smoke tests, rollback and production deployment separately.
