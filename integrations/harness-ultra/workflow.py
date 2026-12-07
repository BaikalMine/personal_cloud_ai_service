"""Discoverable workflow documentation and side-effect-free execution reports."""
import hashlib
import json

from builder import ROOT, MODES, PRESETS, OPTIMIZER, supported_options
import resolution

SECTIONS = {
    "references": ["3538", "3513", "3539", "3680", "3681", "3682", "3683", "3518", "3517"],
    "sampling": ["2719", "4102", "3927", "3907", "3014"],
    "detailers": ["4013", "4014", "4015", "4019", "4016", "4017", "4018", "4150"],
    "skin": ["3659", "3662", "4096", "3995"],
    "lighting": ["3698", "3800", "3801", "3634", "3645", "3643", "3642", "3641", "3646"],
    "film": ["3631", "3632", "3636", "3624", "3629", "3773", "3774", "3832"],
    "frame": ["3623", "3622", "3621", "3870", "3878", "4089"],
}


def documentation(query=None):
    query = query or {}
    if not isinstance(query, dict) or set(query) - {"section", "node_ids"}:
        raise ValueError("workflow lookup accepts section or node_ids")
    section, ids = query.get("section", "overview"), query.get("node_ids")
    if not isinstance(section, str) or section not in {"overview", "resolution", "all", *SECTIONS}:
        raise ValueError("unknown workflow section")
    options = supported_options()
    if ids is not None:
        if set(query) != {"node_ids"} or not isinstance(ids, list) or not 1 <= len(ids) <= 8 or any(not isinstance(key, str) or key not in {x["id"] for x in options} for key in ids):
            raise ValueError("choose 1-8 documented node IDs")
    elif section not in ("overview", "resolution"):
        ids = [x["id"] for x in options] if section == "all" else SECTIONS[section]
    result = {
        "workflow": "Lonecat Krea2 Pro Grade v29.0.1", "adapter_version": "full.4",
        "source_ui_nodes": 334, "settings_blocks": len(options),
        "typed_controls": sum(len(x["fields"]) for x in options),
        "sections": SECTIONS, "presets": PRESETS, "optimizer": OPTIMIZER, "resolution": resolution.documentation(),
        "modes": {name: {"min_images": limits[0], "max_images": limits[1]} for name, limits in MODES.items()},
        "manual": "/workspace/services/krea-ultra/WORKFLOW.md",
        "source_workflow": "/workspace/services/krea-ultra/reference/Lonecat-v29.0.1.workflow.json",
        "author_notes": "/workspace/services/krea-ultra/reference/author-notes.md",
        "node_inventory": "/workspace/services/krea-ultra/reference/node-inventory.json",
        "prompt_guide": "Use action=prompt_guide for the shared live website instructions; this manual covers execution, not a duplicate prompt guide.",
        "important": [
            "334 UI nodes include notes, reroutes, switches and previews. Only dependencies of final output 4071 execute. Disabled branches are explicit pass-throughs, not missing stages.",
            "Native output (upscaler=none) is the default. Only explicit upscaler=relay enables scaling. Relay uses 2x or 4x and requires broker-confirmed core and local assets.",
            "website preset matches the website sampling defaults; model, seed, companion assets, LoRA stacks and all processing toggles must also match for a fair comparison.",
            "Changing steps does not automatically improve Turbo output. When step_swap is omitted it follows 60% of total steps; an explicit split is preserved.",
            "Detail Daemon, film grain, skin texture and realism LoRAs can each add texture. Diagnose at upscale=1 with no added effects/LoRAs, then change one stage at a time.",
            "Read the relevant section before enabling optional processing. Inpaint image 2 is a white-edit/black-preserve mask, not a second semantic reference.",
            "plan performs no generation, GPU acquisition or model unload. It returns resolved settings, active/bypassed branches and warnings.",
        ],
    }
    if ids is not None:
        result["blocks"] = [x for x in options if x["id"] in ids]
    return result


def report(p, graph):
    options = supported_options()
    active = [dict(id=x["id"], label=x["label"]) for x in options
              if x["id"] in graph and graph[x["id"]]["class_type"] != "GatewayKreaProBypass"]
    bypassed = [dict(id=x["id"], label=x["label"]) for x in options
                if x["toggle"] and (x["id"] not in graph or graph[x["id"]]["class_type"] == "GatewayKreaProBypass")]
    warnings = list(p["resolution"]["warnings"])
    for key in set(p["settings"]["nodes"]) | {key for key, on in p["settings"]["enabled"].items() if on}:
        if key not in graph or graph[key]["class_type"] == "GatewayKreaProBypass":
            warnings.append("Settings block " + key + " is not active in the selected mode/branch.")
    if p["steps"] > 12:
        warnings.append("This is a Turbo workflow. More than 12 steps is experimental; retain a clean 10-step control before increasing steps/detail.")
    if p["steps"] > 12 and p["step_swap"] < p["steps"] * .4:
        warnings.append("The explicit split leaves most steps in the detail pass; it can overemphasize texture.")
    if p["detail"] > .5:
        warnings.append("High Detail Daemon amount can emphasize grain/pores. Compare 0 or 0.34 before adding more detail.")
    if p["cfg"] == 1:
        warnings.append("First-pass CFG=1 does not provide normal positive-vs-negative guidance; negative_prompt may have no effect.")
    if len(p["loras"]) > 2:
        warnings.append("Several base LoRAs are stacked. Compare an unmodified model before attributing noise or identity changes to the workflow.")
    for key in ("3629", "4096", "3995", "3773"):
        if key in graph and graph[key]["class_type"] != "GatewayKreaProBypass":
            warnings.append("Texture/grain-producing effect " + key + " is enabled; it is intentional processing, not a denoising fix.")
    if p["optimizer"].get("step_cache") == "on" or p["optimizer"].get("fp16_accumulation") == "on":
        warnings.append("Approximate optimizer math/cache is enabled. Disable it for quality comparisons.")
    relay = graph.get("4150", {}).get("class_type") == "LCRelayVSRUpscale"
    upscaler = "relay" if relay else "none"
    upscale = p["upscale"] if relay else 1
    if relay:
        warnings.append("Relay adds synthesized detail after post-processing. Compare against native output; its detail setting is not denoise and quality is not guaranteed.")
    dimensions = resolution.dimensions(p["width"], p["height"])
    changes_canvas = p["mode"] == "outpaint" or graph.get("3623", {}).get("class_type") == "LCImageCrop"
    expected = None if changes_canvas else resolution.output_dimensions(p["width"], p["height"], upscale)
    if changes_canvas:
        warnings.append("Crop/outpaint changes the output canvas. Report actual saved PNG dimensions; do not promise base size times upscale.")
    fingerprint = hashlib.sha256(json.dumps(graph, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    return {"state": "planned", "gpu_acquired": False, "preset": p["preset"], "mode": p["mode"],
            "assets": p["assets"], "base": dimensions, "upscale": upscale, "upscaler": upscaler,
            "relay_scale": upscale if relay else None,
            "relay_detail": p["relay_detail"] if relay else None,
            "resolution": p["resolution"], "expected_output": expected,
            "sampling": {k: p[k] for k in ("seed", "steps", "step_swap", "cfg", "cfg_low", "denoise", "sampler", "scheduler", "detail", "speed_boost", "grow_step")},
            "optimizer": graph["3857"]["inputs"], "loras": p["loras"], "detailer_loras": p["detailer_loras"],
            "active_blocks": active, "bypassed_blocks": bypassed, "warnings": warnings,
            "reachable_nodes": len(graph), "graph_sha256": fingerprint}
