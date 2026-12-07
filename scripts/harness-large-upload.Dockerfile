FROM ai-gateway-harness:20261019-harness-moss-r1
USER root
COPY --chown=node:node ui /opt/harness/node_modules/@ai-gateway/harness-ui
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
