FROM ai-gateway-harness-users:0.2.1-rc.5-build-r1
USER root
COPY --chown=node:node integrations/harness/entry.mjs /opt/harness/users-entry.mjs
COPY --chown=node:node integrations/harness/model-policy.mjs integrations/harness/local-model-fetch.mjs integrations/harness/patch-local-model-fetch.mjs integrations/harness/patch-enter-behavior.mjs /opt/harness/
COPY --chown=node:node integrations/harness/ui/mobile.css /opt/harness/node_modules/@ai-gateway/harness-ui/mobile.css
COPY integrations/harness-users/server.mjs /opt/harness-users/server.mjs
RUN node /opt/harness/patch-local-model-fetch.mjs && node /opt/harness/patch-enter-behavior.mjs && node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
