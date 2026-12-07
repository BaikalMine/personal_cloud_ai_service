FROM ai-gateway-harness:20261104-stream-idle-r1
USER root
COPY --chown=node:node local-model-fetch.mjs patch-local-model-fetch.mjs /opt/harness/
RUN node /opt/harness/patch-local-model-fetch.mjs
USER node
