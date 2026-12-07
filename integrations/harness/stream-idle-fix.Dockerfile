FROM ai-gateway-harness:20261104-sidebar-fix-r1
USER root
COPY --chown=node:node entry.mjs model-policy.mjs /opt/harness/
USER node
