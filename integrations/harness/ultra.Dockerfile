FROM ai-gateway-harness:20261016-harness-loras-r2
USER root
COPY --chown=node:node ui /opt/harness/node_modules/@ai-gateway/harness-ui
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-files-ui.mjs /opt/harness/node_modules \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-ultra-ui.mjs /opt/harness/node_modules \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-chat-ui.mjs /opt/harness/node_modules \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-compaction.mjs /opt/harness/node_modules \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
