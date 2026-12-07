"""Opt-in Krea2 smoke: synthetic adapters only, normal broker GPU admission."""
import array
import hashlib
import json
import os
from pathlib import Path
import random
import struct
import sys
import time
import urllib.request
import uuid
import zlib


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


local_http = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def adapter(index):
    rng = random.Random(4900 + index)
    tensors, payload = {}, bytearray()
    for side, shape in (("down", [1, 6144]), ("up", [6144, 1])):
        values = array.array("f", (rng.uniform(-0.10, 0.10) for _ in range(6144)))
        if sys.byteorder != "little":
            values.byteswap()
        start = len(payload)
        payload.extend(values.tobytes())
        tensors[f"lora_unet_blocks_0_attn_wo.lora_{side}.weight"] = {
            "shape": shape, "dtype": "F32", "data_offsets": [start, len(payload)]}
    header = json.dumps(tensors).encode()
    header += b" " * (-len(header) % 8)
    return struct.pack("<Q", len(header)) + header + payload


def fixtures(root, run, clean):
    folder = Path(root).resolve(strict=True) / ("qa-finalists-" + run)
    if not clean:
        folder.mkdir()
    for idx in (1, 2):
        target = folder / f"step-{idx}.safetensors"
        data = adapter(idx)
        if clean:
            if target.is_symlink() or folder.is_symlink() or target.read_bytes() != data:
                raise ValueError("refusing to remove modified fixture")
            target.unlink()
        else:
            with target.open("xb") as out:
                out.write(data)
    if clean:
        folder.rmdir()


def register(root, run, remove):
    root = Path(root).resolve(strict=True)
    folder = root / ("qa-finalists-" + run)
    if folder.resolve(strict=True) != folder or root.name != "Krea2" or root.parent.name != "loras":
        raise ValueError("unexpected fixture directory")
    base = root.parents[1] / "diffusion_models/Krea2/krea2TurboFP8_krea2TURBO.safetensors"
    with base.open("rb") as f:
        length, = struct.unpack("<Q", f.read(8))
        if not 0 < length < 32 << 20 or json.loads(f.read(length))["blocks.0.attn.wo.weight"]["shape"] != [6144, 6144]:
            raise ValueError("fixture target is not present in installed Turbo")
    for i in (1, 2):
        target = folder / f"step-{i}.safetensors"
        data = adapter(i)
        if target.resolve(strict=True) != target or target.read_bytes() != data:
            raise ValueError("not our synthetic adapter")
        req = {"file_path": target.as_posix()}
        if not remove:
            req.update(base_model="Krea2", model_name=f"Synthetic QA {run} step {i}",
                       file_name=target.stem, file_size=len(data), model_type="lora",
                       modified=target.stat().st_mtime, sha256=hashlib.sha256(data).hexdigest(), tags=["synthetic-qa"])
        verb = "delete" if remove else "save-metadata"
        request = urllib.request.Request("http://127.0.0.1:8188/api/lm/loras/" + verb,
            data=json.dumps(req).encode(), headers={"Content-Type":"application/json"})
        with local_http.open(request, timeout=30) as response:
            if not json.load(response)["success"]:
                raise ValueError("model manager did not accept the fixture")
    # With undo enabled the manager owns its pending-delete journal here.
    if remove and folder.exists() and not any(folder.iterdir()):
        folder.rmdir()


def api(path, body=None, binary=False):
    req = urllib.request.Request("http://127.0.0.1:8097/v1/" + path,
        data=None if body is None else json.dumps(body).encode(),
        headers={"Authorization": "Bearer " + os.environ["ULTRA_API_KEY"],
                 "Content-Type": "application/json"})
    with local_http.open(req, timeout=90) as r:
        return r.read() if binary else json.load(r)


def png_digest(png):
    if png[:8] != b"\x89PNG\r\n\x1a\n" or struct.unpack(">II", png[16:24]) != (768, 1024):
        raise ValueError("not a native 768x1024 PNG")
    pos, payload = 8, bytearray()
    while pos + 12 <= len(png):
        size, kind = struct.unpack(">I4s", png[pos:pos+8])
        if kind == b"IDAT":
            payload.extend(png[pos+8:pos+8+size])
        pos += size + 12
    return hashlib.sha256(zlib.decompress(payload)).hexdigest()


def compare(run):
    catalog = api("catalog")
    model = next(x["name"] for x in catalog["models"] if
                 x["name"].replace("\\", "/").split("/")[-1].lower() == "krea2turbofp8_krea2turbo.safetensors")
    def names(catalog):
        return [next((n for n in catalog["loras"] if n.replace("\\", "/").endswith(
            f"/qa-finalists-{run}/step-{i}.safetensors")), None) for i in (1, 2)]
    deadline = time.monotonic() + 180
    while not all(variants := names(catalog)):
        if time.monotonic() >= deadline:
            raise RuntimeError("both synthetic fixtures must be visible in the broker catalog")
        time.sleep(5)
        catalog = api("catalog")
    for scene, prompt, seed in (
        ("studio", "A small red ceramic teapot on a white plinth, side view, studio photograph.", 914061),
        ("window", "A small red ceramic teapot by an open window, three-quarter view, afternoon light.", 914062)):
        rows, cases = [], []
        for label, name in zip(("base", "step-1", "step-2"), (None, *variants)):
            case = dict(preset="website", model=model, prompt=prompt, seed=seed, width=768, height=1024,
                        upscaler="none", loras=[dict(name=name, strength=1, clip_strength=0)] if name else [])
            api("plan", case)
            cases.append((label, case))
        for label, case in cases:
            # The API accepts v4 IDs. Derive a stable one from this random run
            # and case so retrying after a lost response cannot duplicate GPU jobs.
            job = str(uuid.UUID(bytes=hashlib.sha256(f"{run}:{scene}:{label}".encode()).digest()[:16], version=4))
            api("jobs", {"id": job, "request": case})
            print(json.dumps(dict(scene=scene, version=label, submitted=job)), flush=True)
            deadline = time.monotonic() + 900
            while True:
                state = api("jobs/" + job)["state"]
                if state in ("completed", "cancelled", "failed"):
                    break
                if time.monotonic() >= deadline:
                    raise TimeoutError("unsettled test job: " + job)
                time.sleep(3)
            if state != "completed":
                raise RuntimeError(f"test job {job}: {state}")
            digest = png_digest(api(f"jobs/{job}/outputs/0", binary=True))
            rows.append(digest)
            print(json.dumps(dict(job=job, scene=scene, seed=seed, version=label,
                                  native="768x1024", image_data_sha256=digest)), flush=True)
        if len(set(rows)) != 3:
            raise ValueError("one or more adapters gave identical image data")


if __name__ == "__main__":
    action, run, *rest = sys.argv[1:]
    if str(uuid.UUID(run, version=4)) != run:
        raise ValueError("run must be a canonical v4 UUID")
    if action in ("make", "clean") and len(rest) == 1:
        fixtures(rest[0], run, action == "clean")
    elif action in ("register", "unregister") and len(rest) == 1:
        register(rest[0], run, action == "unregister")
    elif action == "compare" and not rest:
        compare(run)
    else:
        sys.exit("make|register|unregister|clean <run> <Krea2 LoRA dir> or compare <run> inside the test client")
