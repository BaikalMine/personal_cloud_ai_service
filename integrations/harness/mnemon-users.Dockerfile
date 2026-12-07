FROM ai-gateway-harness-admin:20261104-mnemon-r3 AS memory
FROM ai-gateway-harness-users:20261104-keyboard-editor-r1
USER root
COPY --from=memory /opt/mnemon-plugins/ /opt/mnemon-plugins/
COPY integrations/harness/mnemon-policy.mjs /opt/harness/mnemon-policy.mjs
COPY integrations/harness/mnemon-entry.mjs /opt/harness/mnemon-entry.mjs
COPY integrations/harness/mnemon.patch.yml /opt/harness/gateway-ui.patch.yml
RUN mv /opt/harness/users-entry.mjs /opt/harness/users-base-entry.mjs
COPY integrations/harness/mnemon-entry.mjs /opt/harness/users-entry.mjs
COPY integrations/harness/ui/ru-mnemon.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon.json
COPY integrations/harness/ui/ru-mnemon-extra.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-extra.json
COPY integrations/harness/ui/ru-mnemon-review.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-review.json
COPY integrations/harness/ui/ru-mnemon-versions.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-versions.json
COPY integrations/harness/ui/ru-mnemon-config.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-config.json
COPY integrations/harness/ui/ru-mnemon-spaces.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-spaces.json
COPY integrations/harness/ui/ru-mnemon-states.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-states.json
COPY integrations/harness/ui/ru-mnemon-settings.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-settings.json
COPY integrations/harness/ui/ru-mnemon-sync.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-sync.json
COPY integrations/harness/tools/patch-mnemon-component-labels.mjs /tmp/patch-mnemon-component-labels.mjs
RUN node /tmp/patch-mnemon-component-labels.mjs /opt/mnemon-plugins/node_modules/dsh-mnemon/lib/client.js
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
