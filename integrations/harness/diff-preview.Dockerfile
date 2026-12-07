ARG HARNESS_BASE
FROM ${HARNESS_BASE}
USER root
COPY patch-diff-preview.mjs /tmp/patch-diff-preview.mjs
RUN node /tmp/patch-diff-preview.mjs /opt/harness/node_modules/@deepseek-ai/dsh-client-ui-tool/lib/client.js \
    && node --check /opt/harness/node_modules/@deepseek-ai/dsh-client-ui-tool/lib/client.js
USER node
