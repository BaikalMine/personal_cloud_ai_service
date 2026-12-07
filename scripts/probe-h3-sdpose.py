"""Audit a handful of source frames with the actual H3 pose extractor on CPU."""

import argparse
import hashlib
import json
import os
import sys
from pathlib import Path

import av
import numpy as np
from PIL import Image


def sample_frames(path, times):
    with av.open(path) as media:
        stream = media.streams.video[0]
        start = None
        index = 0
        for frame_id, frame in enumerate(media.decode(stream)):
            if frame.time is None:
                continue
            if start is None:
                start = frame.time
            if frame.time - start < times[index]:
                continue
            img = frame.to_image()
            img.thumbnail((768, 768), Image.Resampling.LANCZOS)
            yield frame_id, frame.time - start, np.array(img, dtype=np.float32) / 255
            index += 1
            if index == len(times):
                break


def rtmw_pose(batch, boxes, model_path, library_path):
    import onnxruntime as ort

    sys.path.insert(0, str(library_path.resolve(strict=True)))
    from rtmlib import RTMPose
    from comfy_extras.nodes_sdpose import _to_openpose_frames

    estimator = RTMPose(str(model_path.resolve(strict=True)), model_input_size=(288, 384),
                        to_openpose=False, device="cpu")
    if not isinstance(estimator.session, ort.InferenceSession) or estimator.session.get_providers() != ["CPUExecutionProvider"]:
        raise RuntimeError("RTMW probe must use the CPU execution provider exclusively")
    all_points, all_scores = [], []
    _, height, width, _ = batch.shape
    for frame, dets in zip(batch.numpy(), boxes, strict=True):
        image = np.ascontiguousarray(np.rint(frame[..., ::-1] * 255).astype(np.uint8))
        xyxy = [[box['x'], box['y'], box['x'] + box['width'], box['y'] + box['height']]
                for box in (dets or [])]
        points, scores = estimator(image, xyxy)
        if points.shape != (1, 133, 2) or scores.shape != (1, 133):
            raise ValueError("RTMW export is not the expected single-person COCO WholeBody-133")
        # COCO hands are left-first; the SDPose renderer expects right-first.
        order = np.r_[0:91, 112:133, 91:112]
        all_points.append(points[:, order, :])
        all_scores.append(scores[:, order])
    return _to_openpose_frames(all_points, all_scores, height, width)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--comfy", required=True, type=Path)
    cli.add_argument("--manifest", required=True, type=Path)
    cli.add_argument("--output", required=True, type=Path)
    cli.add_argument("--track-output", type=Path, help="Export sampled points using decoded frame IDs.")
    cli.add_argument("--expected-sha256", help="Require these exact source bytes before decoding.")
    cli.add_argument("--times", type=float, nargs="+", default=[0, 0.75, 2.5, 4.5, 6.5, 9.0],
                     help="Strictly increasing video offsets in seconds")
    cli.add_argument("--rtmw-onnx", type=Path, help="Compare RTMW using the same frame selection and RT-DETR boxes.")
    cli.add_argument("--rtmlib-dir", type=Path, help="Isolated directory for the RTMW inference library.")
    args = cli.parse_args()
    if bool(args.rtmw_onnx) != bool(args.rtmlib_dir):
        cli.error("--rtmw-onnx and --rtmlib-dir must be supplied together")
    if args.times != sorted(set(args.times)) or not all(0 <= at <= 30 for at in args.times):
        cli.error("--times must be strictly increasing and between 0 and 30 seconds")
    os.environ["CUDA_VISIBLE_DEVICES"] = "-1"
    sys.path.insert(0, str(args.comfy.resolve()))
    sys.argv = [sys.argv[0], "--cpu", "--disable-all-custom-nodes"]

    import comfy.options
    comfy.options.enable_args_parsing()
    import torch
    import comfy.model_management
    import comfy.sample
    import comfy.sd
    from comfy_extras.nodes_rtdetr import RTDETR_detect
    from comfy_extras.nodes_sdpose import SDPoseDrawKeypoints, SDPoseKeypointExtractor

    if comfy.model_management.get_torch_device().type != "cpu":
        raise RuntimeError("CPU-only preprocessor probe; refusing GPU allocation")
    torch.set_num_threads(4)
    source = json.loads(args.manifest.read_text(encoding="utf-8"))["source"]
    if args.expected_sha256:
        with open(source, "rb") as file:
            actual = hashlib.file_digest(file, "sha256").hexdigest()
        if actual != args.expected_sha256.lower():
            raise ValueError("Source video checksum differs from the approved receipt")
    frame_ids, times, frames = zip(*sample_frames(source, args.times))
    batch = torch.from_numpy(np.stack(frames))

    with torch.inference_mode():
        detector = comfy.sd.load_diffusion_model(
            str(args.comfy / "models/diffusion_models/rt_detr_v4-x-hgnet_fp16.safetensors"),
            disable_dynamic=True,
        )
        boxes = RTDETR_detect.execute(detector, batch, .5, "person", 1).result[0]
        if args.rtmw_onnx:
            pose = rtmw_pose(batch, boxes, args.rtmw_onnx, args.rtmlib_dir)
        else:
            model, _, vae, _ = comfy.sd.load_checkpoint_guess_config(
                str(args.comfy / "models/checkpoints/sdpose_wholebody_fp16.safetensors"),
                output_clip=False, disable_dynamic=True,
            )
            pose = SDPoseKeypointExtractor.execute(model, vae, batch, 4, boxes).result[0]
        skeleton = SDPoseDrawKeypoints.execute(pose, True, True, False, True, 4, 2, .51, True).result[0]
        report = []
        for ts, detected, frame, drawn in zip(times, boxes, pose, skeleton):
            people = frame["people"]
            def in_frame_count(key):
                return max((sum(score >= .51 and 0 <= x < frame["canvas_width"] and 0 <= y < frame["canvas_height"]
                                for x, y, score in zip(person[key][0::3], person[key][1::3], person[key][2::3], strict=True))
                            for person in people), default=0)

            report.append({
                "seconds": ts,
                "detected_person": bool(detected),
                "reliable_body_landmarks": in_frame_count("pose_keypoints_2d"),
                "reliable_foot_landmarks": in_frame_count("foot_keypoints_2d"),
                "drawn_pixels": int((drawn.amax(dim=-1) > 0).sum().item()),
            })
        if args.track_output:
            with args.track_output.open("x", encoding="utf-8") as output:
                for frame_id, ts, frame in zip(frame_ids, times, pose, strict=True):
                    output.write(json.dumps({"frame_id": frame_id, "seconds": ts, **frame}, allow_nan=False) + "\n")
    args.output.write_text(json.dumps(report, indent=2), encoding="utf-8")
    print(json.dumps(report))


if __name__ == "__main__":
    main()
