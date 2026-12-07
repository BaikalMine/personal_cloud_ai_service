FROM ai-gateway-harness-ultra:20261019-harness-moss-r1
USER root
COPY --chown=1000:1000 integrations/harness-ultra/retention.py /app/retention.py
USER 1000:1000
HEALTHCHECK NONE
ENTRYPOINT ["/usr/bin/python3", "-u", "/app/retention.py"]
