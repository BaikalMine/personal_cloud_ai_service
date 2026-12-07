FROM ai-gateway-harness-admin:20261104-edit-recovery-r1
USER root
COPY --chown=node:node integrations/harness/ui/mobile.css /opt/harness/node_modules/@ai-gateway/harness-ui/mobile.css
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
