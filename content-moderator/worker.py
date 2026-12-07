import json
import math
import os
import sys
from io import BytesIO

from PIL import Image, ImageOps

from policy import classifier_confidence, decision

MODEL_NAME = os.environ.get("FALCONS_MODEL_PATH", "Falconsai/nsfw_image_detection")
MODEL_REVISION = "96cb0d0342c7afb80cab76ecc58b265fa44da256"
MAX_IMAGE_BYTES = 64 * 1024 * 1024
MAX_IMAGE_PIXELS = 64_000_000
MAX_IMAGE_SIDE = 16_384
CLASSIFIER_IMAGE_SIDE = 1024
CLASSIFIER_SOURCE_SIDE = 2048


def classification_views(source):
    """Return overlapping views so small/local nudity is not lost on resize."""
    image = ImageOps.exif_transpose(source).convert("RGB")
    image.thumbnail(
        (CLASSIFIER_SOURCE_SIDE, CLASSIFIER_SOURCE_SIDE),
        Image.Resampling.LANCZOS,
    )
    width, height = image.size
    boxes = (
        (0, 0, width, height),
        (
            int(width * 0.08),
            int(height * 0.08),
            int(width * 0.92),
            int(height * 0.92),
        ),
        (0, 0, width, int(height * 0.72)),
        (0, int(height * 0.28), width, height),
        (
            int(width * 0.12),
            int(height * 0.18),
            int(width * 0.88),
            int(height * 0.82),
        ),
    )
    views = []
    for box in boxes:
        view = image.crop(box)
        view.thumbnail(
            (CLASSIFIER_IMAGE_SIDE, CLASSIFIER_IMAGE_SIDE),
            Image.Resampling.LANCZOS,
        )
        views.append(view)
    return views


def load_models():
    import numpy as np
    import torch
    import onnxruntime as ort
    from nudenet import NudeDetector
    from transformers import ViTImageProcessorPil, AutoModelForImageClassification, pipeline

    torch.set_num_threads(2)
    processor = ViTImageProcessorPil.from_pretrained(MODEL_NAME, revision=MODEL_REVISION, local_files_only=True)
    model = AutoModelForImageClassification.from_pretrained(
        MODEL_NAME, revision=MODEL_REVISION, local_files_only=True, trust_remote_code=False, use_safetensors=True)
    classifier = pipeline("image-classification", model=model, image_processor=processor, device=-1)
    class CPUDetector(NudeDetector):
        def __init__(self):
            # NudeNet 3.4.2 ignores providers and exposes no session options.
            # Retain its preprocessing/detection while bounding the ONNX session.
            options = ort.SessionOptions()
            options.intra_op_num_threads = 2
            options.inter_op_num_threads = 1
            self.onnx_session = ort.InferenceSession(
                os.environ.get("NUDENET_MODEL_PATH", "/opt/nudenet/640m.onnx"),
                sess_options=options, providers=["CPUExecutionProvider"])
            model_input = self.onnx_session.get_inputs()[0]
            if model_input.shape not in ([1, 3, 640, 640], ["batch", 3, "height", "width"]):
                raise RuntimeError("unexpected detector model shape")
            self.input_name = model_input.name
            self.input_width = self.input_height = 640

    detector = CPUDetector()
    if detector.onnx_session.get_providers() != ["CPUExecutionProvider"]:
        raise RuntimeError("moderation must use CPU only")

    def classify(image, crops=True):
        views = classification_views(image) if crops else [image.convert("RGB")]
        confidence = classifier_confidence(classifier(views, top_k=2, batch_size=1))
        # NudeNet accepts OpenCV BGR input. Use the full frame, not ViT's crops.
        rgb = ImageOps.exif_transpose(image).convert("RGB")
        rgb.thumbnail((CLASSIFIER_SOURCE_SIDE, CLASSIFIER_SOURCE_SIDE), Image.Resampling.LANCZOS)
        detections = detector.detect(np.asarray(rgb)[:, :, ::-1].copy())
        return decision(confidence, detections)

    return classify


def classify_video(payload, classify):
    import av
    # Only local generated MP4/WebM are accepted. External MOV data references stay disabled.
    format_name = "mov" if sys.argv[1] in {"video/mp4", "video/quicktime"} else "matroska"
    samples, decoded, next_sample, previous = 0, 0, 0.0, -1.0
    combined = decision(0.0, [])
    last_image, last_sample_time = None, -1.0
    with av.open(BytesIO(payload), format=format_name, options={"enable_drefs": "0", "use_absolute_path": "0"}) as container:
        streams = list(container.streams.video)
        if len(streams) != 1:
            raise ValueError("unsupported video streams")
        stream = streams[0]
        stream.thread_type = "NONE"
        stream.codec_context.thread_count = 1
        if stream.codec_context.name not in {"h264", "hevc", "vp8", "vp9", "av1"}:
            raise ValueError("unsupported video codec")
        if stream.width * stream.height > 16_777_216 or min(stream.width, stream.height) < 1:
            raise ValueError("unsupported video dimensions")
        start = None
        for frame in container.decode(stream):
            decoded += 1
            if decoded > 10000 or frame.time is None or not math.isfinite(frame.time):
                raise ValueError("unsupported video timeline")
            if min(frame.width, frame.height) < 1 or frame.width * frame.height > 16_777_216:
                raise ValueError("unsupported video dimensions")
            if start is None:
                start = frame.time
            timestamp = frame.time - start
            if timestamp < previous or timestamp > 120:
                raise ValueError("unsupported video timeline")
            previous = timestamp
            last_image = frame
            if timestamp + 1e-6 < next_sample:
                continue
            result = classify(frame.to_image(), crops=False)
            samples += 1
            last_sample_time = timestamp
            combined["nsfw_score"] = max(combined["nsfw_score"], result["nsfw_score"])
            combined["detected_classes"].update(result["detected_classes"])
            if result["sensitive"]:
                combined["sensitive"] = True
                break
            next_sample = timestamp + 1.0
        else:
            # Include the tail even when the last full-second sample was safe.
            if last_image is not None and previous > last_sample_time + 0.05:
                result = classify(last_image.to_image(), crops=False)
                samples += 1
                combined["nsfw_score"] = max(combined["nsfw_score"], result["nsfw_score"])
                combined["detected_classes"].update(result["detected_classes"])
                combined["sensitive"] = result["sensitive"]
    if samples == 0:
        raise ValueError("video contains no decodable frames")
    combined["sampled_frames"] = samples
    return combined


def main():
    payload = sys.stdin.buffer.read(MAX_IMAGE_BYTES + 1)
    if not payload or len(payload) > MAX_IMAGE_BYTES:
        raise ValueError("unsupported image size")
    classify = load_models()
    if len(sys.argv) > 1 and sys.argv[1].startswith("video/"):
        import av
        try:
            result = classify_video(payload, classify)
        except (ValueError, av.error.FFmpegError):
            sys.exit(2)
        sys.stdout.write(json.dumps(result))
        return
    with Image.open(BytesIO(payload)) as source:
        width, height = source.size
        if (
            width <= 0
            or height <= 0
            or width > MAX_IMAGE_SIDE
            or height > MAX_IMAGE_SIDE
            or width * height > MAX_IMAGE_PIXELS
        ):
            raise ValueError("unsupported image dimensions")
        source.draft("RGB", (CLASSIFIER_SOURCE_SIDE, CLASSIFIER_SOURCE_SIDE))
        result = classify(source)
    sys.stdout.write(json.dumps(result))


if __name__ == "__main__":
    main()
