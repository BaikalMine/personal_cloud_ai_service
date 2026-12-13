from contextlib import asynccontextmanager
from io import BytesIO
import json
import asyncio
import subprocess
import sys

from fastapi import FastAPI, HTTPException, Request
from PIL import Image, UnidentifiedImageError
from starlette.concurrency import run_in_threadpool
from policy import score, POLICY_VERSION


MAX_IMAGE_BYTES = 64 * 1024 * 1024
MAX_IMAGE_PIXELS = 64_000_000
MAX_IMAGE_SIDE = 16_384


@asynccontextmanager
async def lifespan(_: FastAPI):
    yield


app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)
worker_lock = asyncio.Lock()


@app.get("/healthz")
async def healthz():
    return {"ok": True, "model_loaded": False, "policy": POLICY_VERSION}


@app.post("/classify")
async def classify(request: Request):
    content_type = request.headers.get("content-type", "").split(";", 1)[0].lower()
    if content_type not in {"image/jpeg", "image/png", "image/webp", "video/mp4", "video/webm", "video/quicktime"}:
        raise HTTPException(status_code=415, detail="unsupported image type")
    body = bytearray()
    async for chunk in request.stream():
        if len(body) + len(chunk) > MAX_IMAGE_BYTES:
            raise HTTPException(status_code=413, detail="unsupported media size")
        body.extend(chunk)
    if not body or len(body) > MAX_IMAGE_BYTES:
        raise HTTPException(status_code=413, detail="unsupported image size")
    if content_type.startswith("image/"):
        try:
            with Image.open(BytesIO(body)) as image:
                width, height = image.size
                if (width <= 0 or height <= 0 or width > MAX_IMAGE_SIDE
                        or height > MAX_IMAGE_SIDE or width * height > MAX_IMAGE_PIXELS):
                    raise HTTPException(status_code=413, detail="unsupported image dimensions")
                if getattr(image, "n_frames", 1) != 1:
                    raise HTTPException(status_code=415, detail="animated image requires video moderation")
                image.verify()
        except (UnidentifiedImageError, OSError, SyntaxError) as error:
            raise HTTPException(status_code=400, detail="invalid image") from error
    if worker_lock.locked():
        raise HTTPException(status_code=503, detail="moderator busy")
    try:
        async with worker_lock:
            worker = await run_in_threadpool(subprocess.run,
                [sys.executable, "worker.py", content_type], input=body,
                capture_output=True, timeout=70, check=False)
    except subprocess.TimeoutExpired as error:
        raise HTTPException(status_code=504, detail="classification timed out") from error
    if worker.returncode == 2:
        raise HTTPException(status_code=415, detail="unsupported media")
    if worker.returncode != 0:
        raise HTTPException(status_code=500, detail="classification worker failed")
    try:
        result = json.loads(worker.stdout)
        score(result["nsfw_score"])
        if not isinstance(result["sensitive"], bool) or result["policy"] != POLICY_VERSION:
            raise ValueError("invalid moderation policy result")
    except (KeyError, TypeError, ValueError, json.JSONDecodeError) as error:
        raise HTTPException(status_code=500, detail="invalid classification response") from error
    return result
