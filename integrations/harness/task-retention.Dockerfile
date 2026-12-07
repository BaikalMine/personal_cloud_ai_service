FROM ai-gateway-harness:0.2.1-alpha.2-rea-timeout-r1
COPY --chown=node:node ui/index.mjs ui/task-lease.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/
COPY --chown=node:node tools/patch-task-session.mjs /opt/harness/patch-task-session.mjs
RUN node /opt/harness/patch-task-session.mjs
