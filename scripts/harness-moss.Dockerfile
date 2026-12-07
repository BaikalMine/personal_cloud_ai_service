FROM ai-gateway-harness:20261016-harness-compact-r2
USER root
COPY --chown=node:node ui /opt/harness/node_modules/@ai-gateway/harness-ui
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-ultra-ui.mjs /opt/harness/node_modules \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
