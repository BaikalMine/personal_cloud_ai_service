import math

import numpy as np
import torch
import torch.nn.functional as F


WHOLEBODY_ORDER = np.r_[0:91, 112:133, 91:112]


def wholebody_frames(estimator, image, bboxes):
    if image.ndim != 4 or image.shape[-1] < 3 or len(image) != len(bboxes) or not 1 <= len(image) <= 360:
        raise ValueError("RTMW requires one box list per frame (up to 360 frames)")
    _, height, width, _ = image.shape
    points, scores = [], []
    for frame, boxes in zip(image.detach().cpu(), bboxes, strict=True):
        detection = []
        if boxes:
            box = boxes[0]
            x, y, w, h = (float(box[key]) for key in ("x", "y", "width", "height"))
            if all(math.isfinite(v) for v in (x, y, w, h)):
                left, top = max(0, x), max(0, y)
                right, bottom = min(width, x + w), min(height, y + h)
                if right - left >= 2 and bottom - top >= 2:
                    detection = [[left, top, right, bottom]]
        if not detection:
            points.append(np.empty((0, 133, 2), dtype=np.float32))
            scores.append(np.empty((0, 133), dtype=np.float32))
            continue
        frame = np.ascontiguousarray(np.rint(frame.numpy()[..., 2::-1].clip(0, 1) * 255).astype(np.uint8))
        xy, confidence = estimator(frame, detection)
        if xy.shape != (1, 133, 2) or confidence.shape != (1, 133) or not (np.isfinite(xy).all() and np.isfinite(confidence).all()):
            raise ValueError("RTMW returned invalid COCO WholeBody points")
        points.append(xy[:, WHOLEBODY_ORDER, :])
        scores.append(confidence[:, WHOLEBODY_ORDER])
    if not any(len(frame) for frame in points):
        raise ValueError("RTMW found no valid tracked performer")
    return points, scores, height, width


def aligned_person_mask(images, person_mask):
    if images.ndim != 4 or person_mask.ndim != 3 or len(images) != len(person_mask) or not len(images):
        raise ValueError("Video and person mask must share the complete frame sequence")
    mask = person_mask.to(device=images.device, dtype=torch.float32)
    if not torch.isfinite(mask).all() or not (mask > 0.5).any():
        raise ValueError("The tracked person mask is missing or invalid")
    if mask.shape[-2:] != images.shape[1:3]:
        mask = F.interpolate(mask.unsqueeze(1), size=images.shape[1:3], mode="bilinear", align_corners=False).squeeze(1)
    return mask.clamp(0, 1).to(images.dtype).unsqueeze(-1)


def masked_depth(depth, person_mask):
    return depth * aligned_person_mask(depth, person_mask)


def split_reference(images, person_mask):
    matte = aligned_person_mask(images, person_mask)
    return torch.lerp(images, 1 - images, matte), torch.lerp(images, matte.expand_as(images), matte)


def replace_qwen_video(items, qwen_video, resize):
    if sum(item.get("type") == "video" for item in items) != 1:
        raise ValueError("Split appearance conditioning requires exactly one H3 video reference")
    result = []
    for item in items:
        if item.get("type") != "video":
            result.append(item)
            continue
        times = item["timestamps"]
        indices = [round(t * 24) for t in times]
        if not indices or min(indices) < 0 or max(indices) >= len(qwen_video) or len(indices) != len(item["data"]):
            raise ValueError("Qwen and VAE reference timelines do not match")
        samples = qwen_video.index_select(0, torch.tensor(indices, device=qwen_video.device))
        result.append({**item, "data": resize(samples, item["data"].shape[1:3])})
    return result
