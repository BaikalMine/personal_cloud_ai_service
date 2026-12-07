FROM ai-gateway-harness-admin:20261104-keyboard-editor-r1
USER root
COPY integrations/harness/locks/mnemon/ /opt/mnemon-plugins/
RUN cd /opt/mnemon-plugins && npm ci --ignore-scripts --legacy-peer-deps --omit=dev --no-audit --no-fund \
    && mkdir -p node_modules/@deepseek-ai \
    && ln -s /opt/harness/node_modules/@deepseek-ai/cordis node_modules/@deepseek-ai/cordis \
    && ln -s /opt/harness/node_modules/@deepseek-ai/dsh-app-boot node_modules/@deepseek-ai/dsh-app-boot \
    && ln -s /opt/harness/node_modules/@deepseek-ai/dsh-typert-protocol node_modules/@deepseek-ai/dsh-typert-protocol
COPY --chown=node:node integrations/harness/mnemon-policy.mjs integrations/harness/mnemon-entry.mjs /opt/harness/
COPY --chown=node:node integrations/harness/mnemon.patch.yml /opt/harness/gateway-ui.patch.yml
COPY --chown=node:node integrations/harness/ui/ru-mnemon.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-extra.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-extra.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-review.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-review.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-versions.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-versions.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-config.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-config.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-spaces.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-spaces.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-states.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-states.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-settings.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-settings.json
COPY --chown=node:node integrations/harness/ui/ru-mnemon-sync.json /opt/harness/node_modules/@ai-gateway/harness-ui/ru-mnemon-sync.json
COPY integrations/harness/tools/patch-mnemon-component-labels.mjs /tmp/patch-mnemon-component-labels.mjs
RUN node /tmp/patch-mnemon-component-labels.mjs /opt/mnemon-plugins/node_modules/dsh-mnemon/lib/client.js
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
USER node
ENTRYPOINT ["node", "/opt/harness/mnemon-entry.mjs"]
