"""Measure appearance and fixed-frame background for the local BFS video comparison."""

import argparse
import json
from pathlib import Path

import av
import cv2
import numpy as np
from insightface.model_zoo import get_model
from insightface.utils import face_align


def frames_at(path, sample_every=12):
    with av.open(str(path)) as video:
        for index, frame in enumerate(video.decode(video=0)):
            if index % sample_every == 0:
                yield index, frame.to_ndarray(format="bgr24")


def face_vector(image, detector, recognizer):
    boxes, landmarks = detector.detect(image, max_num=1)
    if len(boxes) != 1 or landmarks is None or boxes[0, 4] < .6:
        return None
    aligned = face_align.norm_crop(image, landmark=landmarks[0], image_size=112)
    vector = recognizer.get_feat(aligned).reshape(-1)
    norm = np.linalg.norm(vector)
    return vector / norm if norm > 0 else None


def background(image):
    gray = cv2.cvtColor(cv2.resize(image, (90, 160), interpolation=cv2.INTER_AREA), cv2.COLOR_BGR2GRAY)
    return gray.astype(np.float32) / 255


def background_similarity(a, b):
    def blur(x):
        return cv2.GaussianBlur(x, (7, 7), 1.5)
    x, y = blur(a), blur(b)
    vx, vy, cov = blur(a * a) - x * x, blur(b * b) - y * y, blur(a * b) - x * y
    c1, c2 = .01**2, .03**2
    score = ((2 * x * y + c1) * (2 * cov + c2)) / ((x*x + y*y + c1) * (vx + vy + c2))
    # Fixed corners avoid evaluating the changing performer and the prompt as background.
    return float(np.mean(np.concatenate((score[:28, :24].ravel(), score[:28, -24:].ravel(),
                                        score[29:, :10].ravel(), score[29:, -10:].ravel()))))


def summary(values):
    return {"samples": len(values), "median": round(float(np.median(values)), 3) if values else None}


def run():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", type=Path, required=True)
    parser.add_argument("--photo", type=Path, required=True)
    parser.add_argument("--models", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    cv2.setNumThreads(2)
    models = args.models.resolve(strict=True)
    provider = ["CPUExecutionProvider"]
    detector = get_model(str((models/"scrfd_10g_bnkps.onnx").resolve(strict=True)), providers=provider)
    recognizer = get_model(str((models/"glintr100.onnx").resolve(strict=True)), providers=provider)
    detector.prepare(ctx_id=-1, input_size=(640, 640), det_thresh=.5)
    recognizer.prepare(ctx_id=-1)

    manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
    photo = cv2.imdecode(np.fromfile(args.photo, dtype=np.uint8), cv2.IMREAD_COLOR)
    if photo is None:
        raise ValueError("Unable to decode the comparison photo")
    expected_face = face_vector(photo, detector, recognizer)
    if expected_face is None:
        raise ValueError("No reliable face in comparison photo")
    photo_background = background(photo)
    source = {i: background(frame) for i, frame in frames_at(manifest["source"])}
    report = {}
    for label, path in {"original-video": manifest["source"], **manifest["cases"]}.items():
        faces, scenery_video, scenery_photo = [], [], []
        for i, frame in frames_at(path):
            embedding = face_vector(frame, detector, recognizer)
            if embedding is not None:
                faces.append(float(np.dot(expected_face, embedding)))
            scenery = background(frame)
            if i in source:
                scenery_video.append(background_similarity(source[i], scenery))
            scenery_photo.append(background_similarity(photo_background, scenery))
        report[label] = {
            "reference_face_cosine": summary(faces),
            "source_video_background_ssim": summary(scenery_video),
            "photo_background_ssim": summary(scenery_photo),
        }
    document = json.dumps(report, indent=2, allow_nan=False)
    args.output.write_text(document + "\n", encoding="utf-8")
    print(document)


if __name__ == "__main__":
    run()
