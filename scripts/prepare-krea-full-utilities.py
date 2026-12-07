"""Fetch pinned utility weights into the CPU staging model tree, not production."""
import hashlib
import json
from pathlib import Path
import shutil

from huggingface_hub import HfApi, hf_hub_download

ROOT = Path(__file__).resolve().parents[1] / "artifacts/krea2-full-20261013"
FILES = [
    ("yijunwang2/krea2-anypaint", "1a9fb37a304c27523939c44fc2b770c11472451b",
     "krea2_anypaint_rank32.safetensors", 228587752),
    ("Patil/Krea-2-depth-controlnet", "21889413aa7282a6e78bd510247cceccad034b24",
     "depth-control-lora.safetensors", 861995928),
]


def digest(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def main():
    api = HfApi()
    records = []
    target = ROOT / "comfy-stage/models/loras/Krea2/Utilities"
    target.mkdir(parents=True, exist_ok=True)
    for repo, revision, name, size in FILES:
        info = api.model_info(repo, revision=revision, files_metadata=True)
        entry = next(file for file in info.siblings if file.rfilename == name)
        if entry.size != size or not entry.lfs or not entry.lfs.sha256:
            raise ValueError("Unexpected pinned utility weight metadata")
        destination = target / name
        if destination.exists():
            if destination.stat().st_size != size or digest(destination) != entry.lfs.sha256:
                raise ValueError("Existing utility differs; refusing replacement")
        else:
            print(f"Downloading {name} ({size} bytes) into staging", flush=True)
            downloaded = Path(hf_hub_download(repo, name, revision=revision,
                local_dir=ROOT / "downloads" / repo.replace("/", "--")))
            if downloaded.stat().st_size != size or digest(downloaded) != entry.lfs.sha256:
                raise ValueError("Utility checksum mismatch")
            shutil.copyfile(downloaded, destination)
        records.append({"repo": repo, "revision": revision, "file": name, "size": size,
                        "sha256": entry.lfs.sha256, "path": str(destination), "production_installed": False})
        print(f"Verified {name}", flush=True)
    (ROOT / "utility-models.json").write_text(json.dumps(records, indent=2), encoding="utf-8")


if __name__ == "__main__":
    main()
