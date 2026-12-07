FROM ai-gateway-harness:rc5-plugin-ru-r1
USER root
COPY --chown=node:node ui/mobile.css /opt/harness/node_modules/@ai-gateway/harness-ui/mobile.css
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
