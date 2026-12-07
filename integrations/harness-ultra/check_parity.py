"""Compare the independent builder to the Gateway's neutral exported fixture."""
import json
import copy
import sys
from pathlib import Path

from builder import build, normalize


def fixture_prompt(graph):
    # Read either fixture generation without rewriting IDs or masking real deltas.
    key = "4105" if "4105" in graph else "1302"
    value = graph.get(key, {}).get("inputs", {}).get("text")
    if not isinstance(value, str) or not value.strip():
        raise ValueError("parity fixture needs literal prompt text at 4105 (V29) or 1302 (legacy)")
    return value


def comparable_graph(graph):
    graph = copy.deepcopy(graph)
    for item in graph.values():
        item.pop("_meta", None)
        if item["class_type"] == "LCControlPanel" and isinstance(item["inputs"].get("rows"), str):
            item["inputs"]["rows"] = json.loads(item["inputs"]["rows"])
    for name in ("path", "filename", "filename_prefix", "embed_workflow"):
        graph["4071"]["inputs"].pop(name, None)
    return graph


def differing_nodes(website, harness):
    website, harness = comparable_graph(website), comparable_graph(harness)
    # JSON encoding keeps booleans distinct from numerically equal 0/1 values.
    encoded = lambda value: json.dumps(value, sort_keys=True, separators=(",", ":"))
    return sorted(key for key in website.keys() | harness.keys() if encoded(website.get(key)) != encoded(harness.get(key)))


def compare(path):
    website = json.loads(Path(path).read_text(encoding="utf-8-sig"))
    assets = website["3857"]["inputs"]
    catalog = {"models": [{"name": assets["model_file"], "text_encoder": assets["text_encoder"], "vae": assets["vae"]}], "loras": []}
    request = {"prompt": fixture_prompt(website), "negative_prompt": website["2910"]["inputs"]["negative"],
               "width": 512, "height": 512, "seed": 42, "preset": "website"}
    harness = build(normalize(request, [], catalog), [], "10000000-0000-4000-8000-000000000001")
    differing = differing_nodes(website, harness)
    if differing:
        raise AssertionError("Pixel-affecting graph mismatch: " + ", ".join(differing))
    print(json.dumps({"pixel_graphs_equal": True, "reachable_nodes": len(harness), "fixture": "neutral ceramic vase"}))


if __name__ == "__main__":
    compare(sys.argv[1])
