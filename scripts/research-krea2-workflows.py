"""Fetch public workflow data for static analysis; never execute custom nodes."""
import hashlib
import io
import json
import re
import sys
import urllib.request
import urllib.error
import urllib.parse
import zipfile
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
OUTPUT = ROOT / "artifacts" / "krea2-quality-research-20261013"
LIMIT = 4 * 1024 * 1024
SOURCES = {
    "photoflow-v3": "https://civitai.com/api/download/models/3191312?fileId=3073145",
    "photoflow-v2": "https://civitai.com/api/download/models/3102245?fileId=2982055",
    "lonecat-v26-3": "https://civitai.com/api/download/models/3401757?fileId=3292499",
    "umeairt-v1": "https://civitai.com/api/download/models/3269117?fileId=3152899",
    "gmanski-v2": "https://www.gmanski.com/workflows/krea2.json",
    "official-turbo": "https://raw.githubusercontent.com/Comfy-Org/workflow_templates/main/templates/image_krea2_turbo_t2i.json",
    "official-int8": "https://raw.githubusercontent.com/Comfy-Org/workflow_templates/main/templates/image_krea2_turbo_t2i_int8.json",
}


def fetch(url, limit=LIMIT):
    request = urllib.request.Request(url, headers={"User-Agent": "AI-Gateway-workflow-research/1.0"})
    with urllib.request.urlopen(request, timeout=30) as response:
        data = response.read(limit + 1)
    if len(data) > limit:
        raise ValueError("Source exceeds workflow size limit")
    return data


def fetch_lonecat():
    # Reuse the model manager credential only at Civitai; never forward it to a CDN.
    settings = Path("C:/Users/AI-SERVER/AppData/Local/ComfyUI-LoRA-Manager/settings.json")
    key = json.loads(settings.read_text(encoding="utf-8"))["civitai_api_key"]
    if not isinstance(key, str) or not key.strip():
        raise ValueError("Civitai model manager credential is not configured")

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            return None

    opener = urllib.request.build_opener(NoRedirect())
    request = urllib.request.Request(SOURCES["lonecat-v26-3"], headers={
        "User-Agent": "AI-Gateway-workflow-research/1.0", "Authorization": f"Bearer {key.strip()}",
    })
    try:
        response = opener.open(request, timeout=30)
    except urllib.error.HTTPError as error:
        if error.code not in (301, 302, 303, 307, 308):
            raise ValueError(f"Authenticated Civitai download HTTP {error.code}") from None
        location = urllib.parse.urljoin(request.full_url, error.headers["Location"])
        parsed = urllib.parse.urlsplit(location)
        if parsed.scheme != "https" or parsed.username or parsed.password:
            raise ValueError("Invalid workflow CDN redirect")
        # Fresh request deliberately has no Authorization header.
        response = urllib.request.urlopen(urllib.request.Request(location, headers={
            "User-Agent": "AI-Gateway-workflow-research/1.0",
        }), timeout=30)
    with response:
        data = response.read(LIMIT + 1)
    if len(data) > LIMIT:
        raise ValueError("Workflow size limit exceeded")
    digest = hashlib.sha256(data).hexdigest()
    expected = "3ffa2d3c752892f95b2b586bccdf9fa8dd6ffe16d7a0809d7991bd075512c018"
    if digest != expected:
        raise ValueError("Downloaded workflow does not match Civitai version 3401757 SHA-256")
    document = json.loads(data)
    info = json.loads((OUTPUT / "object-info.json").read_text(encoding="utf-8"))
    (OUTPUT / "lonecat-v26-3-0.json").write_bytes(data)
    path = OUTPUT / "analysis.json"
    analysis = json.loads(path.read_text(encoding="utf-8"))
    summary = summarize(document, info)
    analysis["lonecat-v26-3"] = {"url": SOURCES["lonecat-v26-3"], "download_sha256": digest,
                                "hash_verified": True, "workflows": [{"file": "lonecat-v26-3-0.json", **summary}]}
    path.write_text(json.dumps(analysis, ensure_ascii=False, indent=2), encoding="utf-8")
    inventory = []
    for node in document["nodes"]:
        inventory.append({"id": node["id"], "type": node["type"], "title": node.get("title"),
                          "mode": node.get("mode"), "registered_backend": node["type"] in info,
                          "inputs": node.get("inputs", []), "outputs": node.get("outputs", [])})
    (OUTPUT / "lonecat-node-inventory.json").write_text(json.dumps(inventory, ensure_ascii=False, indent=2), encoding="utf-8")
    print(json.dumps({"source": "lonecat-v26-3", "hash_verified": True,
                      "nodes": summary["node_count"], "subgraphs": summary["subgraph_count"]}))


def check_lonecat_nodes():
    names = ("LCOptimizer", "LCSigmas", "LCDetailDaemon", "LCSpeedBoost",
             "LCVOSRUpscalePipe", "LCSmartInpaintPipe", "LCVisionLoader")
    availability = {}
    for name in names:
        availability[name] = name in json.loads(fetch(f"http://127.0.0.1:8188/object_info/{name}"))
    (OUTPUT / "lonecat-live-compatibility.json").write_text(json.dumps({
        "live_checked": availability, "gpu_requests_sent": 0, "production_changed": False,
    }, indent=2), encoding="utf-8")
    print(json.dumps(availability))


def graph_nodes(document, scope="root"):
    if isinstance(document.get("nodes"), list):
        for node in document["nodes"]:
            yield scope, node
    for graph in document.get("definitions", {}).get("subgraphs", []):
        yield from graph_nodes(graph, f"{scope}/{graph.get('name', graph.get('id'))}")


def summarize(document, classes):
    nodes = list(graph_nodes(document))
    key_nodes = []
    types = sorted({node.get("type", "") for _, node in nodes})
    for scope, node in nodes:
        kind = node.get("type", "")
        if re.search(r"Sampler|Schedul|VAE|UNET|CLIPLoader|Lora|Latent.*Scale|LatentUpscale|Image.*Scale|ModelSampling|Denois|Sharpen|Detailer|ColorTransfer", kind, re.I):
            widgets = node.get("widgets_values", [])
            key_nodes.append({"scope": scope, "id": node.get("id"), "type": kind,
                              "mode": node.get("mode"), "title": node.get("title"),
                              "widgets": widgets, "inputs": node.get("inputs", [])})
    notes = []
    for scope, node in nodes:
        if "note" in node.get("type", "").lower():
            for value in node.get("widgets_values", []):
                if isinstance(value, str):
                    notes.append({"scope": scope, "text": value[:16000]})
    return {"node_count": len(nodes), "root_node_count": len(document.get("nodes", [])),
            "subgraph_count": len(document.get("definitions", {}).get("subgraphs", [])),
            "types": types, "unregistered_types": [name for name in types if name not in classes],
            "key_nodes": key_nodes, "notes": notes}


def main():
    OUTPUT.mkdir(parents=True, exist_ok=True)
    info = json.loads(fetch("http://127.0.0.1:8188/object_info", 64 * 1024 * 1024))
    (OUTPUT / "object-info.json").write_text(json.dumps(info, ensure_ascii=False), encoding="utf-8")
    results = {}
    for label, url in SOURCES.items():
        try:
            data = fetch(url)
            digest = hashlib.sha256(data).hexdigest()
            if data.startswith(b"PK"):
                archive = zipfile.ZipFile(io.BytesIO(data))
                entries = [entry for entry in archive.infolist()
                           if entry.filename.lower().endswith(".json") and not entry.is_dir()]
                if len(entries) > 10 or sum(entry.file_size for entry in entries) > LIMIT:
                    raise ValueError("Archive contains too much workflow data")
                documents = [(entry.filename, json.loads(archive.read(entry))) for entry in entries]
            else:
                documents = [(label, json.loads(data))]
            summaries = []
            for index, (name, document) in enumerate(documents):
                filename = f"{label}-{index}.json"
                (OUTPUT / filename).write_text(json.dumps(document, ensure_ascii=False, indent=2), encoding="utf-8")
                summaries.append({"archive_entry": name, "file": filename, **summarize(document, info)})
            results[label] = {"url": url, "download_sha256": digest, "workflows": summaries}
            print(json.dumps({"source": label, "workflows": len(summaries),
                              "nodes": [item["node_count"] for item in summaries]}))
        except Exception as error:
            results[label] = {"url": url, "error": str(error)}
            print(json.dumps({"source": label, "error": str(error)}))
    (OUTPUT / "analysis.json").write_text(json.dumps(results, ensure_ascii=False, indent=2), encoding="utf-8")


def prepare_candidates():
    info = json.loads((OUTPUT / "object-info.json").read_text(encoding="utf-8"))
    models = info["UNETLoader"]["input"]["required"]["unet_name"][0]
    model = next(name for name in models if name.replace("\\", "/").endswith("/krea2TurboFP8_krea2TURBO.safetensors"))
    encoder = "qwen3vl_4b_bf16.safetensors"
    vae = "qwen_image_vae.safetensors"
    assert encoder in info["CLIPLoader"]["input"]["required"]["clip_name"][0]
    assert vae in info["VAELoader"]["input"]["required"]["vae_name"][0]
    prompt = (
        "An editorial photograph of an adult woman aged 35 wearing a navy cotton jacket "
        "over a white shirt, sitting at a wooden workbench in a bright ceramics studio. "
        "Both hands rest naturally beside a handmade ceramic cup. Natural skin texture, "
        "individual hair strands, fine woven fabric and subtle glaze imperfections. "
        "Soft side light from a large window, neutral color balance, realistic proportions, "
        "an uncluttered background, photographed at eye level with a 50mm lens."
    )

    def node(kind, **inputs):
        if kind in ("VAEDecodeTiled", "VAEEncodeTiled"):
            inputs.update(temporal_size=64, temporal_overlap=8)
        return {"class_type": kind, "inputs": inputs}

    def sampler(latent, steps=8, denoise=1):
        return node("KSampler", model=["1", 0], positive=["4", 0], negative=["5", 0],
                    latent_image=latent, seed=424242, steps=steps, cfg=1,
                    sampler_name="euler", scheduler="simple", denoise=denoise)

    prepared = []
    for variant in ("a-lowres-lanczos", "b-native-2mp", "c-pixel-refine", "d-latent-refine"):
        width, height = (1296, 1728) if variant == "b-native-2mp" else (864, 1152)
        graph = {
            "1": node("UNETLoader", unet_name=model, weight_dtype="default"),
            "2": node("CLIPLoader", clip_name=encoder, type="krea2", device="default"),
            "3": node("VAELoader", vae_name=vae),
            "4": node("CLIPTextEncode", text=prompt, clip=["2", 0]),
            "5": node("ConditioningZeroOut", conditioning=["4", 0]),
            "6": node("EmptyLatentImage", width=width, height=height, batch_size=1),
            "7": sampler(["6", 0]),
        }
        if variant == "b-native-2mp":
            graph["8"] = node("VAEDecodeTiled", samples=["7", 0], vae=["3", 0], tile_size=512, overlap=64)
            output = ["8", 0]
        elif variant == "d-latent-refine":
            graph["8"] = node("LatentUpscaleBy", samples=["7", 0], upscale_method="nearest-exact", scale_by=1.5)
            graph["9"] = sampler(["8", 0], steps=4, denoise=0.35)
            graph["10"] = node("VAEDecodeTiled", samples=["9", 0], vae=["3", 0], tile_size=512, overlap=64)
            output = ["10", 0]
        else:
            graph["8"] = node("VAEDecodeTiled", samples=["7", 0], vae=["3", 0], tile_size=512, overlap=64)
            graph["9"] = node("ImageScale", image=["8", 0], upscale_method="lanczos", width=1296, height=1728, crop="disabled")
            output = ["9", 0]
            if variant == "c-pixel-refine":
                graph["10"] = node("VAEEncodeTiled", pixels=["9", 0], vae=["3", 0], tile_size=512, overlap=64)
                graph["11"] = sampler(["10", 0], steps=5, denoise=0.20)
                graph["12"] = node("VAEDecodeTiled", samples=["11", 0], vae=["3", 0], tile_size=512, overlap=64)
                output = ["12", 0]
        graph["20"] = node("SaveImage", images=output, filename_prefix=f"AI-Gateway-Krea2-Research/{variant}")
        validate_candidate(graph, info)
        (OUTPUT / f"candidate-{variant}.api.json").write_text(json.dumps(graph, ensure_ascii=False, indent=2), encoding="utf-8")
        prepared.append({"id": variant, "nodes": len(graph), "static_schema_valid": True,
                         "output": [1296, 1728], "gpu_tested": False})
    (OUTPUT / "candidate-verification.json").write_text(json.dumps({
        "model": model, "encoder": encoder, "vae": vae, "seed": 424242,
        "candidates": prepared, "production_changed": False, "gpu_requests_sent": 0,
        "note": "Static schemas are not ComfyUI prompt admission or proof of visual quality.",
    }, indent=2), encoding="utf-8")
    print(json.dumps({"prepared": len(prepared), "static_schema_valid": True, "gpu_requests_sent": 0}))


def validate_candidate(graph, info):
    for identifier, item in graph.items():
        definition = info[item["class_type"]]
        required = definition["input"].get("required", {})
        optional = definition["input"].get("optional", {})
        assert set(required).issubset(item["inputs"]), (identifier, "missing inputs")
        assert set(item["inputs"]).issubset(set(required) | set(optional)), (identifier, "unknown inputs")
        for key, value in item["inputs"].items():
            schema = (required | optional)[key]
            if isinstance(value, list):
                assert len(value) == 2 and value[0] in graph, (identifier, key, "invalid link")
                outputs = info[graph[value[0]]["class_type"]]["output"]
                assert 0 <= value[1] < len(outputs), (identifier, key, "invalid output")
                assert outputs[value[1]] == schema[0], (identifier, key, "incompatible types")
            elif isinstance(schema[0], list):
                assert value in schema[0], (identifier, key, "invalid enum")
            elif len(schema) > 1 and isinstance(schema[1], dict) and isinstance(value, (int, float)):
                assert schema[1].get("min", value) <= value <= schema[1].get("max", value), (identifier, key, "out of range")


if __name__ == "__main__":
    if "--lonecat" in sys.argv:
        fetch_lonecat()
    elif "--check-lonecat-nodes" in sys.argv:
        check_lonecat_nodes()
    elif "--prepare-candidates" in sys.argv:
        prepare_candidates()
    else:
        main()
