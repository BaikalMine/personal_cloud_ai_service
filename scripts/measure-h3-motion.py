"""Measure local clip motion without outputting frames, poses, or identities."""

import argparse
import json
from pathlib import Path

import av
import cv2
import mediapipe as mp
import numpy as np


SEGMENTS = {
    "arms": ((11, 13), (13, 15), (12, 14), (14, 16)),
    "legs": ((23, 25), (25, 27), (24, 26), (26, 28)),
    "torso": ((11, 23), (12, 24), (11, 12), (23, 24)),
    "feet": ((27, 29), (29, 31), (28, 30), (30, 32)),
}
EDGES = tuple(edge for group in SEGMENTS.values() for edge in group)
BODY_SEGMENTS = len(EDGES) - len(SEGMENTS["feet"])
POSITION_JOINTS = (11, 12, 13, 14, 15, 16, 23, 24, 25, 26, 27, 28)


def angles(landmarks, width, height):
    result = np.full(len(EDGES), np.nan)
    for i, (a, b) in enumerate(EDGES):
        p, q = landmarks[a], landmarks[b]
        if any(
            point.visibility < 0.55
            or point.presence < 0.55
            or not (0 <= point.x <= 1 and 0 <= point.y <= 1)
            for point in (p, q)
        ):
            continue
        dx, dy = (q.x - p.x) * width, (q.y - p.y) * height
        if np.hypot(dx, dy) >= 2:
            result[i] = np.arctan2(dy, dx)
    return result


def extract(filename, model, seconds, rate, positions=None):
    options = mp.tasks.vision.PoseLandmarkerOptions(
        base_options=mp.tasks.BaseOptions(
            model_asset_path=str(model), delegate=mp.tasks.BaseOptions.Delegate.CPU,
        ),
        running_mode=mp.tasks.vision.RunningMode.VIDEO,
        num_poses=1,
    )
    series = np.full((round(seconds * rate), len(EDGES)), np.nan)
    scenes = [None] * len(series)
    detected = 0
    index = 0
    initial_time = None
    last_timestamp = -1
    with av.open(str(filename)) as media, mp.tasks.vision.PoseLandmarker.create_from_options(options) as tracker:
        stream = media.streams.video[0]
        for frame in media.decode(stream):
            if frame.time is None:
                continue
            if initial_time is None:
                initial_time = frame.time
            offset = frame.time - initial_time
            if index >= len(series) or offset > seconds:
                break
            if offset + 1e-6 < index / rate:
                continue
            # Leave skipped bins missing; a frozen/repeated guess is not evidence.
            index = max(index, int((offset - 1e-6) * rate))
            if index >= len(series):
                break
            stamp = max(last_timestamp + 1, round(offset * 1000))
            last_timestamp = stamp
            # PyAV can leave padding at the end of each RGB row.
            rgb = np.ascontiguousarray(frame.to_ndarray(format="rgb24"))
            if index % max(1, rate // 4) == 0:
                thumb = cv2.resize(rgb, (90, 160), interpolation=cv2.INTER_AREA)
                scenes[index] = cv2.cvtColor(thumb, cv2.COLOR_RGB2GRAY).astype(np.float32) / 255
            output = tracker.detect_for_video(
                mp.Image(image_format=mp.ImageFormat.SRGB, data=rgb), stamp,
            )
            if output.pose_landmarks:
                detected += 1
                landmarks = output.pose_landmarks[0]
                series[index] = angles(landmarks, frame.width, frame.height)
                if positions is not None:
                    for joint, landmark_id in enumerate(POSITION_JOINTS):
                        point = landmarks[landmark_id]
                        if point.visibility >= .55 and point.presence >= .55 and 0 <= point.x <= 1 and 0 <= point.y <= 1:
                            positions[index, joint] = (point.x, point.y)
            index += 1
        return series, scenes, {
            "width": stream.width,
            "height": stream.height,
            "fps": str(stream.average_rate),
            "frames_with_pose": detected,
            "requested_samples": len(series),
        }


def position_report(source, candidate, rate, aspect):
    """Measure joint displacement at the same timestamp, in frame diagonals."""
    delta = (source - candidate) * np.array((aspect, 1.0))
    errors = np.linalg.norm(delta, axis=2) / np.hypot(aspect, 1.0)
    result = {}
    opening = min(len(errors), round(1.3 * rate))
    for label, interval in (("total", slice(None)), ("opening", slice(0, opening)), ("after_opening", slice(opening, None))):
        values = errors[interval]
        visible = values[np.isfinite(values)]
        row = {"matched_joints": int(visible.size), "possible_joints": int(values.size)}
        if visible.size:
            row.update(median_pct_of_diagonal=round(float(np.median(visible) * 100), 2),
                       p90_pct_of_diagonal=round(float(np.quantile(visible, .90) * 100), 2),
                       within_5_pct=int(np.count_nonzero(visible <= .05)))
        result[label] = row
    return result


def continuity_report(filename, boundaries, blend_frames):
    """Compare each planned join to nearby changes without confusing an ordinary pose with a cut."""
    luma_delta, brightness_delta = [0.0], [0.0]
    previous = None
    with av.open(str(filename)) as media:
        stream = media.streams.video[0]
        for frame in media.decode(stream):
            gray = cv2.resize(frame.to_ndarray(format="gray"), (160, 288), interpolation=cv2.INTER_AREA)
            gray = gray.astype(np.float32)
            if previous is not None:
                delta = gray - previous
                luma_delta.append(float(np.mean(np.abs(delta))))
                brightness_delta.append(float(np.mean(delta)))
            previous = gray
        fps = float(stream.average_rate)
    report = []
    for boundary in boundaries:
        if not 18 <= boundary < len(luma_delta) - 12:
            raise ValueError(f"Boundary has too few surrounding frames: {boundary}")
        first = boundary - blend_frames
        core = luma_delta[first:boundary + 1]
        surroundings = luma_delta[boundary - 18:first] + luma_delta[boundary + 1:boundary + 13]
        local = float(np.median(surroundings))
        report.append({
            "frame": boundary, "seconds": round(boundary / fps, 4),
            "boundary_delta": round(luma_delta[boundary], 2),
            "peak_in_transition": round(max(core), 2),
            "neighbor_median": round(local, 2),
            "peak_ratio": round(max(core) / local, 2) if local > 0 else None,
            "brightness_at_boundary": round(brightness_delta[boundary], 2),
        })
    return report


def wrapped_distance(a, b):
    return np.abs(np.angle(np.exp(1j * (a - b))))


def scene_similarity(source, candidate, rate):
    def ssim(a, b):
        def blur(value):
            return cv2.GaussianBlur(value, (7, 7), 1.5)

        x, y = blur(a), blur(b)
        vx, vy, cov = blur(a * a) - x * x, blur(b * b) - y * y, blur(a * b) - x * y
        c1, c2 = 0.01 ** 2, 0.03 ** 2
        return float(np.mean((2 * x * y + c1) * (2 * cov + c2) / ((x * x + y * y + c1) * (vx + vy + c2))))

    paired, shifted = [], []
    for i in range(round(0.75 * rate), len(source) - rate):
        a, b, c = source[i], candidate[i], candidate[i + rate]
        if a is not None and b is not None and c is not None:
            paired.append(ssim(a, b))
            shifted.append(ssim(a, c))
    return {
        "matched_samples": len(paired),
        "median_ssim_same_time": round(float(np.median(paired)), 3) if len(paired) >= 6 else None,
        "median_ssim_plus_1s_control": round(float(np.median(shifted)), 3) if len(shifted) >= 6 else None,
    }


def timing(source_change, candidate_change, rate, min_segments):
    src_speed = np.abs(source_change)
    dst_speed = np.abs(candidate_change)

    def motion_correlation(lag):
        start_a, start_b = max(-lag, 0), max(lag, 0)
        size = len(src_speed) - abs(lag)
        a, b = src_speed[start_a:start_a + size], dst_speed[start_b:start_b + size]
        reliable = np.isfinite(a) & np.isfinite(b)
        common = np.count_nonzero(reliable, axis=1)
        keep = common >= min_segments
        if np.count_nonzero(keep) < max(12, (len(source_change) + 1) // 3):
            return None
        avg = lambda values: np.sum(np.where(reliable, values, 0), axis=1)[keep] / common[keep]
        x, y = avg(a), avg(b)
        if min(np.std(x), np.std(y)) < 1e-3:
            return None
        return float(np.corrcoef(x, y)[0, 1])

    at_time = motion_correlation(0)
    lags = [(score, lag) for lag in range(-rate // 2, rate // 2 + 1) if (score := motion_correlation(lag)) is not None]
    best = max(lags, key=lambda item: (item[0], -abs(item[1]))) if lags else None
    return {
        "speed_correlation_same_time": round(at_time, 3) if at_time is not None else None,
        "best_speed_offset_ms": round(1000 * best[1] / rate) if best and best[0] >= 0.45 else None,
    }


def active_direction(source_change, candidate_change, rate):
    # Express the activity floor as angular speed rather than an angle per sample.
    floor = np.deg2rad(60 / rate)
    source_active = np.isfinite(source_change) & (np.abs(source_change) >= floor)
    both_active = source_active & np.isfinite(candidate_change) & (np.abs(candidate_change) >= floor)
    reference_count = int(np.count_nonzero(source_active))
    matched_count = int(np.count_nonzero(both_active))
    same_direction = np.sign(source_change[both_active]) == np.sign(candidate_change[both_active])
    return {
        "source_active_segments": reference_count,
        "active_motion_coverage_pct": round(100 * matched_count / reference_count, 1) if reference_count >= 12 else None,
        "direction_agreement_pct": round(100 * float(np.mean(same_direction)), 1)
        if matched_count >= 12 and matched_count * 2 >= reference_count else None,
    }


def summarize_angles(matched):
    valid = np.isfinite(matched)
    count = int(np.count_nonzero(valid))
    coverage = count / matched.size
    return {
        "matched_segments_pct": round(100 * coverage, 1),
        "median_angle_error_deg": round(float(np.rad2deg(np.median(matched[valid]))), 1)
        if count >= 12 and coverage >= 0.5 else None,
    }


def timeline(source, candidate, rate, window_seconds):
    delta = wrapped_distance(source, candidate)
    width = rate * window_seconds
    windows = []
    regions = [("arms", slice(0, len(SEGMENTS["arms"]))),
               ("legs", slice(len(SEGMENTS["arms"]), len(SEGMENTS["arms"]) + len(SEGMENTS["legs"])))]
    for start in range(0, len(delta), width):
        end = min(start + width, len(delta))
        windows.append({"from_s": start / rate, "to_s": end / rate,
                        **{name: summarize_angles(delta[start:end, edges]) for name, edges in regions}})
    return windows


def compare(source, candidate, rate):
    delta = wrapped_distance(source, candidate)
    source_change = np.angle(np.exp(1j * np.diff(source, axis=0)))
    candidate_change = np.angle(np.exp(1j * np.diff(candidate, axis=0)))
    result = {}
    by_region = {}
    start = 0
    for name, segments in SEGMENTS.items():
        end = start + len(segments)
        result[name] = summarize_angles(delta[:, start:end])
        if name != "feet":
            x, y = source_change[:, start:end], candidate_change[:, start:end]
            by_region[name] = {**timing(x, y, rate, min_segments=2), **active_direction(x, y, rate)}
        start = end
    result.update(timing(source_change[:, :BODY_SEGMENTS], candidate_change[:, :BODY_SEGMENTS], rate, min_segments=4))
    result["timing_by_region"] = by_region
    return result


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--model", required=True, type=Path)
    cli.add_argument("--manifest", required=True, type=Path)
    cli.add_argument("--output", required=True, type=Path)
    cli.add_argument("--seconds", type=float, default=5)
    cli.add_argument("--window-seconds", type=int, choices=(1, 2, 3, 4, 5),
                     help="Include fixed-time pose error and coverage for locating visible mismatches")
    cli.add_argument("--positions", action="store_true", help="Also compare same-timestamp landmark positions in the frame")
    cli.add_argument("--continuity", action="store_true", help="Measure manifest boundary_frames on the source and each candidate")
    args = cli.parse_args()
    manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
    if not 0 < args.seconds <= 30:
        cli.error("--seconds must be greater than 0 and at most 30")
    rate, seconds = 12, args.seconds
    def positions():
        return np.full((round(seconds * rate), len(POSITION_JOINTS), 2), np.nan) if args.positions else None

    source_positions = positions()
    source, source_scenes, properties = extract(manifest["source"], args.model, seconds, rate, source_positions)
    source_aspect = properties["width"] / properties["height"]
    report = {"sample_rate": rate, "tested_seconds": seconds, "source": properties, "cases": {}}
    report["source"]["scene_similarity_control"] = scene_similarity(source_scenes, source_scenes, rate)
    if args.continuity:
        boundaries, blends = manifest["boundary_frames"], manifest["blend_frames"]
        if not 0 <= blends <= 12 or not boundaries or any(type(i) is not int for i in boundaries):
            cli.error("invalid continuity window")
        report["source"]["continuity"] = continuity_report(manifest["source"], boundaries, blends)
    for label, filename in manifest["cases"].items():
        candidate_positions = positions()
        candidate, scenes, properties = extract(filename, args.model, seconds, rate, candidate_positions)
        report["cases"][label] = {**properties, **compare(source, candidate, rate),
                                  "scene_similarity": scene_similarity(source_scenes, scenes, rate)}
        if args.positions:
            report["cases"][label]["same_timestamp_positions"] = position_report(source_positions, candidate_positions, rate, source_aspect)
        if args.window_seconds:
            report["cases"][label]["timeline"] = timeline(source, candidate, rate, args.window_seconds)
        if args.continuity:
            report["cases"][label]["continuity"] = continuity_report(filename, boundaries, blends)
    args.output.write_text(json.dumps(report, indent=2, allow_nan=False), encoding="utf-8")
    print(json.dumps(report, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
