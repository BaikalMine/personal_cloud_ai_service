ARG HARNESS_BASE=ai-gateway-harness-admin:20261106-full-diff-r1
FROM ${HARNESS_BASE}
USER root
COPY tools/patch-document-wrap.mjs /tmp/patch-document-wrap.mjs
COPY tools/patch-document-wrap.test.mjs /tmp/patch-document-wrap.test.mjs
RUN node /tmp/patch-document-wrap.mjs /opt/harness/node_modules/@deepseek-ai/dsh-client-ui-deliverables/lib/client.js
RUN DIFF_CLIENT=/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-deliverables/lib/client.js node --test /tmp/patch-document-wrap.test.mjs
USER node
