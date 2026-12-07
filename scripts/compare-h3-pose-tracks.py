"""Compare cached SDPose samples with Maxine BodyPose3DApp JSONL, without a GPU."""

import argparse
import json
import math
from pathlib import Path
from statistics import median


# (SDPose OpenPose index, NVIDIA SOMA-77 index); use anatomical side.
JOINTS = {
    "right_shoulder": (2, 40), "right_elbow": (3, 41), "right_wrist": (4, 42),
    "left_shoulder": (5, 12), "left_elbow": (6, 13), "left_wrist": (7, 14),
    "right_hip": (8, 72), "right_knee": (9, 73), "right_ankle": (10, 74),
    "left_hip": (11, 67), "left_knee": (12, 68), "left_ankle": (13, 69),
}


def records(path):
    result = {}
    with path.open(encoding="utf-8-sig") as source:
        for line in source:
            if not line.strip():
                continue
            row = json.loads(line)
            idx = row["frame_id"]
            if type(idx) is not int or idx < 0 or idx in result:
                raise ValueError("Missing, invalid, or duplicate frame ID")
            result[idx] = row
    if not result:
        raise ValueError("Empty pose track")
    return result


def point(x, y, score, width, height, threshold):
    if not all(map(math.isfinite, (x, y, score))):
        return None
    if score < threshold or not (0 <= x < width and 0 <= y < height):
        return None
    return x / width, y / height


def compare(sdpose, maxine, width, height, sd_threshold, max_threshold, track_id=None):
    if missing := set(sdpose) - set(maxine):
        raise ValueError(f"Maxine has no committed output for SDPose frames: {sorted(missing)}")
    ids = {det["tracking_id"] for row in maxine.values() for det in row["detections"]}
    if track_id is None:
        if len(ids) != 1:
            raise ValueError("Select a single stable Maxine track explicitly with --track-id")
        track_id = ids.pop()
    elif track_id not in ids:
        raise ValueError("Selected Maxine track is not present")
    metrics = {name: {"sdpose": 0, "maxine": 0, "distance": []} for name in JOINTS}
    for idx, sample in sdpose.items():
        people = sample["people"]
        detections = [det for det in maxine[idx]["detections"] if det["tracking_id"] == track_id]
        if len(people) > 1 or len(detections) > 1:
            raise ValueError(f"Ambiguous person at frame {idx}")
        sw, sh = sample["canvas_width"], sample["canvas_height"]
        if min(sw, sh, width, height) <= 0 or abs((sw / sh) / (width / height) - 1) > .01:
            raise ValueError("Pose tracks must use the same orientation and aspect ratio without a crop")
        left = people[0]["pose_keypoints_2d"] if people else [0] * 54
        right = detections[0]["keypoints_2d"] if detections else [[0, 0]] * 77
        scores = detections[0]["keypoints_confidence"] if detections else [0] * 77
        if len(left) != 54 or len(right) != 77 or len(scores) != 77:
            raise ValueError("Expected SDPose OpenPose-18 and Maxine SOMA-77 payloads")
        for name, (a, b) in JOINTS.items():
            p = point(*left[a * 3:a * 3 + 3], sw, sh, sd_threshold)
            q = point(*right[b], scores[b], width, height, max_threshold)
            entry = metrics[name]
            entry["sdpose"] += p is not None
            entry["maxine"] += q is not None
            if p is not None and q is not None:
                entry["distance"].append(100 * math.hypot((p[0] - q[0]) * width / height, p[1] - q[1]))
    joints = {}
    for name, entry in metrics.items():
        distances = entry.pop("distance")
        joints[name] = {**entry, "paired": len(distances), "median_distance_pct_height": (
            round(median(distances), 3) if distances else None
        )}
    return {"frame_ids": sorted(sdpose), "maxine_track_id": track_id,
            "sdpose_threshold": sd_threshold, "maxine_threshold": max_threshold, "joints": joints,
            "note": "Matched 2D anatomy only. Agreement is not accuracy without annotated ground truth."}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sdpose", type=Path, required=True)
    parser.add_argument("--maxine", type=Path, required=True)
    parser.add_argument("--maxine-width", type=int, required=True)
    parser.add_argument("--maxine-height", type=int, required=True)
    parser.add_argument("--track-id", type=int)
    parser.add_argument("--sdpose-threshold", type=float, default=.51)
    parser.add_argument("--maxine-threshold", type=float, required=True)
    args = parser.parse_args()
    if not all(0 < score <= 1 for score in (args.sdpose_threshold, args.maxine_threshold)):
        parser.error("Thresholds must lie in (0, 1]")
    result = compare(records(args.sdpose), records(args.maxine), args.maxine_width, args.maxine_height,
                     args.sdpose_threshold, args.maxine_threshold, args.track_id)
    print(json.dumps(result, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
