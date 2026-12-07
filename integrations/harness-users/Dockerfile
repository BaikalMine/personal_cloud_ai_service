ARG BASE_IMAGE=ai-gateway-harness-admin:0.2.2-rc.1-build-r1
FROM ${BASE_IMAGE}
USER root
ENV NARB_DISABLE_NATIVE_CACHE=1
RUN apk add --no-cache iptables
COPY integrations/harness-users /opt/harness-users
RUN sed -i 's/\r$//' /opt/harness-users/start.sh
COPY integrations/harness/entry.mjs /opt/harness/users-base-entry.mjs
COPY integrations/harness/mnemon-entry.mjs /opt/harness/users-entry.mjs
COPY integrations/harness/ui/workspace-files.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/workspace-files.mjs
COPY integrations/harness/ui/index.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/index.mjs
COPY integrations/harness/ui/client.template.js /opt/harness/node_modules/@ai-gateway/harness-ui/client.template.js
RUN node /opt/harness/node_modules/@ai-gateway/harness-ui/build.mjs
WORKDIR /opt/harness-users
ENTRYPOINT ["/bin/sh", "/opt/harness-users/start.sh"]
