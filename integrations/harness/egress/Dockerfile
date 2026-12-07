FROM node:24-alpine@sha256:e67514e5d0f6c46656005e1b693b2ec9d52e80b641307de684d4a015ba7a4eaf
RUN apk add --no-cache squid
COPY squid.conf /etc/squid/harness.conf
COPY start.mjs /opt/egress/start.mjs
USER squid
ENTRYPOINT ["node", "/opt/egress/start.mjs"]
