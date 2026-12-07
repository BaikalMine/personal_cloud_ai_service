"""Read-only progress for the current ComfyUI prompt, independent of clients."""

from collections import deque
import hmac
import logging
import math
import re
import threading
import time

from aiohttp import web


_ID = re.compile(r"[a-zA-Z0-9_.:-]{1,96}")
TOKEN_HEADER = "x-ai-gateway-progress-key"
_PROGRESS_EVENTS = frozenset((
    "execution_start", "executing", "progress",
    "execution_success", "execution_error", "execution_interrupted",
))
_TERMINAL_EVENTS = frozenset(("execution_success", "execution_error", "execution_interrupted"))
_MAX_STEP = 1_000_000
_MAX_DURATION_MS = 7 * 24 * 60 * 60 * 1000


def _identifier(value):
    return isinstance(value, str) and _ID.fullmatch(value) is not None


def _counter(value):
    if type(value) in (int, float) and 0 <= value <= _MAX_STEP and int(value) == value:
        return int(value)
    return None


class GenerationProgress:
    def __init__(self, clock=time.monotonic):
        self.clock = clock
        self.lock = threading.Lock()
        self.prompt_id = None
        self.samples = deque(maxlen=6)
        self._reset_stage()

    def _reset_stage(self, node=None, display_node=None):
        self.node, self.display_node = node, display_node or node
        self.step = self.total = 0
        self.samples.clear()

    def observe(self, event, data):
        if event not in _PROGRESS_EVENTS or not isinstance(data, dict):
            return
        prompt_id = data.get("prompt_id")
        if not _identifier(prompt_id):
            return
        node = data.get("node")
        with self.lock:
            if event == "execution_start":
                self.prompt_id = prompt_id
                self._reset_stage()
            elif prompt_id != self.prompt_id:
                return
            elif event in _TERMINAL_EVENTS or event == "executing" and node is None:
                self.prompt_id = None
                self._reset_stage()
            elif event == "executing" and _identifier(node):
                display_node = data.get("display_node")
                self._reset_stage(node, display_node if _identifier(display_node) else None)
            elif event == "progress" and _identifier(node):
                step, total = _counter(data.get("value")), _counter(data.get("max"))
                if step is None or total is None or total <= 0 or step > total:
                    return
                if self.node is None:
                    self._reset_stage(node)
                elif node not in (self.node, self.display_node):
                    return
                if total != self.total or step < self.step:
                    self.samples.clear()
                if step > 0 and (not self.samples or step > self.samples[-1][0]):
                    self.samples.append((step, self.clock()))
                self.step, self.total = step, total

    def snapshot(self, prompt_id):
        with self.lock:
            if prompt_id != self.prompt_id or self.node is None:
                return None
            result = {"prompt_id": self.prompt_id, "node": self.display_node,
                      "step": self.step, "total": self.total}
            if len(self.samples) < 2:
                return result
            first_step, first_at = self.samples[0]
            last_step, last_at = self.samples[-1]
            per_step = (last_at - first_at) / (last_step - first_step)
            step_ms = round(per_step * 1000)
            if not 0 < step_ms <= _MAX_DURATION_MS:
                return result
            result["milliseconds_per_step"] = step_ms
            age = max(0, self.clock() - last_at)
            # A stalled stage is not about to finish just because the clock ran down.
            if self.step < self.total and age < max(15, 3 * per_step):
                remaining = math.ceil((per_step * (self.total - self.step) - min(age, per_step)) * 1000)
                if 0 < remaining <= _MAX_DURATION_MS:
                    result["remaining_milliseconds"] = remaining
            return result


def install_generation_progress(server, token):
    if not isinstance(token, str) or not 32 <= len(token) <= 256 or any(not 33 <= ord(c) <= 126 for c in token):
        raise ValueError("invalid generation progress key")
    tracker = GenerationProgress()
    send = server.send_sync
    secret = token.encode("ascii")

    async def status(request):
        if not hmac.compare_digest(request.headers.get(TOKEN_HEADER, "").encode("utf-8"), secret):
            raise web.HTTPNotFound()
        ids = request.query.getall("prompt_id", [])
        if len(request.query) != 1 or len(ids) != 1 or not _identifier(ids[0]):
            raise web.HTTPBadRequest()
        return web.json_response(tracker.snapshot(ids[0]), headers={"Cache-Control": "no-store"})

    def publish(event, data, sid=None):
        try:
            tracker.observe(event, data)
        except Exception:
            logging.getLogger(__name__).exception("Unable to record a generation progress event")
        return send(event, data, sid)

    server.routes.get("/ai-gateway/generation/progress")(status)
    server.send_sync = publish
