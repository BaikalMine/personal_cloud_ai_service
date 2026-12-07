"""Gateway adapter for a pinned, GPL-3.0 MiniMax AV continuation sampler."""

import re
import shutil
from pathlib import Path

import folder_paths
from comfy_api.latest import ComfyExtension, io

from .vendor.nodes import MiniMaxH3LongReferenceSampler


class GatewayMiniMaxH3LongReferenceSampler(MiniMaxH3LongReferenceSampler):
    @classmethod
    def define_schema(cls):
        schema = super().define_schema()
        schema.is_output_node = True
        schema.inputs.append(io.Combo.Input("transition_mode", options=["continuous", "cinematic"], default="continuous", optional=True))
        return schema

    @classmethod
    def execute(cls, **kwargs):
        cache_name = kwargs.get("cache_name", "")
        if not re.fullmatch(r"gateway-minimax-long/[a-f0-9]{24,64}", cache_name):
            raise ValueError("Long video requires a Gateway-owned job directory")
        length = int(kwargs.get("length", 0))
        if length < 720 or length > 7200 or length % 360:
            raise ValueError("Long video requires 2-20 parts of exactly 15 seconds")
        if kwargs.get("resume") or kwargs.get("initial_latent") is not None or kwargs.get("reroll_from_segment", -1) != -1:
            raise ValueError("Cross-job continuation is not exposed by this Gateway adapter")
        output_root = Path(folder_paths.get_output_directory()).resolve()
        project = (output_root / cache_name).resolve()
        if not project.is_relative_to(output_root / "gateway-minimax-long") or project.exists():
            raise ValueError("Long video directory is not new or is outside the job namespace")
        required_bytes = 2 * 1024**3 + int(kwargs["width"]) * int(kwargs["height"]) * length
        if shutil.disk_usage(output_root).free < required_bytes:
            raise ValueError("Not enough free disk space for long-video checkpoints and MP4")
        try:
            return super().execute(**kwargs)
        finally:
            # Checkpoints are temporary in the service; the final MP4 uses normal
            # Gateway retention. Never recursively remove or follow linked paths.
            for name, extension in (("latents", "safetensors"), ("prompts", "txt")):
                directory = project / name
                if directory.is_dir() and not directory.is_symlink() and directory.resolve().is_relative_to(project):
                    for path in directory.iterdir():
                        if re.fullmatch(r"segment_\d{4}\." + extension, path.name) and not path.is_symlink() and path.is_file():
                            path.unlink()
                    if not any(directory.iterdir()):
                        directory.rmdir()
            manifest = project / "manifest.json"
            if manifest.is_file() and not manifest.is_symlink():
                manifest.unlink()
            if project.is_dir() and not any(project.iterdir()):
                project.rmdir()


class GatewayMiniMaxLongExtension(ComfyExtension):
    async def get_node_list(self):
        return [GatewayMiniMaxH3LongReferenceSampler]


async def comfy_entrypoint():
    return GatewayMiniMaxLongExtension()
