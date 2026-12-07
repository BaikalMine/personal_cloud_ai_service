"""Prepare the synthetic fixture for a native-only BFS Image quality test."""

import argparse
import hashlib
import json
from itertools import combinations
from pathlib import Path

import cv2
import numpy as np
from PIL import Image


WIDTH, HEIGHT = 2496, 1664
COLORS = {"red": (235, 40, 40), "blue": (35, 110, 235), "green": (60, 205, 60)}
RECTS = {"red": (102, 24, 169, 454), "blue": (292, 2, 183, 472), "green": (515, 37, 156, 440)}
PROP = np.array(((116, 288), (164, 287), (168, 294), (167, 313), (115, 313)), dtype=np.float32)
CASES = (
    ("stock-three", (), None),
    ("bfs-blue-only", ("blue",), "main"),
    ("bfs-red-green", ("red", "green"), "main"),
    ("bfs-three-main", tuple(COLORS), "main"),
    ("bfs-three-alternative", tuple(COLORS), "alternative"),
)


def selected_masks(scene):
    bgr = cv2.cvtColor(scene, cv2.COLOR_RGB2BGR)
    masks = {}
    for color, rect in RECTS.items():
        state = np.zeros(scene.shape[:2], np.uint8)
        cv2.grabCut(bgr, state, rect, np.zeros((1, 65), np.float64),
                    np.zeros((1, 65), np.float64), 6, cv2.GC_INIT_WITH_RECT)
        mask = np.isin(state, (cv2.GC_PR_FGD, cv2.GC_FGD)).astype(np.uint8)
        if color == "red":
            # The wooden box is a prop, not part of the selected actor.
            cv2.fillPoly(mask, [PROP.astype(np.int32)], 0)
        count, labels, stats, _ = cv2.connectedComponentsWithStats(mask)
        if count < 2:
            raise RuntimeError(f"No selected person in slot {color}")
        main = 1 + np.argmax(stats[1:, cv2.CC_STAT_AREA])
        masks[color] = (labels == main).astype(np.uint8)
    if (np.sum(list(masks.values()), axis=0) > 1).any():
        raise RuntimeError("Fixture selections must be separate")
    return masks


def sam_masks(path):
    receipt = json.loads((path / "qa-result.json").read_text(encoding="utf-8-sig"))
    if receipt.get("miner_restored") is not True or receipt["cases"]["masks"]["images"] != 3:
        raise ValueError("Expected three completed SAM3 masks")
    masks = []
    for i in range(3):
        im = Image.open(path / f"mask-{i}.png").convert("L")
        if im.size != (WIDTH, HEIGHT):
            raise ValueError("SAM3 mask and source must have the same pixel grid")
        mask = (np.asarray(im) >= 128).astype(np.uint8)
        ys, xs = np.nonzero(mask)
        if not (.025 * WIDTH * HEIGHT <= len(xs) <= .22 * WIDTH * HEIGHT):
            raise ValueError("Unexpected mask area")
        masks.append((float(np.median(xs) / WIDTH), mask))
    masks = sorted(masks, key=lambda item: item[0])
    expected = ((.14, .39), (.40, .60), (.63, .88))
    for (x, _), (start, end) in zip(masks, expected):
        if not start < x < end:
            raise ValueError("SAM3 subjects are not in the expected layout")
    selected = {k: mask for k, (_, mask) in zip(COLORS, masks)}
    for left, right in combinations(selected.values(), 2):
        if np.count_nonzero(left & right) > .01 * min(left.sum(), right.sum()):
            raise ValueError("SAM3 subjects overlap too much for a conservative replacement")
    protected = (np.sum(list(selected.values()), axis=0) > 1).astype(np.uint8)
    prop = np.rint(PROP * (WIDTH / 768, HEIGHT / 511)).astype(np.int32)
    cv2.fillPoly(protected, [prop], 1)
    for mask in selected.values():
        mask[protected != 0] = 0
    return selected, protected


def keep_scene_alpha(masks, colors, protected):
    target = np.bitwise_or.reduce([masks[color] for color in colors])
    distance = cv2.distanceTransform(1 - target, cv2.DIST_L2, 5)
    alpha = np.rint(np.clip((32 - distance) / 12, 0, 1) * 255).astype(np.uint8)
    alpha[protected != 0] = 0
    for color, mask in masks.items():
        if color not in colors:
            alpha[mask != 0] = 0
    return alpha


def make_guide(scene, masks, colors):
    guide = scene.astype(np.float32).copy()
    y, x = np.ogrid[:HEIGHT, :WIDTH]
    for name in colors:
        mask = cv2.resize(masks[name], (WIDTH, HEIGHT), interpolation=cv2.INTER_NEAREST)
        xs, ys = np.nonzero(mask)[::-1]
        span = max(64, min(np.ptp(xs) + 1, np.ptp(ys) + 1))
        thickness = max(2.5, span * .01)
        period = max(thickness * 7, span * .09)
        dist = np.abs(np.remainder(y + .29*x, period) - period / 2) / np.hypot(1, .29)
        interior = cv2.distanceTransform(mask, cv2.DIST_L2, 5)
        alpha = np.maximum(np.clip(.5 + thickness/2 - dist, 0, 1),
                           np.clip(.5 + thickness - interior, 0, 1)) * mask
        opacity = alpha[..., None].astype(np.float32)
        guide = guide * (1 - opacity) + np.array(COLORS[name], dtype=np.float32) * opacity
    return np.rint(guide).astype(np.uint8)


def prompt_for(colors):
    if not colors:
        return (
            "Edit <Picture 1>. Replace the left person's full appearance with <Picture 2>, "
            "the center person's full appearance with <Picture 3>, and the right person's "
            "full appearance with <Picture 4>. Use their faces, hair and full outfits. "
            "Preserve the source poses, greeting hand, wooden box, brick courtyard, blue "
            "door, planters, camera framing and daylight. Keep each reference separate."
        )
    assignments = " ".join(
        f"<Subject {i}> is marked with {color} hatching and contour in <Picture 1>. "
        f"Use <Picture {i+1}> for that subject's entire appearance."
        for i, color in enumerate(colors, start=1)
    )
    return (
        "character_swap: subject_definitions: <Picture 1> is the color-marked source. "
        + assignments
        + " summary: [image editing + reference generation] Replace only the marked "
          "subjects, using the assigned face, hair, body and complete outfit. Keep each "
          "source pose, hand position, gaze and expression. Remove the hatching and its "
          "contours. Preserve all unmarked people, foreground objects, the wooden box, "
          "the brick wall, blue door, planters, daylight, and framing of Picture 1."
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("contact_sheet", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--sam-dir", type=Path)
    args = parser.parse_args()
    im = Image.open(args.contact_sheet).convert("RGB")
    if im.size != (1536, 1024):
        raise ValueError(f"Fixture expected a 1536x1024 contact sheet, got {im.size}")
    scene = np.array(im.crop((0, 0, 768, 511)))
    masks, protected = sam_masks(args.sam_dir) if args.sam_dir else (selected_masks(scene), None)
    args.out.mkdir(parents=True, exist_ok=False)
    scene = cv2.resize(scene, (WIDTH, HEIGHT), interpolation=cv2.INTER_LANCZOS4)
    Image.fromarray(scene).save(args.out / "source.png")
    refs = {"red": (952, 0, 1354, 511), "blue": (178, 512, 580, 1024), "green": (952, 512, 1354, 1024)}
    for color, crop in refs.items():
        im.crop(crop).save(args.out / f"reference-{color}.png")
        Image.fromarray(masks[color] * 255).save(args.out / f"mask-{color}.png")
    result = []
    for name, colors, adapter in CASES:
        guide = f"guide-{'-'.join(colors)}.png" if colors else "source.png"
        if colors and not (args.out / guide).exists():
            Image.fromarray(make_guide(scene, masks, colors)).save(args.out / guide)
        refs = [f"reference-{color}.png" for color in (colors or tuple(COLORS))]
        case = {"name": name, "guide": guide, "references": refs, "colors": colors,
                "adapter": adapter, "prompt": prompt_for(colors)}
        if colors and protected is not None:
            alpha_name = f"keep-{'-'.join(colors)}.png"
            alpha_path = args.out / alpha_name
            if not alpha_path.exists():
                Image.fromarray(keep_scene_alpha(masks, colors, protected)).save(alpha_path)
            case["scene_alpha"] = alpha_name
        result.append(case)
    hashes = {f.name: hashlib.sha256(f.read_bytes()).hexdigest() for f in args.out.glob("*.png")}
    (args.out / "fixtures.json").write_text(
        json.dumps({"width": WIDTH, "height": HEIGHT, "seed": 965289451721493,
                    "reviewed_masks": bool(args.sam_dir),
                    "sha256": hashes, "cases": result}, indent=2) + "\n", encoding="utf-8"
    )


if __name__ == "__main__":
    main()
