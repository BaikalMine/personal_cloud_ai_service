FROM ai-gateway-harness-users:20261104-multiline-stream-r2
COPY --chown=node:node integrations/harness/ui/index.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs
RUN node --check /opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs
