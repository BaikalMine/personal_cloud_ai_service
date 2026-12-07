FROM ai-gateway-harness:0.2.1-alpha.2-q6-r1
USER root
RUN apk add --no-cache py3-pip py3-wheel py3-setuptools python3-dev build-base cmake ninja pkgconf libffi-dev openssl-dev
COPY --chown=node:node entry.mjs python-env.mjs /opt/harness/
COPY --chown=node:node ui/index.mjs ui/agent-environment.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/
ENV HARNESS_PYTHON_ENV=true PIP_REQUIRE_VIRTUALENV=true PIP_DISABLE_PIP_VERSION_CHECK=1 \
    CMAKE_BUILD_PARALLEL_LEVEL=2 PATH=/workspace/.venv/bin:$PATH
USER node
