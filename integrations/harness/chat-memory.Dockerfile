ARG HARNESS_BASE
FROM ${HARNESS_BASE}
USER root
COPY --chown=node:node ui/index.mjs ui/private-diagnostics.mjs ui/chat-memory-store.mjs ui/chat-memory-tools.mjs ui/chat-memory-http.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/
RUN node --check /opt/harness/node_modules/@ai-gateway/harness-ui/chat-memory-tools.mjs
USER node
