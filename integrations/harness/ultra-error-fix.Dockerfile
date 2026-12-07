ARG HARNESS_BASE
FROM ${HARNESS_BASE}
USER root
COPY --chown=node:node ui/ultra-client.mjs ui/ultra-tool.mjs ui/ultra-progress.mjs ui/ultra-client-ui.js ui/ru-ultra.json /opt/harness/node_modules/@ai-gateway/harness-ui/
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
