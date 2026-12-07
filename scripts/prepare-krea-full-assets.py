"""Prepare pinned auxiliary assets in staging with verified upstream digests."""
import hashlib
import json
from pathlib import Path
import shutil

from huggingface_hub import HfApi, hf_hub_download

ROOT = Path(__file__).resolve().parents[1] / "artifacts/krea2-full-20261013"
MODELS = ROOT / "comfy-stage/models"
SOURCES = [
    ("CSWRY/VOSR", "f24b3061b7f350b81e1907bdcfc27f71fb4ff3f3", [
        ("VOSR2/args.json", "vosr2/VOSR2/args.json"),
        ("VOSR2/checkpoints/ema_model.safetensors", "vosr2/VOSR2/checkpoints/ema_model.safetensors"),
        ("Qwen-Image-vae-2d/config.json", "vosr2/VOSR2/Qwen-Image-vae-2d/config.json"),
        ("Qwen-Image-vae-2d/diffusion_pytorch_model.safetensors", "vosr2/VOSR2/Qwen-Image-vae-2d/diffusion_pytorch_model.safetensors"),
        ("torch_cache/checkpoints/dinov2_vitl14_pretrain.pth", "vosr2-source/dinov2_vitl14_pretrain.pth"),
    ]),
    ("Comfy-Org/sam3.1", "7bb8374780a725b4353ed31f3a9395c9742b5621", [
        ("checkpoints/sam3.1_multiplex_fp16.safetensors", "sam3/sam3.1_multiplex_fp16.safetensors")]),
    ("mattmdjaga/segformer_b2_clothes", "584abc1e1d260e23c0fc627c5217a09b2b461046", [
        (name, "segformer_b2_clothes/" + name) for name in ("config.json", "preprocessor_config.json", "model.safetensors")]),
    ("hustvl/vitmatte-base-composition-1k", "bf486d01a7d9e3dbcc8400f7942835caf0eaf76e", [
        (name, "vitmatte/" + name) for name in ("config.json", "preprocessor_config.json", "pytorch_model.bin")]),
    ("ZhengPeng7/BiRefNet", "e2bf8e4460fc8fa32bba5ea4d94b3233d367b0e4", [
        ("model.safetensors", "background_removal/BiRefNet-general.safetensors")]),
    ("depth-anything/Depth-Anything-V2-Small", "03876f8651c73a60fe4c2c48294e09fcb6838fcf", [
        ("depth_anything_v2_vits.pth", "depthanything/depth_anything_v2_vits.pth")]),
    ("depth-anything/Depth-Anything-V2-Large", "cbbb86a30ce19b5684b7a05155dc7e6cbc7685b9", [
        ("depth_anything_v2_vitl.pth", "depthanything/depth_anything_v2_vitl.pth")]),
    ("lllyasviel/Annotators", "982e7edaec38759d914a963c48c4726685de7d96", [
        ("scannet.pt", "normalbae/scannet.pt")]),
]


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify(path, entry):
    if path.stat().st_size != entry.size:
        raise ValueError(f"Wrong size: {path.name}")
    if entry.lfs:
        if sha256(path) != entry.lfs.sha256:
            raise ValueError(f"SHA-256 mismatch: {path.name}")
    else:
        raw = path.read_bytes()
        if hashlib.sha1(b"blob " + str(len(raw)).encode() + b"\0" + raw).hexdigest() != entry.blob_id:
            raise ValueError(f"Pinned Git blob mismatch: {path.name}")


def main():
    records = []
    api = HfApi()
    for repo, revision, files in SOURCES:
        entries = {s.rfilename: s for s in api.model_info(repo, revision=revision, files_metadata=True).siblings}
        for source, relative in files:
            entry = entries[source]
            destination = (MODELS / relative).resolve()
            if MODELS.resolve() not in destination.parents:
                raise ValueError("Unexpected model destination")
            if destination.exists():
                verify(destination, entry)
            else:
                print(f"Downloading {repo}/{source}: {entry.size} bytes", flush=True)
                downloaded = Path(hf_hub_download(repo, source, revision=revision,
                    local_dir=ROOT / "downloads" / repo.replace("/", "--")))
                verify(downloaded, entry)
                destination.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(downloaded, destination)
            records.append({"repo": repo, "revision": revision, "source": source,
                            "relative": relative, "size": entry.size, "sha256": sha256(destination)})
            (ROOT / "auxiliary-models.json").write_text(json.dumps(records, indent=2), encoding="utf-8")
            print(f"Verified {relative}", flush=True)

    # Safe tensor-only conversion; the runtime never needs the original pickle.
    import torch
    from safetensors.torch import save_file
    source = MODELS / "vosr2-source/dinov2_vitl14_pretrain.pth"
    destination = MODELS / "vosr2/VOSR2/dinov2_vitl14.safetensors"
    if not destination.exists():
        state = torch.load(source, map_location="cpu", weights_only=True, mmap=True)
        if "state_dict" in state:
            state = state["state_dict"]
        tensors = {key: value.contiguous() for key, value in state.items() if isinstance(value, torch.Tensor)}
        if not tensors:
            raise ValueError("DINOv2 checkpoint contains no tensors")
        save_file(tensors, str(destination))
    records.append({"relative": "vosr2/VOSR2/dinov2_vitl14.safetensors", "source": "safe tensor-only conversion",
                    "size": destination.stat().st_size, "sha256": sha256(destination)})
    (ROOT / "auxiliary-models.json").write_text(json.dumps(records, indent=2), encoding="utf-8")
    print("All auxiliary weights verified; no GPU inference performed.", flush=True)


if __name__ == "__main__":
    main()
