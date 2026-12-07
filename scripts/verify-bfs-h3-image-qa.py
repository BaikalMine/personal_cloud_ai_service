"""Verify scene lock and build a visual comparison for completed BFS Image QA."""

import argparse
import json
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw, ImageFont


def read_rgb(path):
    with Image.open(path) as im:
        return np.array(im.convert("RGB"))


def panel(image, label, width=384, height=256):
    font = ImageFont.truetype("C:/Windows/Fonts/segoeui.ttf", 15)
    output = Image.new("RGB", (width, height + 32), "#161b20")
    ImageDraw.Draw(output).text((10, 6), label, font=font, fill="white")
    thumb = Image.fromarray(image)
    thumb.thumbnail((width, height), Image.Resampling.LANCZOS)
    output.paste(thumb, ((width - thumb.width) // 2, 32 + (height - thumb.height) // 2))
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path)
    parser.add_argument("run", type=Path)
    args = parser.parse_args()
    setup = json.loads((args.fixture / "fixtures.json").read_text(encoding="utf-8"))
    receipt = json.loads((args.run / "qa-result.json").read_text(encoding="utf-8-sig"))
    if receipt.get("miner_restored") is not True:
        raise ValueError("Image QA did not confirm miner restoration")
    source = read_rgb(args.fixture / "source.png")
    rows, report = [], {}
    for case in setup["cases"]:
        name = case["name"]
        if name not in receipt["cases"]:
            continue
        raw = read_rgb(args.run / f"{name}.png")
        if raw.shape != source.shape:
            raise ValueError(f"{name}: canvas size changed")
        if not case.get("scene_alpha"):
            continue
        locked = read_rgb(args.run / f"{name}-locked.png")
        with Image.open(args.fixture / case["scene_alpha"]) as im:
            alpha = np.array(im.convert("L"))
        if locked.shape != source.shape or alpha.shape != source.shape[:2]:
            raise ValueError(f"{name}: scene lock grid mismatch")
        protected = alpha == 0
        target = alpha == 255
        if not protected.any() or not target.any():
            raise ValueError(f"{name}: incomplete mask")
        changed_raw = np.any(raw != source, axis=-1)
        changed_locked = np.any(locked != source, axis=-1)
        metrics = {
            "protected_pixels": int(protected.sum()),
            "raw_changed_protected_pixels": int(np.count_nonzero(changed_raw & protected)),
            "locked_changed_protected_pixels": int(np.count_nonzero(changed_locked & protected)),
            "locked_changed_target_pixels": int(np.count_nonzero(changed_locked & target)),
        }
        report[name] = metrics
        if metrics["locked_changed_protected_pixels"] or not metrics["locked_changed_target_pixels"]:
            raise ValueError(f"{name}: scene lock verification failed: {metrics}")
        guide = read_rgb(args.fixture / case["guide"])
        tiles = (panel(source, "Original"), panel(guide, "BFS marked guide"),
                 panel(raw, "BFS raw"), panel(locked, "BFS with scene lock"))
        row = Image.new("RGB", (tiles[0].width * len(tiles), tiles[0].height))
        for i, tile in enumerate(tiles):
            row.paste(tile, (i * tile.width, 0))
        rows.append(row)
    if not rows:
        raise ValueError("No scene lock outputs to verify")
    sheet = Image.new("RGB", (rows[0].width, sum(row.height for row in rows)))
    for i, row in enumerate(rows):
        sheet.paste(row, (0, i * row.height))
    sheet.save(args.run / "scene-lock-comparison.png")
    summary = json.dumps(report, indent=2)
    (args.run / "scene-lock-proof.json").write_text(summary + "\n", encoding="utf-8")
    print(summary)


if __name__ == "__main__":
    main()
