ARG BASE_IMAGE=ai-gateway-harness:0.2.1-rc.5-build-r1
FROM ${BASE_IMAGE}
USER root
RUN mkdir -p /app /data && chown -R 1000:1000 /app /data
COPY --chown=1000:1000 server.py builder.py history.py workflow.py resolution.py moss.py output_names.py /app/
COPY --chown=1000:1000 README.md WORKFLOW.md test_service.py test_history.py test_workflow.py test_resolution.py resolution-cases.json Dockerfile /app/
COPY --chown=1000:1000 test_moss.py /app/
COPY --chown=1000:1000 check_parity.py check_modes_parity.py /app/
COPY --chown=1000:1000 graphs /app/graphs
COPY --chown=1000:1000 reference /app/reference
USER 1000:1000
WORKDIR /app
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 ULTRA_PORT=8097
ENTRYPOINT ["/usr/bin/python3", "/app/server.py"]
HEALTHCHECK --interval=15s --timeout=3s --start-period=15s CMD ["/usr/bin/python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8097/healthz',timeout=2).read()"]
