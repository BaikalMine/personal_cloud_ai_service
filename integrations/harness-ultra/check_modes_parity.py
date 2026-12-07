"""Compare independent real graph builders using synthetic, non-user fixtures."""
import json
import sys
from pathlib import Path
from builder import build, normalize
from check_parity import differing_nodes, fixture_prompt


def compare_case(case):
    website = case["graph"]
    assets = website["3857"]["inputs"]
    loras = case.get("loras", [])
    catalog = {"models": [{"name": assets["model_file"], "text_encoder": assets["text_encoder"], "vae": assets["vae"]}], "loras": [item["name"] for item in loras]}
    uploads = case.get("uploads", [{"id": f"20000000-0000-4000-8000-{i:012d}", "name": f"ref{i}.png", "width": 512, "height": 512} for i in range(1, case["images"]+1)])
    request = {"prompt": fixture_prompt(website), "negative_prompt": website["2910"]["inputs"]["negative"],
               "width": case.get("width", 512), "height": case.get("height", 512), "loras": loras,
               "seed": case.get("seed", 42), "preset": "website", "mode": case["mode"]}
    if case.get("upscaler"):
        request["upscaler"] = case["upscaler"]
    if request.get("upscaler") == "relay":
        request["relay_scale"] = case.get("relay_scale", 2)
        # Offline synthetic fixture attestation only, never a runtime readiness probe.
        catalog["capabilities"] = {"relay_vsr": {"available": True, "ready_scales": [2, 4]}}
    elif "upscale" in case:
        request["upscale"] = case["upscale"]
    if "settings" in case:
        request["settings"] = json.loads(case["settings"]) if isinstance(case["settings"], str) else case["settings"]
    harness = build(normalize(request, uploads, catalog), uploads, "10000000-0000-4000-8000-000000000001")
    differing = differing_nodes(website, harness)
    return {"equal": not differing, "differing_nodes": differing, "website_nodes": len(website), "harness_nodes": len(harness)}


if __name__ == "__main__":
    fixtures = json.loads(Path(sys.argv[1]).read_text(encoding="utf-8-sig"))
    results = {name: compare_case(case) for name, case in fixtures.items()}
    print(json.dumps(results, sort_keys=True))
    if any(not value["equal"] for value in results.values()):
        sys.exit(1)
