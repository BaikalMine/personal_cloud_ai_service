FROM python:3.12-slim@sha256:09f7da3bc104798d0afb40bc08d23ab2da20a76130cec1f2ef170848f5d85217

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    HF_HOME=/models \
    FALCONS_MODEL_PATH=/opt/falcons \
    NUDENET_MODEL_PATH=/opt/nudenet/640m.onnx \
    OPENBLAS_NUM_THREADS=2

RUN adduser --disabled-password --gecos "" --uid 10001 appuser
WORKDIR /app
COPY requirements.txt ./
RUN pip install --no-cache-dir --index-url https://download.pytorch.org/whl/cpu torch==2.13.0
RUN python -m pip install --no-cache-dir --upgrade pip==26.2.1 setuptools==83.0.0
RUN pip install --no-cache-dir -r requirements.txt
RUN python -c "from huggingface_hub import snapshot_download; snapshot_download('Falconsai/nsfw_image_detection',revision='96cb0d0342c7afb80cab76ecc58b265fa44da256',local_dir='/opt/falcons',allow_patterns=['config.json','preprocessor_config.json','model.safetensors'])"
RUN mkdir -p /opt/nudenet && python -c "import urllib.request,hashlib,pathlib; req=urllib.request.Request('https://api.github.com/repos/notAI-tech/NudeNet/releases/assets/176832019',headers={'Accept':'application/octet-stream'}); data=urllib.request.urlopen(req,timeout=120).read(); assert len(data)==103538690 and hashlib.sha256(data).hexdigest()=='04fe3d77980780c1f8297dc6d7f942fd5b3abe6942a188f742a85241e4f634eb'; pathlib.Path('/opt/nudenet/640m.onnx').write_bytes(data)"
COPY app.py worker.py policy.py ./
COPY MODEL_NOTICES.md ./
RUN mkdir -p /models && chown -R appuser:appuser /app /models
USER appuser
EXPOSE 8080
ENTRYPOINT ["python", "-m", "uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8080"]
