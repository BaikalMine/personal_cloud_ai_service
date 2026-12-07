ARG HARNESS_BASE
FROM ${HARNESS_BASE}
USER root
COPY tools/patch-auto-continue.mjs /tmp/patch-auto-continue.mjs
RUN node /tmp/patch-auto-continue.mjs /opt/harness/node_modules/@deepseek-ai/dsh-agent-loop/lib/index.js && node --check /opt/harness/node_modules/@deepseek-ai/dsh-agent-loop/lib/index.js
USER node
