ARG HARNESS_BASE
FROM ${HARNESS_BASE}
USER root
COPY --chown=node:node ui/index.mjs ui/approved-search.mjs ui/chat-memory-store.mjs ui/chat-memory-tools.mjs ui/chat-memory-http.mjs ui/chat-memory-client.js ui/ru-chat-memory.json ui/mobile.css /opt/harness/node_modules/@ai-gateway/harness-ui/
RUN node --check /opt/harness/node_modules/@ai-gateway/harness-ui/chat-memory-http.mjs && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
