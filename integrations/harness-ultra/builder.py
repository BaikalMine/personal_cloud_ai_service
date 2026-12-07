"""Full Lonecat/Krea2 Ultra graph adapter, independent of Gateway form policy."""
import copy
import json
import math
from pathlib import Path
from output_names import validate_output_name
from resolution import resolve as resolve_size, number, MAX_PIXELS, VOSR_REMOVED, upscaling, output_dimensions

ROOT = Path(__file__).resolve().parent
MODES = {"text": (0, 0), "references": (1, 4), "identity": (1, 2),
         "control": (1, 1), "inpaint": (2, 2), "outpaint": (1, 1)}
PRESETS = {
    "website": {"steps": 10, "step_swap": 6, "cfg": 2, "cfg_low": 1,
                "denoise": 1, "detail": .34, "speed_boost": False, "upscaler": "none"},
    "author": {"steps": 10, "step_swap": 6, "cfg": 2, "cfg_low": 1,
               "denoise": .95, "detail": .34, "speed_boost": True,
               "speed_boost_auto": True, "upscaler": "none"},
}
OPTIMIZER = {"goal": ("Quality", "Optimal", "Fast"),
             "attention": ("auto", "pytorch", "sage", "sage3", "flash", "xformers", "comfy_kitchen_int8"),
             "fp16_accumulation": ("auto", "on", "off"), "step_cache": ("auto", "on", "off")}


def load_options():
    return json.loads((ROOT / "graphs/options.json").read_text(encoding="utf-8-sig"))


def supported_options():
    return [option for option in load_options() if option["id"] != "4046"]


def settings_for(raw):
    if not isinstance(raw, dict) or set(raw) - {"enabled", "nodes"}:
        raise ValueError("settings must contain only enabled and nodes")
    options = {x["id"]: x for x in supported_options()}
    enabled = {x["id"]: False for x in options.values() if x["toggle"]}
    if not isinstance(raw.get("enabled", {}), dict):
        raise ValueError("settings.enabled must be an object")
    for key, value in raw.get("enabled", {}).items():
        if key == "4046":
            if value is False:
                continue  # An explicitly disabled legacy branch is already native-compatible.
            raise ValueError(VOSR_REMOVED)
        if key not in options or not options[key]["toggle"] or type(value) is not bool:
            raise ValueError("unknown processing branch")
        enabled[key] = value
    nodes = raw.get("nodes", {})
    if not isinstance(nodes, dict):
        raise ValueError("settings.nodes must be an object")
    for key, values in nodes.items():
        if key in ("4046", "4047"):
            raise ValueError(VOSR_REMOVED)
        if key not in options or not isinstance(values, dict):
            raise ValueError("unknown settings block")
        allowed = {f["name"]: f for f in options[key]["fields"]}
        for name, value in values.items():
            field = allowed.get(name)
            if not field:
                raise ValueError("unknown setting " + name)
            kind = field["type"]
            valid = False
            if kind == "COMBO":
                valid = any(type(value) is type(x) and value == x for x in field["choices"])
            elif kind in ("INT", "FLOAT"):
                valid = type(value) in (int, float) and math.isfinite(value)
                valid = valid and (kind != "INT" or value == int(value))
                valid = valid and (field.get("min") is None or value >= field["min"])
                valid = valid and (field.get("max") is None or value <= field["max"])
            elif kind == "BOOLEAN":
                valid = type(value) is bool
            elif kind == "STRING":
                valid = isinstance(value, str) and len(value) <= 8000 and "\0" not in value
            if not valid:
                raise ValueError("invalid setting " + name)
    return {"enabled": enabled, "nodes": copy.deepcopy(nodes)}


def normalize(request, uploads, catalog):
    allowed = {"prompt", "negative_prompt", "mode", "preset", "width", "height", "megapixels", "aspect_ratio", "match_source",
               "seed", "steps", "step_swap", "cfg", "cfg_low", "denoise", "sampler", "scheduler",
               "detail", "speed_boost", "speed_boost_auto", "grow_step", "upscale", "upscaler", "relay_scale", "relay_detail", "model", "images",
               "loras", "detailer_loras", "settings", "text_encoder", "vae", "optimizer", "output_name"}
    if not isinstance(request, dict) or set(request) - allowed:
        raise ValueError("unknown request field")
    p = copy.deepcopy(request)
    if "output_name" in p:
        validate_output_name(p["output_name"])
    preset = p.get("preset", "website")
    if not isinstance(preset, str) or preset not in PRESETS:
        raise ValueError("unknown workflow preset")
    p = {**PRESETS[preset], **p, "preset": preset}
    if "steps" in request and "step_swap" not in request:
        p["step_swap"] = min(p["steps"] - 1, max(1, round(p["steps"] * .6))) if type(p["steps"]) in (int, float) and math.isfinite(p["steps"]) else 6
    p["settings"] = settings_for(p.get("settings", {}))
    if "detail" not in request:
        p["detail"] = p["settings"]["nodes"].get("3907", {}).get("amount", p["detail"])
    for field in ("prompt", "negative_prompt"):
        value = p.get(field, "")
        if not isinstance(value, str) or len(value) > 16000 or "\0" in value:
            raise ValueError("invalid " + field)
        p[field] = value
    if not p["prompt"].strip():
        raise ValueError("prompt is required")
    p["mode"] = p.get("mode", "references" if uploads else "text")
    if p["mode"] not in MODES or not MODES[p["mode"]][0] <= len(uploads) <= MODES[p["mode"]][1]:
        raise ValueError("incorrect number of images for mode")
    for field in ("match_source", "speed_boost", "speed_boost_auto"):
        if field in p and type(p[field]) is not bool:
            raise ValueError(field + " must be boolean")
    p["resolution"] = resolve_size(request, uploads)
    p["width"], p["height"] = p["resolution"]["base"]["width"], p["resolution"]["base"]["height"]
    for name, default, low, high, integer in (
        ("seed", 42, 0, 2**53-1, True), ("steps", 10, 4, 40, True),
        ("step_swap", 6, 1, 39, True), ("cfg", 2, 1, 5, False),
        ("cfg_low", 1, 1, 3, False), ("denoise", 1, .05, 1, False),
        ("detail", .34, 0, 2, False), ("grow_step", 4, 1, 39, True)):
        p[name] = number(p.get(name, default), name, low, high, integer)
    p["upscaler"], p["upscale"], p["relay_detail"] = upscaling(request)
    p["relay_scale"] = p["upscale"] if p["upscaler"] == "relay" else None
    toggles = request.get("settings", {}).get("enabled", {})
    relay = p["upscaler"] == "relay"
    if "4150" in toggles and toggles["4150"] != relay:
        raise ValueError("settings.enabled.4150 conflicts with upscaler selection; select Relay with upscaler=relay")
    p["settings"]["enabled"]["4150"] = relay
    output_dimensions(p["width"], p["height"], p["upscale"])
    if p["upscaler"] == "relay":
        capabilities = catalog.get("capabilities", {})
        capability = capabilities.get("relay_vsr", {}) if isinstance(capabilities, dict) else {}
        if not isinstance(capability, dict) or capability.get("available") is not True or not isinstance(capability.get("ready_scales"), list) or p["upscale"] not in capability["ready_scales"]:
            raise ValueError("RelayVSR core/nodes and local model/VAE readiness were not confirmed by the broker")
    if p["step_swap"] >= p["steps"] or p.get("speed_boost", False) and not p.get("speed_boost_auto", False) and p["grow_step"] >= p["step_swap"]:
        raise ValueError("invalid pass/speed-boost step order")
    p["sampler"], p["scheduler"] = p.get("sampler", "euler"), p.get("scheduler", "simple")
    if p["sampler"] not in ("euler", "dpmpp_2m", "heun") or p["scheduler"] not in ("simple", "beta"):
        raise ValueError("unsupported sampler or scheduler")
    models = catalog["models"]
    model = next((m for m in models if m["name"] == p.get("model")), None)
    if p.get("model") and not model:
        raise ValueError("requested Krea2 model is unavailable")
    if not models:
        raise ValueError("no installed Krea2 models are available")
    p["assets"] = copy.deepcopy(model or next((m for m in models if "turbo" in m["name"].lower()), models[0]))
    for name, choices in (("text_encoder", "text_encoders"), ("vae", "vaes")):
        if name in request:
            if request[name] not in catalog.get("companions", {}).get(choices, []):
                raise ValueError("unavailable or incompatible " + name)
            p["assets"][name] = request[name]
    optimizer = p.get("optimizer", {})
    if not isinstance(optimizer, dict) or any(name not in OPTIMIZER or value not in OPTIMIZER[name] for name, value in optimizer.items()):
        raise ValueError("invalid optimizer setting")
    if p["mode"] in ("references", "identity") and optimizer.get("attention", "auto") in ("sage", "sage3"):
        raise ValueError("Krea2 image edit requires non-Sage attention; use pytorch or auto")
    p["optimizer"] = optimizer
    enabled = p["settings"]["enabled"]
    if enabled.get("3621") and len(uploads) < 4:
        raise ValueError("watermark transfer requires image 4")
    if enabled.get("3646") and not uploads:
        raise ValueError("color transfer requires a reference")
    if p["mode"] == "inpaint" and (enabled.get("3621") or enabled.get("3646")):
        raise ValueError("mask cannot be a color or watermark reference")
    if p["mode"] == "inpaint" and enabled.get("3681"):
        raise ValueError("inpaint mask cannot be used for background removal")
    for i, key in enumerate(("3680", "3681", "3682", "3683")):
        if enabled.get(key) and len(uploads) <= i:
            raise ValueError("background removal requires the corresponding image")
    for stack in ("loras", "detailer_loras"):
        loras = p.get(stack, [])
        if not isinstance(loras, list) or len(loras) > 8:
            raise ValueError("at most 8 LoRAs per stage are supported")
        names = set()
        for lora in loras:
            if not isinstance(lora, dict) or set(lora) - {"name", "strength", "clip_strength"} or lora.get("name") not in catalog["loras"]:
                raise ValueError("unknown LoRA")
            if lora["name"] in names:
                raise ValueError("duplicate LoRA in the same stage")
            names.add(lora["name"])
            lora["strength"] = number(lora.get("strength"), "LoRA strength", -2, 2)
            lora["clip_strength"] = number(lora.get("clip_strength", lora["strength"]), "LoRA clip strength", -2, 2)
        p[stack] = loras
    if len({x["name"] for x in p["loras"] + p["detailer_loras"]}) > 8:
        raise ValueError("at most 8 distinct LoRAs across both stages are supported")
    if p["detailer_loras"] and not any(enabled.get(key) for key in ("4013", "4014", "4015")):
        raise ValueError("detailer_loras require an enabled face, eye or hand detailer")
    return p


def outpaint_frame(width, height, settings):
    v = dict(left=10, right=10, top=0, bottom=0, angle=0, fit="expand", aspect="free", snap_to="16")
    v.update(settings["nodes"].get("3870", {}))
    angle = math.radians(v["angle"])
    c, s = abs(math.cos(angle)), abs(math.sin(angle))
    bw, bh = width*c+height*s, width*s+height*c
    if v["fit"] == "crop":
        k = min(width/bw, height/bh)
        margin = 0 if abs(v["angle"]/90-round(v["angle"]/90)) < 1e-9 else 2
        bw, bh = max(1, width*k-margin), max(1, height*k-margin)
    ow, oh = max(16, bw+(v["left"]+v["right"])*width/100), max(16, bh+(v["top"]+v["bottom"])*height/100)
    ratio = width/height if v["aspect"] == "original" else 0
    if ":" in v["aspect"]:
        a, b = v["aspect"].split(":")
        ratio = float(a)/float(b)
    if ratio:
        if ow/oh > ratio:
            delta = ow/ratio-oh
            v["bottom"] += delta/height*100
            oh += delta
        else:
            delta = oh*ratio-ow
            v["right"] += delta/width*100
            ow += delta
        if v["bottom"] > 400 or v["right"] > 400:
            raise ValueError("outpaint expansion exceeds profile")
    snap = max(1, int(v["snap_to"]))
    ow, oh = math.ceil(round(ow)/snap)*snap, math.ceil(round(oh)/snap)*snap
    if ow > 4096 or oh > 4096 or ow*oh > MAX_PIXELS:
        raise ValueError("expanded image exceeds the 4.27 MP memory profile")
    return v, (ow, oh)


def load_graph(mode):
    return json.loads((ROOT / "graphs" / (mode+".json")).read_text(encoding="utf-8-sig"))


def build(p, uploads, job_id):
    mode, count = p["mode"], len(uploads)
    if mode == "references":
        mode = "reference" if count == 1 else "references" + ("-"+str(count) if count < 4 else "")
    elif mode in ("identity", "control") and count > 1:
        mode += "-"+str(count)
    graph = load_graph(mode)
    if "4102" not in graph or "4105" not in graph:
        raise ValueError("V29.0.1 graph export is required; legacy graph IDs cannot be executed")
    settings = copy.deepcopy(p["settings"])
    def fields(key):
        return graph[key]["inputs"]
    def node(kind, **values):
        return {"class_type": kind, "inputs": values}
    for key, values in settings["nodes"].items():
        if key in graph:
            fields(key).update(values)
    if "3525" in graph:
        graph["3525"] = node("LCDepthAnythingV2", image=fields("3525")["image"], resolution=fields("3525")["resolution"], model="Depth Anything V2 Large (CC-BY-NC-4.0)", invert=False)
    fields("3857").update(model_file=p["assets"]["name"], text_encoder=p["assets"]["text_encoder"], vae=p["assets"]["vae"], speed_ups="Manual", torch_compile="off")
    fields("3857").update(p["optimizer"])
    fields("4105")["text"], fields("2910")["negative"] = p["prompt"], p["negative_prompt"]
    if "4114" in graph:
        fields("4114").update(text=p["prompt"], prompt=["2719", 0], weights="[]", block="never")
        fields("4114").pop("last_in", None)
        fields("4114").pop("lc_weighted_prompt_face", None)
    if "2909" in graph:
        fields("2909")["positive"] = p["prompt"]
    if "4096" in graph:
        fields("4096")["seed"] = p["seed"]
    if "4098" in graph:
        rows = json.loads(fields("4098")["rows"])
        for i, enabled in enumerate((settings["enabled"].get("3659", False), settings["enabled"].get("4096", False), settings["enabled"].get("4096", False))):
            rows[i]["value"] = enabled
        fields("4098")["rows"] = json.dumps(rows)
    fields("3761")["base_seed"] = p["seed"]
    fields("3760")["lora_rows"] = fields("4020")["lora_rows"] = "[]"
    fields("3481").update(custom_width=p["width"], custom_height=p["height"], aspect_ratio="custom", max_resolution=0,
                          resolution_source=False, divisible_by=16)
    fields("3014").update(total_steps=p["steps"], step_swap=p["step_swap"], cfg_1=p["cfg"], cfg_2=p["cfg_low"], denoise=p["denoise"], sampler_name=p["sampler"], scheduler=p["scheduler"])
    fields("3907")["amount"] = p["detail"]
    fields("3981").update(auto=p.get("speed_boost_auto", False) if p.get("speed_boost", False) else False,
                          grow_at_step=p["grow_step"] if p.get("speed_boost", False) else 0)
    for n in graph.values():
        for name in ("sampler_name", "scheduler", "base_scheduler"):
            if isinstance(n["inputs"].get(name), list):
                n["inputs"][name] = p["sampler"] if name == "sampler_name" else p["scheduler"]
        if n["class_type"] == "VAEEncode" and n["inputs"].get("vae") is None:
            n["inputs"]["vae"] = ["3857", 2]
    # Preserve both exported sockets, without ever executing the author's VOSR2 branch.
    if "4046" in graph:
        graph["4046"] = node("GatewayKreaProBypass", v0=fields("4046")["pipe"], v1=fields("4046")["image"])
    fields("4071").update(filename="result", path="harness-ultra/"+job_id, filename_prefix="Harness-Ultra", format="png", hash_resources=False, embed_workflow=False)
    if graph.get("4150", {}).get("class_type") != "LCRelayVSRUpscale":
        raise ValueError("RelayVSR is missing from the selected V29 graph export")
    fields("4071")["images"] = ["4150", 0]
    if p["upscaler"] == "relay":
        fields("4150").update(image=["3621", 0], source="image", upscale=f'{p["upscale"]:g}x', seed=p["seed"], detail=p["relay_detail"])
    else:
        graph["4150"] = node("GatewayKreaProBypass", v0=["3621", 0])
    for i, key in enumerate(("3489", "3535", "3556", "3566")):
        if key not in graph:
            continue
        if i < count:
            fields(key)["image"] = uploads[i]["name"]
        else:
            graph[key] = node("GatewayKreaProBypass")
    if count:
        for n in graph.values():
            for name, value in n["inputs"].items():
                if value == ["3489", 0]:
                    n["inputs"][name] = ["9600", 0]
        graph["9600"] = node("ImageScale", image=["3489", 0], upscale_method="lanczos", width=p["width"], height=p["height"], crop="center")
    if "3620" in graph:
        if settings["enabled"].get("3621"):
            fields("3620")["image"] = uploads[3]["name"]
        else:
            graph["3620"] = node("GatewayKreaProBypass")
    # Reference switches are frontend controls; API graphs must route from the admitted uploads.
    for key, use, background in (("4109", count > 0, "3680"), ("4106", count > 1 and p["mode"] != "inpaint", "3681"),
                                  ("4107", count > 2, "3682"), ("4108", count > 3, "3683")):
        if key in graph:
            rows = json.loads(fields(key)["rows"])
            rows[0]["value"] = use
            rows[2 if key == "4109" else 1]["value"] = bool(settings["enabled"].get(background))
            if key == "4109":
                rows[1]["value"] = False  # Canvas already resolved, never re-read source dimensions.
                rows[4]["value"] = use
            fields(key)["rows"] = json.dumps(rows)
    model, clip = ["4102", 0], ["3857", 1]
    for i, lora in enumerate(p["loras"]):
        key = str(9000+i)
        graph[key] = node("LoraLoader", model=model, clip=clip, lora_name=lora["name"], strength_model=lora["strength"], strength_clip=lora["clip_strength"])
        model, clip = [key, 0], [key, 1]
    fields("3760").update(model=model, clip=clip)
    model, clip = fields("4020")["model"], fields("4020")["clip"]
    for i, lora in enumerate(p["detailer_loras"]):
        key = str(9100+i)
        graph[key] = node("LoraLoader", model=model, clip=clip, lora_name=lora["name"], strength_model=lora["strength"], strength_clip=lora["clip_strength"])
        model, clip = [key, 0], [key, 1]
    fields("4020").update(model=model, clip=clip)
    if p["mode"] in ("inpaint", "outpaint"):
        # Browser TouchMask selections never override the API's explicit mask/canvas.
        if "4089" in graph:
            graph["4089"] = node("GatewayKreaProBypass", v0=["3481", 1])
        fields("3870").update(image=["3481", 1], block=False, keep_frame=False)
        fields("3878").update(steps=p["steps"], prompt=p["prompt"], seed=p["seed"])
        if p["mode"] == "inpaint":
            graph["9500"] = node("LoadImage", image=uploads[1]["name"])
            graph["9501"] = node("ImageScale", image=["9500", 0], upscale_method="nearest-exact", width=p["width"], height=p["height"], crop="disabled")
            graph["9502"] = node("ImageToMask", image=["9501", 0], channel="red")
            fields("3878").update(image=["3481", 1], mask=["9502", 0])
        else:
            frame, canvas = outpaint_frame(p["width"], p["height"], settings)
            output_dimensions(*canvas, p["upscale"])
            fields("3870").update(frame)
            fields("3878").update(image=["3870", 0], mask=["3870", 1])
    for option in supported_options():
        key = option["id"]
        if key == "4150" or not option["toggle"] or settings["enabled"].get(key) or key not in graph:
            continue
        original = fields(key)
        values = dict(v0=original.get("image"))
        if key in ("4013", "4014", "4015"):
            values = dict(v0=original.get("pipe"), v1=original.get("image"))
        if key.startswith("368"):
            values = dict(v0=original.get("image"), v2=original.get("image"))
        graph[key] = node("GatewayKreaProBypass", **values)
    if not settings["enabled"].get("4096"):
        # SkinMaster's second output is a mask, not a duplicate image.
        if "4096" in graph:
            original = fields("4096")
            graph["4096"] = node("GatewayKreaProBypass", v0=original.get("v0", original.get("image")))
        for item in graph.values():
            for name, value in list(item["inputs"].items()):
                if value == ["4096", 1]:
                    del item["inputs"][name]
    kept, visiting = {}, set()
    def visit(key):
        if key in visiting:
            raise ValueError("workflow cycle")
        if key in kept:
            return
        visiting.add(key)
        if key not in graph:
            raise ValueError("V29 graph export has a missing dependency: " + key)
        for value in graph[key]["inputs"].values():
            if isinstance(value, list) and len(value) == 2 and isinstance(value[0], str):
                visit(value[0])
        visiting.remove(key)
        kept[key] = graph[key]
    visit("4071")
    return kept
