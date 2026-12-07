FROM ai-gateway-harness:20261027-harness-large-upload-r1
USER root
COPY --chown=node:node ui /opt/harness/node_modules/@ai-gateway/harness-ui
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-upload-ui.mjs /opt/harness/node_modules \
 && node --check /opt/harness/node_modules/@deepseek-ai/dsh-client-ui-attachment/lib/client.js \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
