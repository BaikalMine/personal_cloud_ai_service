FROM ai-gateway-harness:20261104-local-stream-r3
USER root
COPY --chown=node:node patch-enter-behavior.mjs /opt/harness/
COPY --chown=node:node ui/mobile.css /opt/harness/node_modules/@ai-gateway/harness-ui/mobile.css
RUN node /opt/harness/patch-enter-behavior.mjs && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
