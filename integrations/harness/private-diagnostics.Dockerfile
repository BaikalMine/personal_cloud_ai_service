FROM ai-gateway-harness-admin:20261105-long-chat-r1
ENV HARNESS_PRIVATE_DIAGNOSTICS=true
COPY --chown=node:node integrations/harness/ui/index.mjs integrations/harness/ui/private-diagnostics.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/
COPY --chown=node:node integrations/harness/tools/private-diagnostics-report.mjs /opt/harness/private-diagnostics-report.mjs
RUN node --check /opt/harness/node_modules/@ai-gateway/harness-ui/private-diagnostics.mjs
