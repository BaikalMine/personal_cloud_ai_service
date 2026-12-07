"""Canvas sizing using the website workflow's megapixel and alignment rules."""
import math
import re
from fractions import Fraction

MEGAPIXEL_PIXELS = 1024 * 1024
MAX_MEGAPIXELS = 4.27
MAX_PIXELS = int(MAX_MEGAPIXELS * MEGAPIXEL_PIXELS)
MIN_SIDE, MAX_SIDE, ALIGNMENT = 256, 4096, 16
MAX_OUTPUT_SIDE = MAX_SIDE * 3
MAX_OUTPUT_PIXELS = MAX_PIXELS * 9
SIZE_FIELDS = {"megapixels", "aspect_ratio", "width", "height", "match_source"}
ASPECT_PRESETS = ["1:1", "2:3", "3:2", "3:4", "4:3", "9:16", "16:9", "21:9"]


def number(value, name, low, high, integer=False):
    if type(value) not in (int, float) or not math.isfinite(value) or not low <= value <= high:
        raise ValueError(name + " is out of range")
    if integer and value != int(value):
        raise ValueError(name + " must be an integer")
    return int(value) if integer else value


def dimensions(width, height):
    divisor = math.gcd(width, height)
    return {"width": width, "height": height,
            "megapixels": round(width * height / MEGAPIXEL_PIXELS, 6),
            "aspect_ratio": f"{width // divisor}:{height // divisor}"}


VOSR_REMOVED = "VOSR2 is no longer supported for new Krea2 jobs. Omit upscale for native output, or set upscaler=relay with relay_scale=2 or 4."


def upscaling(request):
    kind = request.get("upscaler", "none")
    if isinstance(kind, str) and kind.lower() in ("vosr", "vosr2"):
        raise ValueError(VOSR_REMOVED)
    if kind not in ("none", "relay"):
        raise ValueError("upscaler must be none (native) or relay")
    if kind == "relay" and "upscale" in request:
        raise ValueError("use relay_scale instead of upscale with upscaler=relay")
    if kind != "relay" and "relay_scale" in request:
        raise ValueError("relay_scale requires upscaler=relay")
    if kind == "relay":
        factor = number(request.get("relay_scale", 2), "relay_scale", 2, 4, True)
        if factor not in (2, 4):
            raise ValueError("relay_scale must be 2 or 4")
    else:
        if "upscale" in request and request["upscale"] in (1.5, 2, 3):
            raise ValueError(VOSR_REMOVED)
        factor = number(request.get("upscale", 1), "upscale", 1, 1, True)
    if "relay_detail" in request and kind != "relay":
        raise ValueError("relay_detail requires upscaler=relay")
    detail = number(request.get("relay_detail", .95), "relay_detail", 0, 1)
    return kind, factor, detail


def output_dimensions(width, height, factor):
    width, height = round(width * factor), round(height * factor)
    if max(width, height) > MAX_OUTPUT_SIDE or width * height > MAX_OUTPUT_PIXELS:
        raise ValueError("upscaled output exceeds the 12288-side / 38.43 MP memory profile")
    return dimensions(width, height)


def resolve(request, uploads):
    if not isinstance(request, dict):
        raise ValueError("resolution parameters must be an object")
    if "match_source" in request and type(request["match_source"]) is not bool:
        raise ValueError("match_source must be boolean")
    explicit = "width" in request or "height" in request
    if ("width" in request) != ("height" in request):
        raise ValueError("width and height must be specified together")
    aspect = request.get("aspect_ratio")
    if "aspect_ratio" in request and (not isinstance(aspect, str) or not aspect.strip() or len(aspect) > 48):
        raise ValueError("invalid aspect_ratio")
    aspect = aspect.strip() if aspect is not None else None
    if explicit:
        if aspect not in (None, "custom") or request.get("match_source") is True or "megapixels" in request:
            raise ValueError("choose megapixels + aspect_ratio, or exact width + height; do not combine them")
        width = number(request["width"], "width", MIN_SIDE, MAX_SIDE, True)
        height = number(request["height"], "height", MIN_SIDE, MAX_SIDE, True)
        if width % ALIGNMENT or height % ALIGNMENT:
            raise ValueError("image dimensions must be multiples of 16")
        mode, aspect, mp = "custom", "custom", None
        warnings = []
    else:
        if aspect == "custom":
            raise ValueError("custom aspect_ratio requires exact width and height")
        match = request.get("match_source")
        if match is True and aspect not in (None, "source") or match is False and aspect == "source":
            raise ValueError("aspect_ratio conflicts with match_source")
        aspect = aspect or ("source" if match is True or uploads and match is not False else "3:4")
        mp = number(request.get("megapixels", 1.9), "megapixels", .25, MAX_MEGAPIXELS)
        if aspect == "source":
            if not uploads:
                raise ValueError("source aspect_ratio requires image 1")
            source_width = number(uploads[0].get("width"), "source width", 1, 2**31 - 1, True)
            source_height = number(uploads[0].get("height"), "source height", 1, 2**31 - 1, True)
            ratio, mode = source_width / source_height, "source"
        else:
            parts = re.fullmatch(r"([0-9]+(?:\.[0-9]+)?)\s*:\s*([0-9]+(?:\.[0-9]+)?)", aspect)
            if not parts or not Fraction(parts[1]) or not Fraction(parts[2]):
                raise ValueError("aspect_ratio must be a positive W:H ratio, source or custom")
            fraction = Fraction(parts[1]) / Fraction(parts[2])
            ratio, aspect, mode = float(fraction), f"{fraction.numerator}:{fraction.denominator}", "aspect"
        if not 1 / 16 <= ratio <= 16:
            raise ValueError("aspect_ratio cannot fit the 256-4096 pixel canvas")
        pixels = mp * MEGAPIXEL_PIXELS
        width = math.floor(math.sqrt(pixels * ratio) / ALIGNMENT) * ALIGNMENT
        height = math.floor(math.sqrt(pixels / ratio) / ALIGNMENT) * ALIGNMENT
        warnings = []
        if max(width, height) > MAX_SIDE:
            scale = MAX_SIDE / max(width, height)
            width = math.floor(width * scale / ALIGNMENT) * ALIGNMENT
            height = math.floor(height * scale / ALIGNMENT) * ALIGNMENT
            warnings.append("The 4096-pixel side limit reduces the actual megapixels; the requested aspect is retained.")
        if min(width, height) < MIN_SIDE:
            raise ValueError("megapixels is too small for this aspect_ratio and the minimum 256-pixel side")
    if width * height > MAX_PIXELS:
        raise ValueError("base image exceeds the 4.27 MP memory profile")
    return {"mode": mode, "aspect_ratio": aspect, "requested_megapixels": mp,
            "match_source": mode == "source", "base": dimensions(width, height),
            "alignment": ALIGNMENT, "megapixel_pixels": MEGAPIXEL_PIXELS, "warnings": warnings}


def preview(request, uploads):
    if not isinstance(request, dict) or set(request) - SIZE_FIELDS - {"images", "upscale", "upscaler", "relay_scale", "relay_detail"}:
        raise ValueError("resolution accepts size fields, images, upscaler, upscale, relay_scale and relay_detail")
    result = resolve(request, uploads)
    upscaler, upscale, _ = upscaling(request)
    return {"state": "resolved", "gpu_acquired": False, **result, "upscaler": upscaler, "upscale": upscale,
            "relay_scale": upscale if upscaler == "relay" else None,
            "expected_output": output_dimensions(result["base"]["width"], result["base"]["height"], upscale),
            "output_note": "Expected size without crop/outpaint. Use plan for active processing and read the saved PNG dimensions after generation."}


def documentation():
    return {"calculator_action": "resolution", "calculator_endpoint": "/v1/resolution",
            "default_megapixels": 1.9, "default_aspect_ratio": "3:4", "aspect_presets": ASPECT_PRESETS,
            "megapixel_pixels": MEGAPIXEL_PIXELS, "minimum_megapixels": .25,
            "maximum_megapixels": MAX_MEGAPIXELS, "maximum_base_pixels": MAX_PIXELS,
            "minimum_side": MIN_SIDE, "maximum_side": MAX_SIDE, "alignment": ALIGNMENT,
            "maximum_output_side": MAX_OUTPUT_SIDE, "maximum_output_pixels": MAX_OUTPUT_PIXELS,
            "default_upscaler": "none", "upscalers": {"none": [1], "relay": [2, 4]},
            "rules": ["megapixels controls the generation canvas, not the post-upscale PNG.",
                      "Use megapixels + aspect_ratio for text. With image 1 and no explicit shape, preserve its ratio.",
                      "An explicit W:H ratio takes precedence over automatic source matching. Conflicting explicit parameters are rejected.",
                      "Exact width + height is a separate mode; do not mix it with megapixels or another aspect_ratio.",
                      "Each dimension is rounded down to 16 pixels, using the website's 1024*1024 megapixel conversion.",
                      "Native output is the default. Legacy upscale=1 also means native; VOSR2 requests are rejected.",
                      "Only upscaler=relay enables scaling; use relay_scale=2 or 4, never upscale with Relay.",
                      "Relay generation requires confirmed broker capabilities and local assets; this calculator checks dimensions only.",
                      "Crop/outpaint can change the final canvas. Return actual dimensions from the saved PNG, not a guess."],
            "examples": [{"megapixels": 1.9, "aspect_ratio": "3:4", "upscaler": "relay", "relay_scale": 2},
                         {"megapixels": 4.27, "aspect_ratio": "16:9", "upscale": 1},
                         {"megapixels": 1.9, "aspect_ratio": "source"},
                         {"width": 1024, "height": 1536, "upscale": 1}]}
