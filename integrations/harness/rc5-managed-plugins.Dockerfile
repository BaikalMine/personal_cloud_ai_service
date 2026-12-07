FROM ai-gateway-harness:compat-rc5-plugins-test AS plugins
FROM ai-gateway-harness:compat-rc5-full
USER root
COPY --from=plugins --chown=node:node /opt/rc5-plugin-profile/profiles/web/node_modules/ /opt/managed-harness-plugins/node_modules/
COPY --chown=node:node managed-plugins.mjs managed-plugins-entry.mjs /opt/harness/
COPY --chown=node:node rc5-managed-plugins.patch.yml /opt/harness/gateway-ui.patch.yml
USER node
ENTRYPOINT ["node", "/opt/harness/managed-plugins-entry.mjs"]
