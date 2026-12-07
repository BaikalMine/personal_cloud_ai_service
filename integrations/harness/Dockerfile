FROM node:24-alpine@sha256:e67514e5d0f6c46656005e1b693b2ec9d52e80b641307de684d4a015ba7a4eaf AS plugins
WORKDIR /opt/pnpm
COPY locks/pnpm/package.json locks/pnpm/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
WORKDIR /opt/managed-harness-plugins
COPY locks/plugins/package.json locks/plugins/pnpm-lock.yaml ./
RUN /opt/pnpm/node_modules/.bin/pnpm install --frozen-lockfile --ignore-scripts --config.auto-install-peers=false

FROM node:24-alpine@sha256:e67514e5d0f6c46656005e1b693b2ec9d52e80b641307de684d4a015ba7a4eaf
RUN apk add --no-cache bash git python3 py3-pip py3-wheel py3-setuptools python3-dev build-base cmake ninja pkgconf libffi-dev openssl-dev curl ripgrep openjdk21-jdk gcompat libstdc++ unzip procps \
    && mkdir -p /opt/harness /opt/rea /opt/ghidra /data/dsh /workspace \
    && chown -R node:node /opt/harness /opt/rea /data /workspace
WORKDIR /opt/harness
COPY --chown=node:node locks/harness-022/package.json locks/harness-022/package-lock.json ./
USER node
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY --chown=node:node locks/rea/package.json locks/rea/package-lock.json /opt/rea/
RUN npm ci --prefix /opt/rea --ignore-scripts --no-audit --no-fund
USER root
COPY --from=ghidra ghidra_12.1.4_PUBLIC_20260921.zip /tmp/ghidra.zip
RUN echo 'ddac49f903da9d5bac833e5cc79395098b9c33cfd3279be5f31bd00387d2d4db  /tmp/ghidra.zip' | sha256sum -c - \
    && unzip -q /tmp/ghidra.zip -d /opt/ghidra && rm /tmp/ghidra.zip
COPY locks/mnemon/ /opt/mnemon-plugins/
RUN npm ci --prefix /opt/mnemon-plugins --ignore-scripts --legacy-peer-deps --omit=dev --no-audit --no-fund \
    && mkdir -p /opt/mnemon-plugins/node_modules/@deepseek-ai \
    && ln -s /opt/harness/node_modules/@deepseek-ai/cordis /opt/mnemon-plugins/node_modules/@deepseek-ai/cordis \
    && ln -s /opt/harness/node_modules/@deepseek-ai/dsh-app-boot /opt/mnemon-plugins/node_modules/@deepseek-ai/dsh-app-boot \
    && ln -s /opt/harness/node_modules/@deepseek-ai/dsh-typert-protocol /opt/mnemon-plugins/node_modules/@deepseek-ai/dsh-typert-protocol
COPY --chown=node:node . ./integration/
COPY --chown=node:node entry.mjs model-policy.mjs python-env.mjs rea-mcp.mjs rea-call.mjs rea.patch.yml local-model-fetch.mjs large-bash-transport.mjs mnemon-entry.mjs mnemon-policy.mjs ./
COPY --chown=node:node tools/private-diagnostics-report.mjs ./
COPY --chown=node:node ui ./node_modules/@ai-gateway/harness-ui
ARG HARNESS_MANAGED_SETTINGS_ORIGINS=""
RUN node ./integration/tools/apply-runtime-022.mjs \
    && node ./integration/tools/apply-ui-022.mjs \
    && node ./integration/tools/patch-mnemon-component-labels.mjs /opt/mnemon-plugins/node_modules/dsh-mnemon/lib/client.js \
    && node ./integration/tools/patch-mnemon-capacity-label.mjs \
    && HARNESS_SETTINGS_CLIENT_PATH=/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-settings/lib/client.js node ./node_modules/@ai-gateway/harness-ui/build.mjs \
    && chown -R node:node /opt/harness/node_modules/@ai-gateway
COPY --from=plugins --chown=node:node /opt/managed-harness-plugins/node_modules/ /opt/managed-harness-plugins/node_modules/
COPY --chown=node:node tools/verify-plugin-locales.mjs ./tools/
COPY --chown=node:node locale-reference ./locale-reference/
RUN node ./tools/verify-plugin-locales.mjs /opt/managed-harness-plugins/node_modules /opt/harness/node_modules/@ai-gateway/harness-ui
COPY --chown=node:node managed-plugins.mjs managed-plugins-entry.mjs ./
COPY --chown=node:node mnemon.patch.yml ./gateway-ui.patch.yml
ENV DSH_HOME=/data/dsh HOME=/workspace HARNESS_PYTHON_ENV=true HARNESS_PRIVATE_DIAGNOSTICS=true HARNESS_DOCUMENT_PROTECTION=true PIP_REQUIRE_VIRTUALENV=true \
    PIP_DISABLE_PIP_VERSION_CHECK=1 CMAKE_BUILD_PARALLEL_LEVEL=2 PATH=/workspace/.venv/bin:$PATH \
    GHIDRA_INSTALL_DIR=/opt/ghidra/ghidra_12.1.4_PUBLIC JAVA_HOME=/usr/lib/jvm/java-21-openjdk
WORKDIR /workspace
USER node
ENTRYPOINT ["node", "/opt/harness/mnemon-entry.mjs"]
