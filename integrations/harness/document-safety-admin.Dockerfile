FROM ai-gateway-harness-admin:20261105-long-chat-r1
USER root
COPY --chown=node:node integrations/harness/ui/index.mjs integrations/harness/ui/private-diagnostics.mjs integrations/harness/ui/document-safety.mjs integrations/harness/ui/document-vault.mjs integrations/harness/ui/task-lease.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/
COPY --chown=node:node integrations/harness/large-bash-transport.mjs integrations/harness/patch-large-bash.mjs /opt/harness/
RUN node /opt/harness/patch-large-bash.mjs
ENV HARNESS_DOCUMENT_PROTECTION=true
USER node
