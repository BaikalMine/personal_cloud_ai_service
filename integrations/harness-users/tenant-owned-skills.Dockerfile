ARG BASE_IMAGE
FROM ${BASE_IMAGE}
USER root
COPY --chown=0:0 tenant-owned-skills.mjs /opt/harness-users/
RUN --network=none node /opt/harness-users/tenant-owned-skills.mjs
USER 0:0
