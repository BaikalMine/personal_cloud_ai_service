# BFS video and pose comparison

## Preflight only

From the Gateway repository, run `scripts/verify-h3-motion-candidate.ps1 -BFS -BFSPoseComparison -Port 18091`.
This uses an isolated Gateway and database, with the released binary and the installed video LoRAs. It does not submit generation jobs, take a GPU reservation, or modify the production container or models.

The primary fixture is the complete 264-frame, 11-second clip on the approved 24 FPS timeline. Its byte hash and the matching appearance photo are checked before upload. The test uses two independent modes, not both control systems stacked together:

| Case | Motion source | Appearance |
| --- | --- | --- |
| BFS Motion Transfer | SAM3-isolated guide via Add Guide; no ControlNet | Park photo |
| H3 Pose | The SDPose render drives Fun ControlNet; no raw video in the reference conditioning | Same park photo |

Both use the same submitted prompt and seed, Ref2VA model family, 704 x 1280, 25 steps, and 24 FPS without upscale or interpolation. The workflows may prepend their own task instructions. The runtime check compares the diffusion checkpoint, seed, step count, and canvas, and records the scheduler for each workflow.

## First-frame variant

The full-clip preflight extracts frame 0 of the complete reference. In a trimmed run use the trim start instead. MiniMax H3 Image Edit edits the photo as Picture 1 so its background and lighting are the base. The video frame is Picture 2, used only for the opening pose. It uses a native canvas near 4 MP based on either input's display aspect, accounting for dimension multiples of 32. The receipt lists the requested source dimensions, native canvas, and aspect rounding error.

The Pose path can ingest the generated image as a separate second image with `aihub_motion_anchor=true`. The prepared 0:00 wiring probe uses the extracted frame as a placeholder; it does not render or score an anchor. After approval, add `-RunFirstFrameComparison` to the `-BFSPoseComparison` command to render both image aspects followed by a Pose render pinned to the video-aspect result. This checks the generated PNG bytes after upload and checks that the completed graph used them at frame 0. Compare against the unanchored Pose case and inspect whether the opening pose is held without a jump in the next frames. A photo-aspect anchor used in a video-aspect clip would be reframed by the guide loader.

## Run only after GPU approval

Add `-RunPoseComparison` to the preflight command for the two video renders and the actual SDPose guide. This acquires the existing exclusive Gateway GPU reservation and restores the managed miner. No Image render runs as part of that comparison. The guide preview is exported from the exact ControlNet input branch of the completed job. The output folder includes `comparison.json`; pass it to `scripts/compare-bfs-h3-video-qa.ps1 -Manifest ... -Output ... -MatchPlayback` for synchronized playback.

Check hands, knees, the timing and distance of the approach, and the final hand-to-face gesture against the original and the guide. Keep the known BFS result as a reference. Judge park/wardrobe stability separately from timing.

## Optional fragmentation

The released BFS modes are single-pass. The existing "Generate in fragments" switch belongs to the separate, non-BFS photo-motion workflow. Do not use it to run a BFS job; enabling both is intentionally rejected.

Run `scripts/verify-h3-motion-candidate.ps1 -BFS -BFSFragmentComparison -Port 18091` to prepare a separate, GPU-free test. On the 11-second reference, the source windows are [0, 124), [102, 226), and [204, 264) on the 24 FPS timeline. The preflight verifies each window against the decoded source pixels and the live Gateway schema. Every case targets the same 704 x 1280 canvas, the same seed and photo, and 25 steps. The fragment prompt must describe only motion within its window. Only the tail asks for the final approach.

After approval add `-RunFragmentComparison` to render the three inputs. The QA runner releases the GPU and restores the miner before doing the CPU stitch. The hard-join and six-frame blend variants each assemble to exactly 264 frames, with no duplicated timeline. Compare them against the separate one-pass BFS result; inspect pose, outfit and color around frames 124 and 226 before applying any interpolation or upscale. If the overlap shows a double silhouette or a backward step, compare that join without a crossfade before adjusting it.
