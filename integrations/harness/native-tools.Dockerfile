FROM ai-gateway-harness:0.2.1-alpha.2-rea-r4
COPY --chown=node:node integrations/harness/ui/index.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs
COPY --chown=node:node integrations/harness/model-policy.mjs /opt/harness/model-policy.mjs
