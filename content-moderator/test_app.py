import asyncio
from io import BytesIO
import json
import subprocess
import unittest
from unittest.mock import patch

from fastapi import HTTPException
from PIL import Image
from starlette.requests import Request

import app
from policy import POLICY_VERSION


def request(body, content_type="image/png"):
    async def receive():
        return {"type": "http.request", "body": body, "more_body": False}
    return Request({"type": "http", "method": "POST", "path": "/classify",
                    "headers": [(b"content-type", content_type.encode())]}, receive)


class ServiceTest(unittest.IsolatedAsyncioTestCase):
    def setUp(self):
        app.worker_lock = asyncio.Lock()
        payload = BytesIO()
        Image.new("RGB", (16, 16), "white").save(payload, format="PNG")
        self.payload = payload.getvalue()

    async def test_valid_local_detection(self):
        result = {"nsfw_score": 0.001, "sensitive": True, "policy": POLICY_VERSION}
        with patch("app.subprocess.run", return_value=subprocess.CompletedProcess([], 0, json.dumps(result).encode())):
            self.assertEqual(await app.classify(request(self.payload)), result)

    async def test_bad_outputs_fail_closed(self):
        for result in ({}, {"nsfw_score": None}, {"nsfw_score": 0.1, "sensitive": "false", "policy": POLICY_VERSION},
                       {"nsfw_score": 0.1, "sensitive": False, "policy": "old"}):
            with self.subTest(result=result), patch("app.subprocess.run", return_value=subprocess.CompletedProcess([], 0, json.dumps(result).encode())):
                with self.assertRaises(HTTPException) as caught:
                    await app.classify(request(self.payload))
                self.assertEqual(caught.exception.status_code, 500)

    async def test_worker_failure_and_unsupported_media(self):
        for code, status in ((1, 500), (2, 415)):
            with self.subTest(code=code), patch("app.subprocess.run", return_value=subprocess.CompletedProcess([], code, b"")):
                with self.assertRaises(HTTPException) as caught:
                    await app.classify(request(b"video", "video/mp4"))
                self.assertEqual(caught.exception.status_code, status)

    async def test_timeout_releases_worker(self):
        with patch("app.subprocess.run", side_effect=subprocess.TimeoutExpired("worker", 70)):
            with self.assertRaises(HTTPException) as caught:
                await app.classify(request(self.payload))
        self.assertEqual(caught.exception.status_code, 504)
        self.assertFalse(app.worker_lock.locked())

    async def test_busy_keeps_health_responsive(self):
        async with app.worker_lock:
            self.assertTrue((await app.healthz())["ok"])
            with self.assertRaises(HTTPException) as caught:
                await app.classify(request(self.payload))
            self.assertEqual(caught.exception.status_code, 503)

    async def test_invalid_media_never_starts_worker(self):
        with patch("app.subprocess.run") as worker:
            with self.assertRaises(HTTPException) as caught:
                await app.classify(request(b"not an image"))
            self.assertEqual(caught.exception.status_code, 400)
            worker.assert_not_called()


if __name__ == "__main__":
    unittest.main()
