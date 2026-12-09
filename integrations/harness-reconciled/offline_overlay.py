"""Prepare and verify a single reviewed forward layer. No network or Docker client."""
import argparse
import copy
import hashlib
import io
import json
from pathlib import Path
import re
import tarfile

BASE = {
    "normal": "9bb9abced83c4bb93932bcc3a76eff04fd2761bda0e3732df89edb2a335c0b99",
    "users": "5ac5f8298ab1fa159df9d9d083194bced67614a27e8e5788c4009ac0c5c410d7",
    "ultra": "a52dd1a834ba636195aadaf662f03124f76d9be61720bbe3a37f6220ec1d9f79",
}
MEMORY = {
    "chat-memory-review-scan.mjs": "25af8a8680af1605c6a27ca1da99b930cef3b06baebd669a00bd3e961026575d",
    "chat-memory-review-store.mjs": "80700f4b38c5a3b737b8683adf62f442715a2d196e8709634feae1e0fd41e576",
    "chat-memory-review.mjs": "40b3bd6a06602b111b385c5692b40db6b8e052504ec0da7062fec0296ecd38c5",
    "chat-memory-store.mjs": "5782cff68c7690efa8fa2e630398882a6fc87451db745e6f26d69f842a5c1565",
}
ULTRA = "2f41d9447ef0eac49620eed07233906cf55a0baf870ee76039b0805f4328fb41"
OCI = "application/vnd.oci.image."
MANIFEST, CONFIG, LAYER = (OCI+"manifest.v1+json", OCI+"config.v1+json", OCI+"layer.v1.tar")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(data):
    return "sha256:"+hashlib.sha256(data).hexdigest()


def json_bytes(value):
    return json.dumps(value, separators=(",", ":"), sort_keys=True).encode()


def read_public(root, rel, cap):
    p = root / rel
    require(not root.is_symlink() and p.resolve() == root.resolve()/rel, "symlink or escaped path")
    require(p.is_file() and p.stat().st_size <= cap, "unexpected file size/type")
    return p.read_bytes()


def make_layer(service, tree):
    files = [("integrations/harness-ultra/server.py", "app/server.py", ULTRA)] if service == "ultra" else [
        ("integrations/harness/ui/"+n, "opt/harness/node_modules/@ai-gateway/harness-ui/"+n, h)
        for n, h in sorted(MEMORY.items())]
    output = io.BytesIO()
    with tarfile.open(fileobj=output, mode="w", format=tarfile.USTAR_FORMAT) as tar:
        for rel, target, h in files:
            data = read_public(tree, rel, 2**21)
            require(digest(data) == "sha256:"+h, "source differs from reviewed export: "+rel)
            info = tarfile.TarInfo(target)
            info.size, info.mode, info.uid, info.gid = len(data), 0o644, 1000, 1000
            tar.addfile(info, io.BytesIO(data))
    return output.getvalue()


def desc(data, kind):
    return {"mediaType": kind, "digest": digest(data), "size": len(data)}


def read_blob(layout, descriptor, kind):
    require(descriptor.get("mediaType") == kind, "unsupported OCI media type")
    val = descriptor["digest"]
    require(re.fullmatch(r"sha256:[0-9a-f]{64}", val), "bad digest")
    data = read_public(layout, "blobs/sha256/"+val[7:], 8*1024*1024)
    require(len(data) == descriptor["size"] and digest(data) == val, "blob mismatch")
    return data


def metadata(layout):
    require(json.loads(read_public(layout,"oci-layout",1024)) == {"imageLayoutVersion":"1.0.0"}, "not OCI v1")
    index = json.loads(read_public(layout,"index.json",2**20))
    require(index.get("schemaVersion") == 2 and len(index["manifests"]) == 1, "need one image")
    md = index["manifests"][0]
    m = json.loads(read_blob(layout, md, MANIFEST))
    require(m["schemaVersion"] == 2, "wrong manifest schema")
    c = json.loads(read_blob(layout, m["config"], CONFIG))
    require(c["os"] == "linux" and c["architecture"] == "amd64" and c["rootfs"]["type"] == "layers", "wrong platform")
    require(len(m["layers"]) == len(c["rootfs"]["diff_ids"]), "invalid layer count")
    return md, m, c


def expected(base_manifest, base_config, layer):
    c = copy.deepcopy(base_config)
    c["rootfs"]["diff_ids"].append(digest(layer))
    c.setdefault("history", []).append({"created_by":"verified offline Harness forward overlay"})
    cb = json_bytes(c)
    m = copy.deepcopy(base_manifest)
    m["config"] = desc(cb, CONFIG)
    m["layers"].append(desc(layer, LAYER))
    return cb, json_bytes(m)


def receipt(service, tree, base, candidate, base_id):
    base_md, m, c = metadata(base)
    require(m["config"]["digest"] == "sha256:"+base_id, "wrong base image config")
    layer = make_layer(service, tree)
    cb, mb = expected(m, c, layer)
    md, got, _ = metadata(candidate)
    require(md["digest"] == digest(mb) and got["config"]["digest"] == digest(cb), "unexpected image/config/lineage")
    require(read_blob(candidate, got["layers"][-1], LAYER) == layer, "unexpected forward layer")
    return {"service": service, "base_config": m["config"]["digest"], "base_manifest": base_md["digest"], "candidate_config": digest(cb),
            "candidate_manifest": digest(mb), "forward_diff_id": digest(layer),
            "scope": "metadata and forward layer only; inherited layer payloads not inspected"}


def assemble(service, tree, base, out, base_id):
    _, m, c = metadata(base)
    require(m["config"]["digest"] == "sha256:"+base_id, "wrong base image config")
    layer = make_layer(service, tree)
    cb, mb = expected(m, c, layer)
    out.mkdir(mode=0o700, exist_ok=False)
    blobs = out/"blobs/sha256"
    blobs.mkdir(parents=True)
    for data in (layer, cb, mb):
        (blobs/digest(data)[7:]).write_bytes(data)
    (out/"oci-layout").write_bytes(json_bytes({"imageLayoutVersion":"1.0.0"}))
    (out/"index.json").write_bytes(json_bytes({"schemaVersion":2,"manifests":[desc(mb,MANIFEST)]}))
    return receipt(service, tree, base, out, base_id)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("action", choices=("prepare","verify"))
    p.add_argument("variant", choices=BASE)
    p.add_argument("export", type=Path)
    p.add_argument("approved_base_layout", type=Path)
    p.add_argument("candidate_delta_layout", type=Path)
    a = p.parse_args()
    f = assemble if a.action == "prepare" else receipt
    print(json.dumps(f(a.variant,a.export,a.approved_base_layout,a.candidate_delta_layout,BASE[a.variant]), indent=2))
