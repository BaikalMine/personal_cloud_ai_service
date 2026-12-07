import json
import sys
from pathlib import Path

import av
import numpy as np
from PIL import Image, ImageDraw


source = Path(sys.argv[1]).resolve()
duration = int(sys.argv[2]) if len(sys.argv) > 2 else 30
selected = {0, duration * 24 - 1}
for start in range(0, duration * 24, 360):
    selected.update({start + 120, start + 240})
    if start:
        selected.update({start - 12, start - 1, start, start + 12})
images = []
boundary_images = []
boundary_indices = {at + offset for at in range(360, duration * 24, 360)
                    for offset in (-1, 0, 1, 2, 4, 6, 8, 12, 14, 24)}
differences = []
previous = None
with av.open(str(source)) as container:
    stream = container.streams.video[0]
    report = {"width": stream.width, "height": stream.height, "fps": float(stream.average_rate),
              "video_duration": float(stream.duration * stream.time_base), "codec": stream.codec_context.name,
              "size_bytes": source.stat().st_size}
    count = 0
    for index, frame in enumerate(container.decode(stream)):
        image = frame.to_image()
        small = np.asarray(image.resize((88, 120)), dtype=np.float32) / 255
        if previous is not None:
            differences.append(float(np.mean(np.abs(small - previous))))
        previous = small
        if index in selected:
            images.append((index, image.copy()))
        if index in boundary_indices:
            boundary_images.append((index, image.copy()))
        count += 1
    report["video_frames"] = count
    report["seam_frame_l1"] = differences[359]
    report["median_frame_l1"] = float(np.median(differences))
    report["seam_to_median_ratio"] = differences[359] / max(1e-9, float(np.median(differences)))
    report["boundaries"] = [{"seconds": at / 24, "frame_l1": differences[at - 1],
                             "to_median_ratio": differences[at - 1] / max(1e-9, float(np.median(differences))),
                             "next_frame_l1": differences[at - 1:at + 24]}
                            for at in range(360, count, 360)]

with av.open(str(source)) as container:
    audio = container.streams.audio[0]
    report.update(audio_codec=audio.codec_context.name, audio_sample_rate=audio.codec_context.sample_rate,
                  audio_channels=audio.codec_context.channels, audio_duration=float(audio.duration * audio.time_base))
    waveform = np.concatenate([frame.to_ndarray() for frame in container.decode(audio)], axis=-1)
    report["audio_finite"] = bool(np.isfinite(waveform).all())
    report["audio_rms"] = float(np.sqrt(np.mean(waveform**2)))
    boundary = 15 * audio.codec_context.sample_rate
    report["audio_boundary_jump"] = float(np.max(np.abs(waveform[:, boundary] - waveform[:, boundary - 1])))

for filename, frames in (("continuity-contact-sheet.png", images), ("boundary-contact-sheet.png", boundary_images)):
    sheet = Image.new("RGB", (176 * 5, 266 * ((len(frames) + 4) // 5)), "#202328")
    draw = ImageDraw.Draw(sheet)
    for position, (index, image) in enumerate(frames):
        x, y = position % 5 * 176, position // 5 * 266
        sheet.paste(image.resize((176, 240)), (x, y))
        draw.text((x + 6, y + 246), f"frame {index} / {index / 24:.3f}s", fill="white")
    sheet.save(source.with_name(filename))
source.with_name("media-inspection.json").write_text(json.dumps(report, indent=2), encoding="utf-8")
print(json.dumps(report))
assert report["video_frames"] == duration * 24
assert report["fps"] == 24
assert abs(report["video_duration"] - duration) < 1 / 24
assert abs(report["audio_duration"] - duration) < 1 / 24
assert report["audio_finite"]
