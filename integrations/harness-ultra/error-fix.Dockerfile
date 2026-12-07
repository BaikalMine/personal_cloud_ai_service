FROM ai-gateway-harness-ultra:20261019-harness-moss-r1
USER root
COPY --chown=1000:1000 server.py /app/server.py
USER 1000:1000
