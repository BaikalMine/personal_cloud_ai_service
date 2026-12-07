"""Expose the provisioned video encoder to MiniMax in this ComfyUI process."""

import logging
import os
import shutil
from pathlib import Path


if os.name == "nt" and not shutil.which("ffmpeg"):
    bin_dir = Path(__file__).resolve().parent.parent / "ComfyUI-DLSS5-Enhancer" / "ffmpeg" / "bin"
    if (bin_dir / "ffmpeg.exe").is_file() and (bin_dir / "ffprobe.exe").is_file():
        os.environ["PATH"] = os.pathsep.join((str(bin_dir), os.environ.get("PATH", "")))
        logging.info("MiniMax video: using the installed RTX video FFmpeg tools.")
