"""MOSS T2I, matching the website graph; GPU ownership stays in Service/Broker."""
import secrets
from output_names import validate_output_name
from resolution import SIZE_FIELDS, dimensions, number, resolve, ASPECT_PRESETS

UPSCALE_MODEL = "seedvr2_ema_7b_sharp_fp8_e4m3fn_mixed_block35_fp16.safetensors"
UPSCALE_VAE = "ema_vae_fp16.safetensors"
FIELDS = SIZE_FIELDS | {"pipeline", "prompt", "negative_prompt", "model", "mode", "images", "seed", "steps", "cfg", "sampler", "scheduler", "loras", "seedvr2", "upscale_resolution", "output_name"}


def size(request):
    values = {key: request[key] for key in SIZE_FIELDS if key in request}
    if "width" not in values and "height" not in values:
        values.setdefault("megapixels", 1)
        values.setdefault("aspect_ratio", "1:1")
    if "megapixels" in values:
        number(values["megapixels"], "megapixels", .25, 4)
    result = resolve(values, [])
    if result["base"]["width"] * result["base"]["height"] > 4 * 1024 * 1024:
        raise ValueError("MOSS base canvas exceeds 4 MP")
    return result


def resolution(request, uploads=()):
    if not isinstance(request, dict) or set(request) - SIZE_FIELDS - {"pipeline", "images", "seedvr2", "upscale_resolution"}:
        raise ValueError("MOSS resolution accepts size fields, seedvr2 and upscale_resolution only")
    if uploads or request.get("images"):
        raise ValueError("MOSS T2I does not accept reference images")
    result = size(request)
    seedvr2 = request.get("seedvr2", False)
    if type(seedvr2) is not bool:
        raise ValueError("seedvr2 must be boolean")
    target = number(request.get("upscale_resolution", 2560), "upscale_resolution", 512, 4096, True)
    if target % 64:
        raise ValueError("upscale_resolution must be a multiple of 64")
    return {"state": "resolved", "gpu_acquired": False, **result, "seedvr2": seedvr2,
            "upscale_resolution": target, "expected_output": None if seedvr2 else result["base"],
            "output_note": "SeedVR2 output is aspect-preserving and aligned by the upscaler; read actual saved PNG dimensions." if seedvr2 else "Native generation canvas; no generative upscaling."}


def normalize(request, uploads, catalog):
    if not isinstance(request, dict) or set(request) - FIELDS or request.get("pipeline", "moss") != "moss":
        raise ValueError("unknown MOSS request fields or pipeline")
    output_name = {"output_name": validate_output_name(request["output_name"])} if "output_name" in request else {}
    if request.get("mode", "text") != "text" or uploads or request.get("images"):
        raise ValueError("MOSS supports text-to-image only; use Krea2/Flux/Qwen for editing")
    prompt, negative = request.get("prompt"), request.get("negative_prompt", "")
    if not isinstance(prompt, str) or not prompt.strip() or len(prompt) > 32000 or not isinstance(negative, str) or len(negative) > 16000:
        raise ValueError("a nonempty prompt and a text negative_prompt are required")
    models = catalog.get("models", [])
    model = next((model for model in models if model["name"] == request.get("model")), None)
    if model is None:
        raise ValueError("choose an installed MOSS model from catalog")
    resolved = resolution({key: value for key, value in request.items() if key in SIZE_FIELDS | {"images", "seedvr2", "upscale_resolution"}}, uploads)
    if resolved["seedvr2"] and not catalog.get("seedvr2_available"):
        raise ValueError("installed SeedVR2 models or nodes are unavailable")
    loras = request.get("loras", [])
    if not isinstance(loras, list) or len(loras) > 8:
        raise ValueError("MOSS accepts up to eight LoRAs")
    seen = set()
    for lora in loras:
        if not isinstance(lora, dict) or set(lora) != {"name", "strength"} or lora["name"] not in catalog.get("loras", []) or lora["name"] in seen:
            raise ValueError("use distinct installed MOSS model-only LoRAs with explicit strength")
        number(lora["strength"], "LoRA strength", -10, 10)
        seen.add(lora["name"])
    sampler, scheduler = request.get("sampler", "euler"), request.get("scheduler", "simple")
    if sampler not in catalog.get("samplers", ["euler"]) or scheduler not in catalog.get("schedulers", ["simple"]):
        raise ValueError("choose sampler and scheduler from MOSS catalog")
    return {**output_name, "pipeline": "moss", "mode": "text", "prompt": prompt, "negative_prompt": negative,
            "model": model["name"], "text_encoder": model["text_encoder"], "vae": model["vae"],
            **resolved["base"], "resolution": resolved,
            "seed": number(request.get("seed", secrets.randbelow(2**53)), "seed", 0, 2**53-1, True),
            "steps": number(request.get("steps", 30), "steps", 1, 100, True),
            "cfg": number(request.get("cfg", 3), "cfg", 1, 20), "sampler": sampler, "scheduler": scheduler,
            "seedvr2": resolved["seedvr2"], "upscale_resolution": resolved["upscale_resolution"],
            "loras": loras, "detailer_loras": []}


def build(plan, uploads, job_id):
    graph = {}
    def add(key, kind, **inputs):
        graph[key] = {"class_type": kind, "inputs": inputs}
    add("32", "UNETLoader", unet_name=plan["model"], weight_dtype="default")
    add("34", "CLIPLoader", clip_name=plan["text_encoder"], type="moss_image", device="default")
    add("15", "VAELoader", vae_name=plan["vae"])
    model = ["32", 0]
    for index, lora in enumerate(plan["loras"], 1):
        if not lora["strength"]:
            continue
        key = "moss_lora_" + str(index)
        add(key, "LoraLoaderModelOnly", model=model, lora_name=lora["name"], strength_model=lora["strength"])
        model = [key, 0]
    add("positive", "CLIPTextEncode", clip=["34", 0], text=plan["prompt"])
    add("3", "CLIPTextEncode", clip=["34", 0], text=plan["negative_prompt"])
    add("126", "EmptyFlux2LatentImage", width=plan["width"], height=plan["height"], batch_size=1)
    add("4", "KSampler", model=model, positive=["positive", 0], negative=["3", 0], latent_image=["126", 0], seed=plan["seed"], steps=plan["steps"], cfg=plan["cfg"], sampler_name=plan["sampler"], scheduler=plan["scheduler"], denoise=1)
    add("6", "VAEDecode", samples=["4", 0], vae=["15", 0])
    image = ["6", 0]
    if plan["seedvr2"]:
        add("56", "SeedVR2LoadDiTModel", model=UPSCALE_MODEL, device="cuda:0", blocks_to_swap=36, swap_io_components=False, offload_device="cpu", cache_model=False, attention_mode="sageattn_2")
        add("51", "SeedVR2LoadVAEModel", model=UPSCALE_VAE, device="cuda:0", encode_tiled=True, encode_tile_size=1024, encode_tile_overlap=128, decode_tiled=True, decode_tile_size=1024, decode_tile_overlap=128, tile_debug="false", offload_device="cpu", cache_model=False)
        add("50", "SeedVR2VideoUpscaler", image=image, dit=["56", 0], vae=["51", 0], seed=plan["seed"], resolution=plan["upscale_resolution"], max_resolution=plan["upscale_resolution"], batch_size=1, uniform_batch_size=False, color_correction="lab", temporal_overlap=0, prepend_frames=0, input_noise_scale=0, latent_noise_scale=0, offload_device="cpu", enable_debug=False)
        image = ["50", 0]
    add("4071", "SaveImage", images=image, filename_prefix="harness-ultra/" + job_id + "/Harness-MOSS")
    return graph


def report(plan, graph):
    return {"workflow": "moss-image", "mode": "text", "gpu_acquired": False, "reachable_nodes": len(graph),
            "model": plan["model"], "base": dimensions(plan["width"], plan["height"]), "resolution": plan["resolution"],
            "seed": plan["seed"], "steps": plan["steps"], "cfg": plan["cfg"], "sampler": plan["sampler"], "scheduler": plan["scheduler"],
            "negative_prompt_supported": True, "seedvr2": plan["seedvr2"], "loras": plan["loras"], "warnings": plan["resolution"]["warnings"]}


def documentation(query=None):
    if query is not None and (not isinstance(query, dict) or set(query) - {"section"} or query.get("section", "overview") not in ("overview", "resolution", "sampling", "all")):
        raise ValueError("MOSS workflow sections: overview, resolution, sampling, all")
    return {"workflow": "moss-image", "mode": "text", "source": "MOSS Image T2I; same graph as website",
            "defaults": {"megapixels": 1, "aspect_ratio": "1:1", "steps": 30, "cfg": 3, "sampler": "euler", "scheduler": "simple", "denoise": 1, "seedvr2": False},
            "size": {"minimum_megapixels": .25, "maximum_megapixels": 4, "alignment": 16, "minimum_side": 256, "maximum_side": 4096, "megapixel_pixels": 1024*1024, "aspect_presets": ASPECT_PRESETS},
            "request_fields": sorted(FIELDS - {"pipeline", "images"}),
            "loras": "Model-only adapters, verified_moss metadata required; entries {name,strength}, range -10..10. No CLIP strength or Krea2 adapters.",
            "seedvr2": {"default": False, "upscale_resolution": "512..4096, multiple of 64, default 2560", "note": "Optional generative reconstruction may redraw texture. Report actual PNG dimensions, not an invented output estimate."},
            "rules": ["Generate from text only; reference/edit/inpaint modes are not this workflow.", "Use megapixels + aspect_ratio OR exact width + height, never both.", "Keep positive caption and negative prompt separate; exact visible text stays in its original language.", "Read the live shared Prompt Assistant guide. Host paths, model companions and GPU handoff are service-managed."]}
