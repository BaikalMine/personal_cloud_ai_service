"""Read-only views over the image service's own durable job journal."""
import base64
import json
import math
import struct
from builder import load_options
from resolution import dimensions, SIZE_FIELDS

TERMINAL = {"completed", "failed", "cancelled"}


def cursor_encode(row):
    return base64.urlsafe_b64encode(json.dumps([row["created"], row["id"]]).encode()).decode().rstrip("=")


def cursor_decode(value, valid_id):
    try:
        if len(value) > 160:
            raise ValueError()
        created, job_id = json.loads(base64.b64decode(value + "=" * (-len(value) % 4), altchars=b"-_", validate=True))
        if type(created) not in (int, float) or not math.isfinite(created) or created < 0 or not valid_id(job_id):
            raise ValueError()
        return created, job_id
    except (ValueError, TypeError, UnicodeError):
        raise ValueError("invalid history cursor") from None


def parameters(row):
    graph = json.loads(row["plan"] or "{}")
    request = json.loads(row["request"])
    output_name = {"output_name": request["output_name"]} if "output_name" in request else {}
    fields = lambda key: graph.get(key, {}).get("inputs", {})
    if graph.get("32", {}).get("class_type") == "UNETLoader" and graph.get("34", {}).get("inputs", {}).get("type") == "moss_image":
        sampler, size = fields("4"), fields("126")
        return {**output_name, "workflow": "moss-image", "model": fields("32").get("unet_name", ""),
                "text_encoder": fields("34").get("clip_name", ""), "vae": fields("15").get("vae_name", ""),
                "width": size.get("width", 0), "height": size.get("height", 0),
                "base": dimensions(size["width"], size["height"]),
                "seed": sampler.get("seed"), "steps": sampler.get("steps"), "cfg": sampler.get("cfg"),
                "sampler": sampler.get("sampler_name", ""), "scheduler": sampler.get("scheduler", ""), "denoise": sampler.get("denoise"),
                "seedvr2": "50" in graph, "upscale_resolution": fields("50").get("resolution"),
                "active_blocks": [], "loras": [{"stage": "base", "lora_name": node["inputs"]["lora_name"], "strength_model": node["inputs"]["strength_model"]} for node in graph.values() if node["class_type"] == "LoraLoaderModelOnly"],
                "requested_size": {key: request[key] for key in SIZE_FIELDS if key in request}}
    model, size, sampler = fields("3857"), fields("3481"), fields("3014")
    result = {**output_name, "workflow": "krea2-pro", "model": model.get("model_file", ""), "text_encoder": model.get("text_encoder", ""),
              "vae": model.get("vae", ""), "width": size.get("custom_width", 0),
              "height": size.get("custom_height", 0), "seed": fields("3761").get("base_seed"),
              "steps": sampler.get("total_steps"), "step_swap": sampler.get("step_swap"),
              "cfg": sampler.get("cfg_1"), "cfg_low": sampler.get("cfg_2"),
              "sampler": sampler.get("sampler_name", ""), "scheduler": sampler.get("scheduler", ""),
              "denoise": sampler.get("denoise"), "detail": fields("3907").get("amount"),
              "speed_boost": fields("3981"), "optimizer": model,
              "active_blocks": [{"id": x["id"], "label": x["label"]} for x in load_options()
                                if x["id"] in graph and graph[x["id"]]["class_type"] != "GatewayKreaProBypass"],
              "loras": [{"stage": "detailers" if int(key) >= 9100 else "base", **node["inputs"]}
                        for key, node in graph.items() if node["class_type"] == "LoraLoader" and key.isdigit()]}
    for lora in result["loras"]:
        lora.pop("model", None)
        lora.pop("clip", None)
    if result["width"] and result["height"]:
        result["base"] = dimensions(result["width"], result["height"])
    result["requested_size"] = {key: request[key] for key in SIZE_FIELDS if key in request}
    return result


def output_metadata(service, job_id, output):
    result = dict(output)
    try:
        with (service.root / "outputs" / job_id / (str(output["index"]) + ".png")).open("rb") as source:
            header = source.read(24)
        if len(header) == 24 and header[:8] == b"\x89PNG\r\n\x1a\n" and header[12:16] == b"IHDR":
            width, height = struct.unpack(">II", header[16:24])
            if width and height:
                result.update(dimensions(width, height))
            else:
                result["missing"] = True
        else:
            result["missing"] = True
    except OSError:
        result["missing"] = True
    return result


def item(row, status):
    request = json.loads(row["request"])
    p = parameters(row)
    return {**status, "prompt_excerpt": request.get("prompt", "")[:240], "error": status["error"][:400],
            "mode": request.get("mode", "references" if request.get("images") else "text"),
            "model": p["model"], "width": p["width"], "height": p["height"]}


def listing(service, query, valid_id):
    if set(query) - {"q", "state", "cursor", "limit"} or any(len(values) != 1 for values in query.values()):
        raise ValueError("invalid history filter")
    value = lambda key, default="": query.get(key, [default])[0]
    search, state = value("q").strip(), value("state")
    if len(search) > 200 or state not in ("", "active", *TERMINAL):
        raise ValueError("invalid history filter")
    limit = int(value("limit", "25"))
    if not 1 <= limit <= 50:
        raise ValueError("invalid history page size")
    where, args = ["1=1"], []
    if search:
        where.append("instr(casefold(id || ' ' || error || ' ' || coalesce(json_extract(request,'$.prompt'),'') || ' ' || coalesce(json_extract(nullif(plan,''),'$.\"3857\".inputs.model_file'),json_extract(nullif(plan,''),'$.\"32\".inputs.unet_name'),'')),?)>0")
        args.append(search.casefold())
    with service.db() as db:
        db.create_function("casefold", 1, lambda text: text.casefold(), deterministic=True)
        counts = {"total": 0, "active": 0, "completed": 0, "failed": 0, "cancelled": 0}
        for row in db.execute("SELECT state,count(*) AS n FROM jobs WHERE " + " AND ".join(where) + " GROUP BY state", args):
            counts["total"] += row["n"]
            counts[row["state"] if row["state"] in TERMINAL else "active"] += row["n"]
        if state == "active":
            where.append("state NOT IN ('completed','failed','cancelled')")
        elif state:
            where.append("state=?")
            args.append(state)
        if value("cursor"):
            created, job_id = cursor_decode(value("cursor"), valid_id)
            where.append("(created,id)<(?,?)")
            args.extend((created, job_id))
        rows = db.execute("SELECT * FROM jobs WHERE " + " AND ".join(where) + " ORDER BY created DESC,id DESC LIMIT ?", (*args, limit + 1)).fetchall()
    return {"items": [item(row, service.status(row)) for row in rows[:limit]], "counts": counts,
            "next_cursor": cursor_encode(rows[limit-1]) if len(rows) > limit else ""}


def detail(service, row):
    result = item(row, service.status(row))
    result["error"] = row["error"]
    result["request"] = json.loads(row["request"])
    result["parameters"] = parameters(row)
    result["inputs"] = [{"index": i, "width": upload.get("width", 0), "height": upload.get("height", 0)}
                        for i, upload in enumerate(service.inputs(result["request"]))]
    return result
