FROM ai-gateway-harness:20261016-harness-loras-r2
USER root
COPY ui /opt/harness/node_modules/@ai-gateway/harness-ui
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/patch-files-ui.mjs /opt/harness/node_modules \
 && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
