# SPDX-License-Identifier: GPL-3.0-only
"""Boundary alignment and short, time-preserving AV reconstruction blends."""

import torch


def visible_tail(images, waveform, segment, count, sample_rate, fps=24):
    end = segment.context_frames + segment.output_frames
    if count > segment.output_frames or end > images.shape[0]:
        raise ValueError("visible continuation window is outside the delivered video")
    sample_end = round(end / fps * sample_rate)
    sample_count = round(count / fps * sample_rate)
    if sample_end > waveform.shape[-1]:
        waveform = torch.nn.functional.pad(waveform, (0, sample_end - waveform.shape[-1]))
    return (images[end - count:end].detach().clone(),
            waveform[..., sample_end - sample_count:sample_end].detach().clone())


def blend_video_tail(previous, guided):
    if previous.shape != guided.shape or previous.shape[0] < 2:
        return previous, False
    guided = guided.to(device=previous.device, dtype=previous.dtype)
    difference = (previous - guided).abs().mean(dim=tuple(range(1, previous.ndim)))
    # Only blend corresponding reconstructions of the same moments, never
    # different camera shots or a large geometry change that would ghost.
    if not torch.isfinite(difference).all() or difference.max().item() > 0.055:
        return previous, False
    weight = torch.linspace(0, 1, previous.shape[0], device=previous.device, dtype=previous.dtype)
    weight = weight.reshape((-1,) + (1,) * (previous.ndim - 1))
    return previous.lerp(guided, weight), True


def blend_audio_tail(previous, guided):
    if previous.shape != guided.shape or previous.shape[-1] < 2:
        return previous
    guided = guided.to(device=previous.device, dtype=previous.dtype)
    weight = torch.linspace(0, 1, previous.shape[-1], device=previous.device, dtype=previous.dtype)
    return previous.lerp(guided, weight)


def cinematic_prompt(prompt, video_number):
    source = "<Video {}>".format(video_number)
    definition = ("{} is the actual ending of the preceding shot. Use it only for "
                  "character identity, wardrobe, prop positions and the current action state; "
                  "its camera composition is NOT the requested new camera view.").format(source)
    prompt = prompt.replace("subject_definitions:", "subject_definitions:\n" + definition, 1)
    prompt = prompt.replace("retention_analysis:", "retention_analysis:\n{}: referenced for continuity of identity and action, not camera framing.".format(source), 1)
    return prompt + ("\n\nEditing contract: this segment begins with an intentional hard cut to "
                     "the newly planned camera angle. The first delivered frame is already in "
                     "that composition, not a morph, orbit or dissolve from the old view. "
                     "Continue the same action from the exact physical state in {} without "
                     "replaying it. Keep the same side of the action axis, screen direction, "
                     "lighting and voices. Previous audio is a continuous lead-in, not a new intro.").format(source)
