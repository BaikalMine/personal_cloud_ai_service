ARG GO_IMAGE=golang:1.26.6-alpine
ARG POSTGRES_IMAGE=postgres:16-alpine
FROM ${GO_IMAGE} AS go
FROM ${POSTGRES_IMAGE}
RUN apk add --no-cache gcc musl-dev
COPY --from=go /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
ENV GOPATH=/go
ENTRYPOINT ["/usr/bin/env", "-u", "PG_MAJOR", "-u", "PG_VERSION", "-u", "PG_SHA256", "-u", "PGDATA", "-u", "PG_LLVM_DEPS"]
