"""Local-only resources and typed bypasses for the pinned Lonecat graph."""

import copy
import json
from pathlib import Path

import folder_paths
import nodes


def missing_assets():
    manifest = json.loads((Path(__file__).parent / "assets.json").read_text("utf-8"))
    root = Path(folder_paths.models_dir).resolve()
    missing = []
    for item in manifest:
        target = (root / item["relative"]).resolve()
        if not target.is_relative_to(root) or not target.is_file() or target.stat().st_size != item["size"]:
            missing.append(item["relative"])
    return missing


class GatewayKreaProOptimizer:
    RETURN_TYPES = ("MODEL", "CLIP", "VAE", "STRING")
    FUNCTION = "run"
    CATEGORY = "AI Gateway/Krea2"

    @classmethod
    def INPUT_TYPES(cls):
        optimizer = nodes.NODE_CLASS_MAPPINGS.get("LCOptimizer")
        if optimizer is None:
            return {"required": {"assets": (["LC123 missing"],)}}
        fields = copy.deepcopy(optimizer.INPUT_TYPES())
        fields["required"]["assets"] = (["missing assets" if missing_assets() else "ready"],)
        for field, folder in [("model_file", "diffusion_models"), ("text_encoder", "text_encoders"), ("vae", "vae")]:
            fields["required"][field] = (folder_paths.get_filename_list(folder),)
        return fields

    def run(self, assets, model_file, text_encoder, vae, **kwargs):
        missing = missing_assets()
        if assets != "ready" or missing:
            raise RuntimeError("Krea2 Pro resources unavailable: " + ", ".join(missing))
        for name, folder in [(model_file, "diffusion_models"), (text_encoder, "text_encoders"), (vae, "vae")]:
            if name not in folder_paths.get_filename_list(folder):
                raise ValueError("Krea2 Pro requires an installed local resource")
        optimizer = nodes.NODE_CLASS_MAPPINGS["LCOptimizer"]()
        return optimizer.run(model_file=model_file, text_encoder=text_encoder, vae=vae, **kwargs)


class GatewayKreaProBypass:
    RETURN_TYPES = ("*",) * 32
    FUNCTION = "run"
    CATEGORY = "AI Gateway/Krea2"

    @classmethod
    def INPUT_TYPES(cls):
        return {"required": {}, "optional": {f"v{i}": ("*",) for i in range(32)}}

    def run(self, **kwargs):
        return tuple(kwargs.get(f"v{i}") for i in range(32))


NODE_CLASS_MAPPINGS = {
    "GatewayKreaProOptimizer": GatewayKreaProOptimizer,
    "GatewayKreaProBypass": GatewayKreaProBypass,
}
