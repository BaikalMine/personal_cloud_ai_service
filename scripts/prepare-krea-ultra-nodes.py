"""Vendor the pinned MIT-licensed sampling core, without installing dependencies."""
import ast
import hashlib
import json
import urllib.request
from pathlib import Path

REVISION = "6be1ab3fc8f14e6cf69f9d1eedc8567ac11cdc57"
FILES = ("LICENSE", "lc_sigmas.py", "lc_sigma_curve.py", "lc_detail_daemon.py", "lc_speed_boost.py", "lc_sampler_configure.py")
ROOT = Path(__file__).resolve().parents[1] / "integrations/comfy/krea2-ultra/vendor"


def main():
    ROOT.mkdir(parents=True, exist_ok=True)
    manifest = {"repository": "https://github.com/lonecatone23/ComfyUI_LC123_nodes", "revision": REVISION, "files": {}}
    for name in FILES:
        url = f"https://raw.githubusercontent.com/lonecatone23/ComfyUI_LC123_nodes/{REVISION}/{name}"
        with urllib.request.urlopen(url, timeout=30) as response:
            data = response.read(1024 * 1024 + 1)
        if len(data) > 1024 * 1024:
            raise ValueError("Unexpected source size")
        if name.endswith(".py"):
            ast.parse(data.decode("utf-8"), filename=name)
        elif not data.startswith(b"MIT License"):
            raise ValueError("Unexpected upstream license")
        path = ROOT / name
        if path.exists() and path.read_bytes() != data:
            raise ValueError(f"Existing vendor source differs: {name}")
        path.write_bytes(data)
        manifest["files"][name] = hashlib.sha256(data).hexdigest()
    (ROOT / "upstream.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    print(json.dumps({"revision": REVISION, "files": len(FILES), "installed": False}))


if __name__ == "__main__":
    main()
