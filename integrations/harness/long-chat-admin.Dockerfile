FROM ai-gateway-harness-admin:20261104-mnemon-r3
USER root
COPY --chown=node:node integrations/harness/model-policy.mjs integrations/harness/patch-durable-compact.mjs /opt/harness/
COPY --chown=node:node integrations/harness/ui/index.mjs integrations/harness/ui/private-diagnostics.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/
RUN node /opt/harness/patch-durable-compact.mjs
USER node
