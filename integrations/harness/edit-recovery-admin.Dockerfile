FROM ai-gateway-harness:20261104-enter-r1
COPY --chown=node:node integrations/harness/ui/index.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs
RUN node --check /opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs
