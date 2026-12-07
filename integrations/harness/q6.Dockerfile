FROM ai-gateway-harness:0.2.1-alpha.2-task-retention-r1
COPY --chown=node:node model-policy.mjs /opt/harness/model-policy.mjs
