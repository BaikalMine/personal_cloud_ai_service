"""Private HTTP image service. SQLite owns jobs; Gateway only arbitrates GPU I/O."""
import hashlib
import hmac
import json
import os
import signal
import shutil
import sqlite3
import threading
import time
import uuid
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import urlsplit, parse_qs
from urllib.request import Request, build_opener, ProxyHandler, HTTPRedirectHandler

from builder import build, normalize
import moss
import history
import workflow
import resolution

TERMINAL = {"completed", "failed", "cancelled"}
MAX_JSON = 1 << 20
MAX_IMAGE = 32 << 20


def identity(value):
    try:
        return str(uuid.UUID(value, version=4)) == value and uuid.UUID(value).version == 4
    except (ValueError, TypeError, AttributeError):
        return False


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class BrokerError(Exception):
    def __init__(self, status, message):
        super().__init__(message)
        self.status = status


class Broker:
    def __init__(self, endpoint, key):
        self.endpoint, self.key = endpoint.rstrip("/"), key
        self.opener = build_opener(ProxyHandler({}), NoRedirect())

    def call(self, path, data=None, raw=False, limit=MAX_JSON, timeout=55):
        headers = {"Authorization": "Bearer "+self.key}
        if data is not None and not isinstance(data, bytes):
            data = json.dumps(data, separators=(",", ":")).encode()
            headers["Content-Type"] = "application/json"
        req = Request(self.endpoint+path, data=data, headers=headers)
        try:
            response = self.opener.open(req, timeout=timeout)
        except HTTPError as error:
            body = error.read(8192).decode("utf-8", "replace")
            raise BrokerError(error.code, body) from None
        with response:
            body = response.read(limit+1)
            if len(body) > limit:
                raise ValueError("broker response too large")
            return body if raw else json.loads(body)

    def download(self, path, target):
        req = Request(self.endpoint+path, headers={"Authorization": "Bearer "+self.key})
        temporary = target.with_suffix(".part")
        size = 0
        with self.opener.open(req, timeout=120) as response, temporary.open("wb") as output:
            prefix = response.read(8)
            if prefix != b"\x89PNG\r\n\x1a\n":
                raise ValueError("executor returned an invalid PNG")
            output.write(prefix)
            size += len(prefix)
            while chunk := response.read(1 << 20):
                size += len(chunk)
                if size > 512 << 20:
                    raise ValueError("image output too large")
                output.write(chunk)
            output.flush()
            os.fsync(output.fileno())
        temporary.replace(target)
        return size


class Service:
    def __init__(self, root, broker):
        self.root = Path(root)
        self.root.mkdir(parents=True, exist_ok=True)
        self.broker = broker
        self.wake, self.stop = threading.Event(), threading.Event()
        with self.db() as db:
            db.execute("PRAGMA journal_mode=WAL")
            db.executescript("""
                CREATE TABLE IF NOT EXISTS uploads(id TEXT PRIMARY KEY, metadata TEXT NOT NULL);
                CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY, lease TEXT NOT NULL,
                    request TEXT NOT NULL, request_hash TEXT NOT NULL, state TEXT NOT NULL,
                    stage TEXT NOT NULL DEFAULT 'queued', cancel INTEGER NOT NULL DEFAULT 0,
                    created REAL NOT NULL, updated REAL NOT NULL, error TEXT NOT NULL DEFAULT '',
                    outputs TEXT NOT NULL DEFAULT '[]', plan TEXT NOT NULL DEFAULT '');
                CREATE INDEX IF NOT EXISTS jobs_history_order ON jobs(created DESC,id DESC);
            """)

    @contextmanager
    def db(self):
        db = sqlite3.connect(self.root / "jobs.sqlite3", timeout=10)
        db.row_factory = sqlite3.Row
        db.execute("PRAGMA synchronous=FULL")
        try:
            with db:
                yield db
        finally:
            db.close()

    def update(self, job_id, **fields):
        fields["updated"] = time.time()
        with self.db() as db:
            db.execute("UPDATE jobs SET "+",".join(k+"=?" for k in fields)+" WHERE id=?", (*fields.values(), job_id))

    def upload(self, data):
        upload_id = str(uuid.uuid4())
        result = self.broker.call("/inputs/"+upload_id, data)
        result["id"] = upload_id
        directory = self.root / "inputs"
        directory.mkdir(exist_ok=True)
        (directory / upload_id).write_bytes(data)
        with self.db() as db:
            db.execute("INSERT INTO uploads VALUES(?,?)", (upload_id, json.dumps(result)))
        return result

    def inputs(self, request):
        values = request.get("images", [])
        if not isinstance(values, list) or len(values) > 4 or any(not identity(x) for x in values):
            raise ValueError("images must contain up to four upload IDs")
        result = []
        with self.db() as db:
            for upload_id in values:
                row = db.execute("SELECT metadata FROM uploads WHERE id=?", (upload_id,)).fetchone()
                if not row:
                    raise ValueError("image upload not found")
                result.append(json.loads(row[0]))
        return result

    def loras(self, query, pipeline="krea"):
        if not isinstance(query, dict) or set(query) - {"q", "page", "names"}:
            raise ValueError("invalid LoRA lookup")
        if "q" in query and (not isinstance(query["q"], str) or len(query["q"]) > 200):
            raise ValueError("invalid LoRA search")
        if "page" in query and (type(query["page"]) is not int or not 1 <= query["page"] <= 10000):
            raise ValueError("invalid LoRA page")
        if "names" in query and (not isinstance(query["names"], list) or not 1 <= len(query["names"]) <= 8 or
                                 any(not isinstance(name, str) or not name or len(name) > 1024 for name in query["names"]) or
                                 set(query) != {"names"}):
            raise ValueError("invalid LoRA names")
        return self.broker.call("/moss/loras" if pipeline == "moss" else "/loras", query)

    def builder(self, request):
        if not isinstance(request, dict):
            raise ValueError("request must be an object")
        pipeline = request.get("pipeline", "krea")
        if pipeline == "moss":
            return moss.normalize, moss.build, moss.report, "/moss/catalog"
        if pipeline != "krea":
            raise ValueError("unknown image pipeline")
        return normalize, build, workflow.report, "/catalog"

    def create(self, document):
        if not isinstance(document, dict) or set(document) - {"id", "request"}:
            raise ValueError("expected id and request")
        job_id = document.get("id", str(uuid.uuid4()))
        if not identity(job_id):
            raise ValueError("id must be a UUID v4")
        request = document.get("request")
        if not isinstance(request, dict):
            raise ValueError("request must be an object")
        body = json.dumps(request, sort_keys=True, separators=(",", ":"), allow_nan=False)
        digest = hashlib.sha256(body.encode()).hexdigest()
        with self.db() as db:
            old = db.execute("SELECT request_hash FROM jobs WHERE id=?", (job_id,)).fetchone()
        if old:
            if old[0] != digest:
                raise BrokerError(409, "job ID already belongs to a different request")
            return self.get(job_id)
        uploads = self.inputs(request)
        normalizer, builder, _, catalog_path = self.builder(request)
        catalog = self.broker.call(catalog_path)
        plan = normalizer(request, uploads, catalog)
        self.verify_loras(plan)
        graph = builder(plan, uploads, job_id)
        # The exact graph and assets are persisted before the job is acknowledged.
        with self.db() as db:
            db.execute("BEGIN IMMEDIATE")
            count = db.execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0]
            if count >= 32:
                raise BrokerError(429, "image queue is full")
            db.execute("INSERT OR IGNORE INTO jobs(id,lease,request,request_hash,state,created,updated,plan) VALUES(?,?,?,?,?,?,?,?)",
                       (job_id, str(uuid.uuid4()), body, digest, "queued", time.time(), time.time(), json.dumps(graph)))
            if db.execute("SELECT request_hash FROM jobs WHERE id=?", (job_id,)).fetchone()[0] != digest:
                raise BrokerError(409, "job ID already belongs to a different request")
        self.wake.set()
        return self.get(job_id)

    def verify_loras(self, plan):
        names = list(dict.fromkeys(lora["name"] for lora in plan["loras"] + plan["detailer_loras"]))
        if names:
            pipeline = plan.get("pipeline", "krea")
            cards = self.loras({"names": names}, pipeline)["items"]
            expected = "verified_moss" if pipeline == "moss" else "verified_krea2"
            if len(cards) != len(names) or any(card["name"] != name or card["compatibility"] != expected or card.get("excluded") for card, name in zip(cards, names)):
                raise ValueError("LoRA is not confirmed compatible with the selected image pipeline")

    def preview(self, request):
        uploads = self.inputs(request)
        normalizer, builder, report, catalog_path = self.builder(request)
        plan = normalizer(request, uploads, self.broker.call(catalog_path))
        self.verify_loras(plan)
        job_id = "00000000-0000-4000-8000-000000000000"
        graph = builder(plan, uploads, job_id)
        validated = self.broker.call("/validate", {"id": job_id, "graph": graph})
        if validated.get("valid") is not True:
            raise ValueError("ComfyUI workflow validation was not confirmed")
        return {**report(plan, graph), "executor_validated": True}

    def resolution(self, request):
        if not isinstance(request, dict):
            raise ValueError("resolution parameters must be an object")
        if request.get("pipeline") == "moss":
            return moss.resolution(request, self.inputs(request))
        return resolution.preview(request, self.inputs(request))

    def get(self, job_id):
        with self.db() as db:
            row = db.execute("SELECT * FROM jobs WHERE id=?", (job_id,)).fetchone()
        if not row:
            raise BrokerError(404, "job not found")
        return self.status(row)

    def status(self, row):
        return {"id": row["id"], "state": row["state"], "stage": row["stage"], "created": row["created"],
                "updated": row["updated"], "elapsed_seconds": round((row["updated"] if row["state"] in TERMINAL else time.time())-row["created"], 1),
                "error": row["error"], "outputs": [history.output_metadata(self, row["id"], output) for output in json.loads(row["outputs"])], "cancel_requested": bool(row["cancel"]),
                "parameters": history.parameters(row)}

    def history_detail(self, job_id):
        with self.db() as db:
            row = db.execute("SELECT * FROM jobs WHERE id=?", (job_id,)).fetchone()
        if not row:
            raise BrokerError(404, "job not found")
        return history.detail(self, row)

    def history_input(self, job_id, index):
        request = self.history_detail(job_id)["request"]
        images = request.get("images", [])
        if not 0 <= index < len(images):
            raise BrokerError(404, "input not found")
        target = self.root / "inputs" / images[index]
        if not target.is_file():
            raise BrokerError(404, "input not found")
        with target.open("rb") as source:
            prefix = source.read(12)
        kind = "image/png" if prefix.startswith(b"\x89PNG\r\n\x1a\n") else "image/jpeg" if prefix.startswith(b"\xff\xd8\xff") else "image/webp" if prefix[:4] == b"RIFF" and prefix[8:] == b"WEBP" else ""
        if not kind:
            raise BrokerError(404, "input not found")
        return target, kind

    def cancel(self, job_id):
        unknown = False
        try:
            job = self.get(job_id)
        except BrokerError as error:
            if error.status != 404:
                raise
            unknown = True
            with self.db() as db:
                db.execute("INSERT OR IGNORE INTO jobs(id,lease,request,request_hash,state,stage,cancel,created,updated) VALUES(?,?,?,?,?,?,?,?,?)",
                           (job_id, str(uuid.uuid4()), "{}", "cancelled", "cancelled", "settled", 1, time.time(), time.time()))
            job = self.get(job_id)
        if job["state"] in TERMINAL:
            if unknown:
                self.broker.call("/jobs/"+job_id+"/cancel", {})
            return job
        with self.db() as db:
            db.execute("UPDATE jobs SET cancel=1,updated=? WHERE id=?", (time.time(), job_id))
        self.broker.call("/jobs/"+job_id+"/cancel", {})
        status = self.broker.call("/jobs/"+job_id)
        if status.get("settled") and status["state"] in ("cancelled", "not_submitted"):
            self.update(job_id, state="cancelled", stage="settled", error="")
        self.wake.set()
        return self.get(job_id)

    def output(self, job_id, index):
        job = self.get(job_id)
        available = job["state"] == "completed" or (job["state"] == "finalizing" and not job["cancel_requested"])
        if not available or not 0 <= index < len(job["outputs"]):
            raise BrokerError(404, "output not found")
        return self.root / "outputs" / job_id / (str(index)+".png")

    def sync(self, row):
        job_id = row["id"]
        if row["cancel"]:
            self.broker.call("/jobs/"+job_id+"/cancel", {})
        if row["stage"] in ("queued", "waiting_gpu") and not row["cancel"]:
            # Never replay a POST whose transport outcome is unknown.
            self.update(job_id, stage="dispatching", state="preparing", error="")
            try:
                reply = self.broker.call("/jobs/"+job_id+"/dispatch", {"lease": row["lease"], "graph": json.loads(row["plan"])})
                self.update(job_id, stage="submitted", state=reply["state"], error=reply.get("error", ""))
            except BrokerError as error:
                if error.status == 409 and '"state":"waiting_gpu"' in str(error).replace(" ", ""):
                    self.update(job_id, stage="waiting_gpu", state="waiting_gpu", error="")
                    return
                if error.status == 400:
                    self.update(job_id, state="failed", error=str(error)[:4000])
                    return
                self.update(job_id, state="submission_unknown", error="dispatch acknowledgement missing; reconciling without replay")
            except (OSError, ValueError):
                self.update(job_id, state="submission_unknown", error="dispatch acknowledgement missing; reconciling without replay")
        status = self.broker.call("/jobs/"+job_id)
        state = status["state"]
        if state == "not_submitted":
            if row["cancel"]:
                self.update(job_id, state="cancelled", stage="settled", error="")
            return
        if state == "completed" and not row["cancel"] and status.get("outputs"):
            # Persist confirmed output independently of the GPU settlement barrier.
            outputs = json.loads(row["outputs"])
            cached = bool(outputs)
            if not cached:
                directory = self.root / "outputs" / job_id
                directory.mkdir(parents=True, exist_ok=True)
                for i, _ in enumerate(status["outputs"]):
                    size = self.broker.download(f"/jobs/{job_id}/outputs/{i}", directory / (str(i)+".png"))
                    outputs.append({"index": i, "url": f"/v1/jobs/{job_id}/outputs/{i}", "bytes": size})
            if status.get("settled"):
                self.update(job_id, state="completed", stage="settled", outputs=json.dumps(outputs), error="")
            elif row["state"] != "finalizing" or not cached or row["error"]:
                self.update(job_id, state="finalizing", outputs=json.dumps(outputs), error="")
            return
        if status.get("settled") and state in TERMINAL:
            self.update(job_id, state=state, stage="settled", outputs="[]", error="" if state=="completed" else status.get("message", "") or self.get(job_id)["error"])
        else:
            if state == "not_submitted":
                state = "submission_unknown"
            if state in TERMINAL:
                state = "finalizing_failed" if state == "failed" else "finalizing"
            self.update(job_id, state=state, error=status.get("message", "") or self.get(job_id)["error"])

    def worker(self):
        while not self.stop.is_set():
            with self.db() as db:
                row = db.execute("SELECT * FROM jobs WHERE state NOT IN ('completed','failed','cancelled') ORDER BY created,id LIMIT 1").fetchone()
            if row:
                try:
                    self.sync(row)
                except Exception as error:
                    # No prompt/media in logs. Errors retain the job for recovery.
                    self.update(row["id"], error="executor reconciliation pending: "+type(error).__name__)
            self.wake.wait(2)
            self.wake.clear()


def handler(service, api_key, history_key=""):
    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *args):
            pass

        def send(self, status, value):
            body = json.dumps(value, ensure_ascii=False, allow_nan=False).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def read(self, limit):
            if self.headers.get("Transfer-Encoding") or self.headers.get("Content-Encoding"):
                raise ValueError("encoded bodies are unsupported")
            length = int(self.headers.get("Content-Length", "0"))
            if length <= 0 or length > limit:
                raise BrokerError(413, "request size invalid")
            body = self.rfile.read(length)
            if len(body) != length:
                raise ValueError("incomplete request body")
            return body

        def file(self, target, content_type):
            if not target.is_file():
                raise BrokerError(404, "file not found")
            with target.open("rb") as source:
                self.send_response(200)
                self.send_header("Content-Type", content_type)
                self.send_header("X-Content-Type-Options", "nosniff")
                self.send_header("Cache-Control", "private, no-store")
                self.send_header("Content-Length", str(os.fstat(source.fileno()).st_size))
                self.end_headers()
                shutil.copyfileobj(source, self.wfile, 1 << 20)

        def route(self):
            self.connection.settimeout(60)
            if self.path == "/healthz" and self.command == "GET":
                worker = getattr(service, "worker_thread", None)
                healthy = worker is None or worker.is_alive()
                self.send(200 if healthy else 503, {"ok": healthy, "service": "harness-krea-ultra"})
                return
            url = urlsplit(self.path)
            is_history = url.path == "/v1/history" or url.path.startswith("/v1/history/")
            authorization = self.headers.get("Authorization", "")
            allowed = hmac.compare_digest(authorization, "Bearer "+api_key)
            if history_key and is_history and self.command == "GET":
                allowed = allowed or hmac.compare_digest(authorization, "Bearer "+history_key)
            if len(self.headers.get_all("Authorization", [])) != 1 or not allowed:
                self.send(404, {"error": "not found"})
                self.close_connection = True
                return
            parts = url.path.split("/")
            if url.fragment or (url.query and url.path != "/v1/history"):
                raise ValueError("unexpected query")
            if url.path == "/v1/history" and self.command == "GET":
                self.send(200, history.listing(service, parse_qs(url.query, keep_blank_values=True, max_num_fields=8), identity))
            elif len(parts) >= 4 and parts[1:3] == ["v1", "history"] and identity(parts[3]) and self.command == "GET":
                if len(parts) == 4:
                    self.send(200, service.history_detail(parts[3]))
                elif len(parts) == 6 and parts[5].isascii() and parts[5].isdigit() and len(parts[5]) <= 2:
                    if parts[4] == "outputs":
                        self.file(service.output(parts[3], int(parts[5])), "image/png")
                    elif parts[4] == "inputs":
                        self.file(*service.history_input(parts[3], int(parts[5])))
                    else:
                        self.send(404, {"error": "not found"})
                else:
                    self.send(404, {"error": "not found"})
            elif self.path == "/v1/catalog" and self.command == "GET":
                self.send(200, {**service.broker.call("/catalog"), "documentation": "/v1/workflow", "planning": "/v1/plan", "resolution": resolution.documentation()})
            elif self.path == "/v1/moss/catalog" and self.command == "GET":
                self.send(200, {**service.broker.call("/moss/catalog"), "documentation": "/v1/moss/workflow", "planning": "/v1/moss/plan", "resolution": moss.documentation()["size"]})
            elif self.path == "/v1/moss/workflow" and self.command == "POST":
                self.send(200, moss.documentation(json.loads(self.read(8192))))
            elif self.path in ("/v1/moss/plan", "/v1/moss/resolution") and self.command == "POST":
                request = json.loads(self.read(MAX_JSON))
                if not isinstance(request, dict) or request.get("pipeline", "moss") != "moss":
                    raise ValueError("invalid MOSS request")
                request["pipeline"] = "moss"
                self.send(200, service.preview(request) if self.path.endswith("/plan") else service.resolution(request))
            elif self.path == "/v1/moss/loras" and self.command == "POST":
                self.send(200, service.loras(json.loads(self.read(16384)), "moss"))
            elif self.path == "/v1/moss/prompt-guide" and self.command == "POST":
                self.send(200, service.broker.call("/moss/prompt-guide", json.loads(self.read(8192))))
            elif self.path == "/v1/workflow" and self.command == "POST":
                self.send(200, workflow.documentation(json.loads(self.read(8192))))
            elif self.path == "/v1/plan" and self.command == "POST":
                self.send(200, service.preview(json.loads(self.read(MAX_JSON))))
            elif self.path == "/v1/resolution" and self.command == "POST":
                self.send(200, service.resolution(json.loads(self.read(8192))))
            elif self.path == "/v1/loras" and self.command == "POST":
                self.send(200, service.loras(json.loads(self.read(16384))))
            elif self.path == "/v1/prompt-guide" and self.command == "POST":
                self.send(200, service.broker.call("/prompt-guide", json.loads(self.read(8192))))
            elif self.path == "/v1/uploads" and self.command == "POST":
                self.send(201, service.upload(self.read(MAX_IMAGE)))
            elif self.path == "/v1/jobs" and self.command == "POST":
                self.send(202, service.create(json.loads(self.read(MAX_JSON))))
            elif len(parts) >= 4 and parts[1:3] == ["v1", "jobs"] and identity(parts[3]):
                job_id = parts[3]
                if len(parts) == 4 and self.command == "GET":
                    self.send(200, service.get(job_id))
                elif len(parts) == 5 and parts[4] == "cancel" and self.command == "POST":
                    self.read(1024)
                    self.send(202, service.cancel(job_id))
                elif len(parts) == 6 and parts[4] == "outputs" and parts[5].isdigit() and self.command == "GET":
                    file = service.output(job_id, int(parts[5]))
                    self.file(file, "image/png")
                else:
                    self.send(404, {"error": "not found"})
            else:
                self.send(404, {"error": "not found"})

        def do_GET(self):
            self.handle_route()

        def do_POST(self):
            self.handle_route()

        def handle_route(self):
            try:
                self.route()
            except BrokerError as error:
                self.send(error.status, {"error": str(error)[:4000]})
                self.close_connection = True
            except ValueError as error:
                self.send(400, {"error": str(error)[:500]})
                self.close_connection = True
            except (TypeError, KeyError, OverflowError):
                self.send(400, {"error": "invalid request or workflow parameters"})
                self.close_connection = True
            except (BrokenPipeError, ConnectionResetError):
                pass
            except Exception:
                self.send(503, {"error": "executor temporarily unavailable"})
                self.close_connection = True
    return Handler


def main():
    api_key = os.environ["ULTRA_API_KEY"]
    broker_key = os.environ["ULTRA_BROKER_KEY"]
    history_key = os.environ.get("ULTRA_HISTORY_KEY", "")
    if len(api_key) < 32 or len(broker_key) < 32 or api_key == broker_key or history_key and (len(history_key) < 32 or history_key in (api_key, broker_key)):
        raise RuntimeError("distinct private credentials are required")
    service = Service(os.environ.get("ULTRA_DATA", "/data"), Broker(os.environ["ULTRA_BROKER_URL"], broker_key))
    server = ThreadingHTTPServer(("0.0.0.0", int(os.environ.get("ULTRA_PORT", "8097"))), handler(service, api_key, history_key))
    server.daemon_threads = True
    thread = threading.Thread(target=service.worker, daemon=True)
    service.worker_thread = thread
    thread.start()
    def shutdown(*_):
        service.stop.set()
        service.wake.set()
        threading.Thread(target=server.shutdown, daemon=True).start()
    signal.signal(signal.SIGTERM, shutdown)
    signal.signal(signal.SIGINT, shutdown)
    try:
        server.serve_forever()
    finally:
        server.server_close()
        service.stop.set()
        service.wake.set()
        thread.join(60)


if __name__ == "__main__":
    main()
