"""Optional observer for Gateway's quick generation status, with no GPU hooks."""

from pathlib import Path

from server import PromptServer

from .generation_progress import install_generation_progress


NODE_CLASS_MAPPINGS = {}
NODE_DISPLAY_NAME_MAPPINGS = {}

install_generation_progress(PromptServer.instance, Path(__file__).with_name("progress.key").read_text(encoding="ascii").strip())
