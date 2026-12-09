#!/bin/sh
# Build only; do not invoke the gateway daemon or any production endpoints.
set -eu
if [ "$#" -ne 2 ]; then printf '%s\n' 'usage: rebuild_gateway_r5.sh <verified runtime source> <fresh output directory>' >&2; exit 2; fi
src=$(realpath "$1")
out=$(realpath -m "$2")
[ -f "$src/go.mod" ] && [ -f "$src/cmd/gateway/main.go" ] && [ ! -e "$out" ]
go version | grep -q '^go version go1\.26\.6 linux/amd64$'
mkdir -m 700 "$out"
cd "$src"
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 GOFLAGS=-buildvcs=false
# This stamp came from the recorded original build, not current environment state.
go build -p 2 -trimpath -ldflags '-s -w -X ai-access-gateway/internal/buildinfo.Version=20261209-detailer-qwen4-r5 -X ai-access-gateway/internal/buildinfo.BuiltAt=2026-12-09T11:09:42Z -X ai-access-gateway/internal/buildinfo.Modified=true' -o "$out/gateway" ./cmd/gateway
cd "$out"
sha256sum gateway > rebuilt.sha256
cat rebuilt.sha256
printf '%s\n' '199047897ed35144902565294c888e2702d6d64652b6ca2cc58ebb058d85652a  gateway' > published.sha256
sha256sum -c published.sha256
