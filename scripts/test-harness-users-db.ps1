$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$name = 'harness-users-db-qa-20261028'
$created = $false
try {
    docker run --rm --mount "type=bind,source=$root,target=/src,readonly" --mount type=volume,source=ai-gateway-go-mod,target=/go/pkg/mod -e GOPATH=/go -w /src ai-gateway-release-postgres-tests:20260913 go mod download
    if ($LASTEXITCODE) { throw 'Test dependencies could not be prepared' }
    docker run -d --rm --name $name --network none --tmpfs /var/lib/postgresql/data:rw,size=512m -e POSTGRES_PASSWORD=harness-users-fixture-only postgres:16-alpine
    if ($LASTEXITCODE) { throw 'Test database start failed' }
    $created = $true
    for ($i=0; $i -lt 40; $i++) {
        docker exec $name pg_isready -h 127.0.0.1 -U postgres *> $null
        if (!$LASTEXITCODE) { break }
        Start-Sleep -Milliseconds 500
    }
    docker run --rm --network "container:$name" --mount "type=bind,source=$root,target=/src,readonly" --mount type=volume,source=ai-gateway-go-mod,target=/go/pkg/mod --mount type=volume,source=ai-gateway-f04-go-build-cache,target=/go-build -e GOPATH=/go -e GOCACHE=/go-build -e GOPROXY=off -e TEST_DATABASE_URL=postgres://postgres:harness-users-fixture-only@127.0.0.1:5432/postgres?sslmode=disable -w /src ai-gateway-release-postgres-tests:20260913 go test ./internal/store -count=1 -timeout=15m
    if ($LASTEXITCODE) { throw 'Database migration or permission/invite integration failed' }
} finally {
    if ($created) { docker rm -f $name }
}
