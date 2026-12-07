ARG BASE=ai-gateway-harness:krea-native-relay-20261118
FROM ${BASE} AS mnemon-manual
RUN --network=none --mount=type=bind,source=patch.mjs,target=/tmp/mnemon-patch.mjs \
    node /tmp/mnemon-patch.mjs

FROM ${BASE}
COPY --from=mnemon-manual --chmod=0644 /tmp/mnemon-manual.js /opt/mnemon-plugins/node_modules/dsh-mnemon/lib/index.js
