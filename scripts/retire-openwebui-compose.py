import argparse
import copy
import hashlib
import json
from pathlib import Path

import yaml


parser = argparse.ArgumentParser()
parser.add_argument("candidate", type=Path)
args = parser.parse_args()
source = Path("C:/comfyui-proxy/docker-compose.yml")
original = source.read_bytes()
document = yaml.safe_load(original.decode("utf-8-sig"))
retired = {"openwebui", "openwebui-nginx"}
services = document["services"]
assert services["nginx"]["container_name"] == "comfyui-nginx"
remaining = {name: copy.deepcopy(value) for name, value in services.items() if name not in retired}
for name, service in remaining.items():
    assert not retired.intersection(service.get("depends_on", {})), "A retained service depends on OpenWebUI"
    for mount in service.get("volumes", []):
        source_name = mount.split(":", 1)[0] if isinstance(mount, str) else mount.get("source")
        assert source_name != "openwebui-data", "The retired volume is shared"
for name in retired:
    services.pop(name, None)
volumes = document.get("volumes", {})
volumes.pop("openwebui-data", None)
if not volumes:
    document.pop("volumes", None)
assert services == remaining
rendered = yaml.safe_dump(document, sort_keys=False, allow_unicode=False)
assert "openwebui" not in rendered.lower(), "The candidate still references OpenWebUI"
assert yaml.safe_load(rendered)["services"] == remaining
args.candidate.parent.mkdir(parents=True, exist_ok=True)
args.candidate.write_text(rendered, encoding="utf-8")
print(json.dumps({"source_sha256": hashlib.sha256(original).hexdigest(), "retained_services": list(remaining),
                  "candidate_sha256": hashlib.sha256(args.candidate.read_bytes()).hexdigest()}))
