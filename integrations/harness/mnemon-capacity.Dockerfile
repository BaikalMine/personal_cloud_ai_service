ARG HARNESS_BASE
FROM ${HARNESS_BASE}
USER root
COPY --chown=node:node mnemon.patch.yml /opt/harness/gateway-ui.patch.yml
COPY --chown=node:node ui/ru-mnemon-extra.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-extra.json
COPY tools/patch-mnemon-capacity-label.mjs /tmp/patch-mnemon-capacity-label.mjs
RUN node /tmp/patch-mnemon-capacity-label.mjs
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
