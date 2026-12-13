# MiniMax H3 Long Video

Upstream: https://github.com/palealloy2999-prog/ComfyUI-MiniMax-H3-Long-Video

Pinned revision: `59eb3dc6b0d041e0934443279a7094ae6ff77a67` (GPL-3.0, see LICENSE).

Original SHA-256:
- nodes.py: `691b32f6471685e8370a7f53c33059085a1f8a4911d67f97c8684560e8b29683`
- timeline.py: `851ed4162175e888744e9add23cf1cb12c9eb39a36b88c4f29bb9652771ea6f7`

The vendor implementation plans sequential windows, localizes the master
timeline, preserves shared references and transfers video/audio latent context.
It decodes checkpoints one at a time into one H.264/AAC video.

Local vendor changes: cancellation checks between parts and during encoding;
part-number logging; exact visible-tail continuation and optional cinematic
editing. The adapter exposes only the reference sampler as an output
node, restricts execution to a fresh Gateway job directory and 2-20 parts, checks
disk headroom, and removes its own temporary checkpoints on completion or error.
Resume and the upstream experimental latent-upscale nodes are not exposed.

Each delivered part is exactly 360 frames at 24 FPS. Internal context (22 or 39
frames) and temporal-grid padding are additional sampled frames, not duplicated
in the assembled output. This is experimental; identity, motion, audio and
narrative continuity cannot be guaranteed for arbitrary prompts.

Continuation is re-encoded from the last delivered video frames and matching
audio samples, excluding hidden H3 grid padding. This adds a bounded VAE
decode/encode pass between parts. Assembly blends up to six aligned
reconstruction frames only when their pixel difference is small; it never
crossfades different shots. This also aligns a matching old-view lead-in when a
cinematic cut occurs a few frames after the part boundary. The last 20 ms of audio is aligned to the regenerated
guide without shortening the film. These operations do not interpolate motion.

In cinematic mode, the previous visible ending is supplied as an internal video
reference for identity, wardrobe and action state. Only audio is pinned as the
continuation guide, allowing the new planned camera view without fixing the old
composition. The prompt requests an immediate hard cut, but its exact placement
is model-dependent; assembly does not trim action or speech to force a cut.
Cuts are intentional and are not claimed to be invisible or guaranteed to
preserve identity perfectly. Source files and per-part duration remain unchanged.
