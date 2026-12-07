"""Build a private, frame-aligned H3 Sage/Turbo benchmark report."""

import hashlib
import importlib.util
from itertools import chain
import json
from pathlib import Path
import sys

import av
import cv2
import numpy as np


ROOT = Path(__file__).resolve().parent
MODELS = ROOT.parent / "artifacts/qa/private-backup/h3-motion-benchmark-20261124"
FPS = 24
PANEL = (352, 640)
BAR = 40


def read(path):
    return json.loads(path.read_text(encoding="utf-8"))


def hash_file(path):
    with Path(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def reference_frames(path, count):
    # Match the CFR sampling used by the VHS_LoadVideo node in the saved graph.
    cap = cv2.VideoCapture(str(path))
    try:
        if not cap.isOpened() or not cap.grab():
            raise ValueError("Cannot decode the selected input")
        native_rate = cap.get(cv2.CAP_PROP_FPS)
        if not native_rate > 0:
            raise ValueError("Unknown reference FPS")
        period, due = 1 / FPS, 1 / FPS
        last = None
        for index in range(count):
            while due < period:
                if not cap.grab():
                    if last is None or count - index > 2:
                        raise ValueError("Reference ended before the expected sample")
                    # The H3 reference node repeats the last image for alignment.
                    for _ in range(index, count):
                        yield last
                    return
                due += 1 / native_rate
            due -= period
            ok, frame = cap.retrieve()
            if not ok:
                raise ValueError("Reference frame could not be read")
            last = frame
            yield frame
    finally:
        cap.release()


def write_frames(path, frames, size, codec, pixel_format):
    with av.open(str(path), "w") as output:
        video = output.add_stream(codec, rate=FPS)
        video.width, video.height = size
        video.pix_fmt = pixel_format
        if codec == "libx264":
            video.options = {"crf": "18", "preset": "fast"}
        for frame in frames:
            for pkt in video.encode(av.VideoFrame.from_ndarray(frame, format="bgr24")):
                output.mux(pkt)
        for pkt in video.encode():
            output.mux(pkt)


def checked_frames(path, count, size=None):
    with av.open(str(path)) as source:
        stream = source.streams.video[0]
        if stream.average_rate != FPS or (size and (stream.width, stream.height) != size):
            raise ValueError("Unexpected output dimensions or frame rate")
        index = 0
        origin = None
        for frame in source.decode(stream):
            stamp = frame.pts * frame.time_base
            if origin is None:
                origin = stamp
            if abs(float(stamp - origin) - index / FPS) > .001:
                raise ValueError("Output is not on the common timeline")
            yield frame.to_ndarray(format="bgr24")
            index += 1
        if index != count:
            raise ValueError("Unexpected decoded frame count")


def panel(frame, caption):
    width, height = PANEL
    ratio = min(width / frame.shape[1], height / frame.shape[0])
    w, h = round(frame.shape[1] * ratio), round(frame.shape[0] * ratio)
    pad_x, pad_y = (width - w) // 2, (height - h) // 2
    out = np.full((height + BAR, width, 3), 19, dtype=np.uint8)
    out[BAR + pad_y : BAR + pad_y + h, pad_x : pad_x + w] = cv2.resize(frame, (w, h), interpolation=cv2.INTER_AREA)
    cv2.putText(out, caption, (12, 26), cv2.FONT_HERSHEY_SIMPLEX, .57, (245, 245, 245), 1, cv2.LINE_AA)
    return out


def compare_frames(reference, clips, captions, count, size):
    rows = zip(checked_frames(reference, count), *(checked_frames(path, count, size) for path in clips), strict=True)
    for index, (src, *candidates) in enumerate(rows):
        yield np.hstack((panel(src, f"REFERENCE  {index / FPS:.2f} s"),
                         *(panel(frame, caption) for frame, caption in zip(candidates, captions, strict=True))))


def frame_changes(path, count):
    last = None
    changes = [0.0]
    for frame in checked_frames(path, count):
        gray = cv2.cvtColor(cv2.resize(frame, (88, 160), interpolation=cv2.INTER_AREA), cv2.COLOR_BGR2GRAY)
        gray = gray.astype(np.float32)
        if last is not None:
            changes.append(float(np.abs(gray - last).mean()))
        last = gray
    return np.asarray(changes)


def guide_stats(path, expected_count):
    count = 0
    empty = 0
    digest = hashlib.sha256()
    with av.open(str(path)) as source:
        stream = source.streams.video[0]
        if stream.average_rate != FPS:
            raise ValueError("Unexpected pose guide frame rate")
        for frame in source.decode(stream):
            count += 1
            pixels = frame.to_ndarray(format="bgr24")
            digest.update(np.ascontiguousarray(pixels))
            empty += np.count_nonzero(pixels.max(axis=2) > 32) < 16
    if not expected_count - 2 <= count <= expected_count:
        raise ValueError("Unexpected pose guide frame count")
    return {"frames": count, "empty_frames": int(empty), "fps": FPS, "pixel_sha256": digest.hexdigest()}


def main(work, prepare_only=False, motion_followup=False, with_depth=False, strength_check=False):
    cv2.setNumThreads(1)
    cv2.ocl.setUseOpenCL(False)
    meta, graph = read(work / "source.json"), read(work / "graph.json")
    reference = Path(meta["sources"]["video"]["path"])
    if hash_file(reference) != meta["sources"]["video"]["sha256"]:
        raise ValueError("Video reference changed")
    video_node = graph["20"]["inputs"]
    count = video_node["frame_load_cap"]
    if not (video_node["force_rate"] == FPS and video_node["skip_first_frames"] == 0
            and video_node["select_every_nth"] == 1 and count == graph["17"]["inputs"]["length"]):
        raise ValueError("Unsupported resampling or trim settings")
    aligned = work / "reference-aligned.nut"
    if not aligned.exists():
        frames = reference_frames(reference, count)
        first = next(frames)
        partial = work / "reference-aligning.nut"
        try:
            write_frames(partial, chain((first,), frames), (first.shape[1], first.shape[0]), "ffv1", "bgr0")
            partial.replace(aligned)
        finally:
            partial.unlink(missing_ok=True)
    model = MODELS / "pose_landmarker_full_v1.task"
    spec = importlib.util.spec_from_file_location("measure_h3_motion", ROOT / "measure-h3-motion.py")
    motion = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(motion)
    source, _, source_props = motion.extract(aligned, model, count / FPS, FPS // 2)
    if prepare_only:
        print(json.dumps({"frames": count, "fps": FPS, **source_props}, ensure_ascii=False))
        return

    clip_names = ("rgb-clean", "pose-clean") if motion_followup else ("sage", "turbo")
    captions = ("RGB  /  CLEAN PROMPT", "SDPOSE + CONTROLNET") if motion_followup else ("SAGE  /  25 STEPS", "TURBO CKPT850  /  4 STEPS")
    if with_depth:
        clip_names += ("depth-clean",)
        captions += ("DEPTH + CONTROLNET",)
    if strength_check:
        clip_names = ("depth-clean", "depth-strong")
        captions = ("DEPTH  /  STRENGTH 1.0", "DEPTH  /  STRENGTH 1.5")
    clips = {name: work / f"{name}.mp4" for name in clip_names}
    receipts = {name: read(work / f"{name}.result.json") for name in clips}
    for name, receipt in receipts.items():
        if (not receipt["mining_resumed"] or receipt["source_job"] != meta["job_id"]
                or receipt["video_sha256"] != hash_file(clips[name])):
            raise ValueError("Unverified render")
    shared_fields = ("seed", "prompt_sha256", "image_sha256", "reference_sha256")
    if motion_followup:
        shared_fields += ("steps", "lora_sha256")
    for field in shared_fields:
        if len({receipt[field] for receipt in receipts.values()}) != 1:
            raise ValueError(f"Non-matching benchmark input: {field}")
    report = {"source": source_props, "fps": FPS, "frames": count, "seconds": count / FPS, "cases": {}}
    if motion_followup and not strength_check:
        guide = work / "pose-guide.mp4"
        if hash_file(guide) != receipts["pose-clean"]["guide_sha256"]:
            raise ValueError("Pose guide differs from the run evidence")
        report["pose_input"] = guide_stats(guide, count)
    if with_depth or strength_check:
        guide = work / "depth-guide.mp4"
        if hash_file(guide) != receipts["depth-clean"]["guide_sha256"]:
            raise ValueError("Depth guide differs from the run evidence")
        report["depth_input"] = guide_stats(guide, count)
    if strength_check:
        guide = work / "depth-strong-guide.mp4"
        if hash_file(guide) != receipts["depth-strong"]["guide_sha256"] or receipts["depth-strong"]["control_strength"] != 1.5:
            raise ValueError("Stronger depth input differs from run evidence")
        strong = guide_stats(guide, count)
        if strong != report["depth_input"]:
            raise ValueError("The two depth controls are not pixel-identical")
    size = (graph["7"]["inputs"]["width"], graph["7"]["inputs"]["height"])
    reference_changes = frame_changes(aligned, count)
    event_frames = set()
    extracts = {name: motion.extract(path, model, count / FPS, FPS // 2) for name, path in clips.items()}
    visible_to_all = np.isfinite(source)
    for poses, _, _ in extracts.values():
        visible_to_all &= np.isfinite(poses)
    common_source = np.where(visible_to_all, source, np.nan)
    report["common_observed_segments_pct"] = round(100 * float(visible_to_all.mean()), 1)
    for name, (poses, _, props) in extracts.items():
        changes = frame_changes(clips[name], count)
        strongest = int(changes.argmax())
        typical = float(np.median(changes[1:]))
        if changes[strongest] > 3 * max(typical, 1):
            event_frames.update((max(0, strongest - 1), strongest))
        report["cases"][name] = {**props, "inference_seconds": receipts[name]["seconds"],
            **motion.compare(source, poses, FPS // 2),
            "common_observation": motion.compare(common_source, np.where(visible_to_all, poses, np.nan), FPS // 2),
            "timeline": motion.timeline(source, poses, FPS // 2, 1),
            "largest_frame_change": {"time_seconds": round(strongest / FPS, 3),
                "generated_delta": round(float(changes[strongest]), 2), "generated_median": round(typical, 2),
                "reference_delta_at_same_time": round(float(reference_changes[strongest]), 2)}}
    tag = "depth-strength" if strength_check else "motion-check-depth" if with_depth else "motion-check" if motion_followup else "sage-turbo"
    preview = work / f"comparison-reference-{tag}.mp4"
    write_frames(preview, compare_frames(aligned, tuple(clips.values()), captions, count, size),
                 ((1 + len(clips)) * PANEL[0], PANEL[1] + BAR), "libx264", "yuv420p")
    landmarks = {min(count - 1, round(FPS * second)) for second in (0, .5, .75, 1, 1.5, 3, 4.5, 6)}
    review = [cv2.resize(frame, ((1 + len(clips)) * 176, 340), interpolation=cv2.INTER_AREA)
              for index, frame in enumerate(checked_frames(preview, count)) if index in landmarks | event_frames]
    ok, jpeg = cv2.imencode(".jpg", np.vstack(review), [cv2.IMWRITE_JPEG_QUALITY, 88])
    if not ok:
        raise ValueError("Could not encode the review strip")
    review_name = f"{tag}-review.jpg" if motion_followup else "review-timeline.jpg"
    (work / review_name).write_bytes(jpeg.tobytes())
    out = json.dumps(report, indent=2, allow_nan=False)
    (work / (f"{tag}-metrics.json" if motion_followup else "metrics.json")).write_text(out, encoding="utf-8")
    print(out)


if __name__ == "__main__":
    main(Path(sys.argv[1]), "--prepare-reference" in sys.argv[2:],
         any(flag in sys.argv[2:] for flag in ("--motion-followup", "--motion-depth", "--depth-strength")),
         "--motion-depth" in sys.argv[2:], "--depth-strength" in sys.argv[2:])
