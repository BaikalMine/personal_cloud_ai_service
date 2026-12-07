"""Audit every author node; inspect staged schemas on CPU, never queue a prompt."""
import argparse
import hashlib
import importlib.util
import json
import sys
from collections import Counter
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "artifacts/krea2-quality-research-20261013/lonecat-v26-3-0.json"
OUTPUT = ROOT / "artifacts/krea2-full-20261013"
EXPECTED = "3ffa2d3c752892f95b2b586bccdf9fa8dd6ffe16d7a0809d7991bd075512c018"
UI_TYPES = {
    "LCNote", "LC Bypasser", "LC Bypasser Panel", "LC Groups Bypasser", "LC Mute",
    "Bookmark (rgthree)", "Fast Groups Bypasser (rgthree)", "Label (rgthree)",
}
VIRTUAL_TYPES = {"GetNode", "SetNode", "Anything Everywhere"}


def load_pack(name, path):
    spec = importlib.util.spec_from_file_location(name, path / "__init__.py",
                                                submodule_search_locations=[str(path)])
    module = importlib.util.module_from_spec(spec)
    sys.modules[name] = module
    spec.loader.exec_module(module)
    return module


def staged_schemas(wanted):
    sys.path.insert(0, "C:/Work/ComfyUI")
    # Any import-time LUT/cache writes stay inside the staging area.
    sys.argv = [sys.argv[0], "--cpu", "--base-directory", str(OUTPUT / "cpu-runtime")]
    import folder_paths
    folder_paths.models_dir = str(OUTPUT / "cpu-runtime/models")
    results, packs = {}, {}
    for name in ("LC123", "MaskMaker", "Vision"):
        pack = load_pack("gateway_full_audit_" + name, OUTPUT / name)
        packs[name] = {"import_failures": getattr(pack, "_FAILED", []),
                       "registered_classes": len(pack.NODE_CLASS_MAPPINGS)}
        for kind, cls in pack.NODE_CLASS_MAPPINGS.items():
            if kind not in wanted:
                continue
            try:
                results[kind] = {"input": cls.INPUT_TYPES(), "output": cls.RETURN_TYPES,
                                 "output_node": getattr(cls, "OUTPUT_NODE", False), "pack": name}
            except Exception as error:
                results[kind] = {"schema_error": str(error), "pack": name}
    return results, packs


def audit(document, live, staged, packs):
    nodes = {n["id"]: n for n in document["nodes"]}
    if len(nodes) != len(document["nodes"]):
        raise ValueError("Duplicate node IDs")
    links = {x[0]: x for x in document["links"]}
    if len(links) != len(document["links"]):
        raise ValueError("Duplicate link IDs")
    setters = {}
    for node in nodes.values():
        if node["type"] == "SetNode":
            setters.setdefault(node["widgets_values"][0], []).append(node["id"])
    rows, problems = [], []
    for node in nodes.values():
        kind = node["type"]
        category = "ui" if kind in UI_TYPES else "virtual" if kind in VIRTUAL_TYPES else "backend"
        inputs = []
        for item in node.get("inputs", []):
            edge = links.get(item.get("link"))
            if item.get("link") is not None and edge is None:
                problems.append({"node": node["id"], "error": "missing_input_link", "link": item["link"]})
            if edge and (edge[3] != node["id"] or edge[1] not in nodes):
                problems.append({"node": node["id"], "error": "invalid_link_endpoint", "link": edge[0]})
            inputs.append({**item, "source": {"node": edge[1], "slot": edge[2]} if edge else None})
        virtual_sources = []
        if kind == "GetNode":
            virtual_sources = setters.get(node["widgets_values"][0], [])
            if len(virtual_sources) != 1:
                problems.append({"node": node["id"], "error": "ambiguous_virtual_source",
                                 "sources": virtual_sources})
        available = kind in live
        staged_available = kind in staged and "schema_error" not in staged[kind]
        rows.append({"id": node["id"], "type": kind, "title": node.get("title", kind),
                     "mode": node.get("mode", 0), "category": category,
                     "live_available": available, "staged_available": staged_available,
                     "package": node.get("properties", {}).get("cnr_id"),
                     "package_ref": node.get("properties", {}).get("ver"),
                     "settings": node.get("widgets_values_named", {}),
                     "widget_values": node.get("widgets_values", []),
                     "inputs": inputs, "outputs": node.get("outputs", []),
                     "properties": node.get("properties", {}), "virtual_sources": virtual_sources})
    missing = sorted({r["type"] for r in rows if r["category"] == "backend"
                      and not r["live_available"] and not r["staged_available"]})
    return {"source_sha256": EXPECTED, "source_nodes": len(nodes), "source_links": len(links),
            "categories": dict(Counter(r["category"] for r in rows)),
            "modes": dict(Counter(r["mode"] for r in rows)), "missing_backend_types": missing,
            "structural_problems": problems, "staged_packs": packs, "nodes": rows,
            "groups": document.get("groups", []), "fully_integrated_in_gateway": False,
            "gpu_requests_sent": 0}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--cpu-schemas", action="store_true")
    args = parser.parse_args()
    raw = SOURCE.read_bytes()
    if hashlib.sha256(raw).hexdigest() != EXPECTED:
        raise ValueError("Author workflow hash mismatch")
    document = json.loads(raw)
    live = json.loads((OUTPUT / "live-object-info.json").read_text(encoding="utf-8-sig"))
    schema_path = OUTPUT / "staged-schemas.json"
    if args.cpu_schemas:
        schemas, packs = staged_schemas({n["type"] for n in document["nodes"]})
        schema_path.write_text(json.dumps({"schemas": schemas, "packs": packs}, ensure_ascii=False,
                                          indent=2, default=str), encoding="utf-8")
    else:
        saved = json.loads(schema_path.read_text(encoding="utf-8"))
        schemas, packs = saved["schemas"], saved["packs"]
    report = audit(document, live, schemas, packs)
    (OUTPUT / "coverage.json").write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    table = ["# Complete Lonecat Node Coverage", "", "All 332 source nodes are listed, including bypassed branches.",
             "This is an audit, not confirmation of complete service integration.", "",
             "| ID | Type | Mode | Role | Live | Staged |", "| --- | --- | --- | --- | --- | --- |"]
    for row in sorted(report["nodes"], key=lambda r: r["id"]):
        table.append(f"| {row['id']} | {row['type']} | {row['mode']} | {row['category']} | "
                     f"{row['live_available']} | {row['staged_available']} |")
    (OUTPUT / "COVERAGE.md").write_text("\n".join(table) + "\n", encoding="utf-8")
    print(json.dumps({k: v for k, v in report.items() if k not in ("nodes", "groups")}, indent=2))


if __name__ == "__main__":
    main()
