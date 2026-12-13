param(
    [Parameter(Mandatory = $true)][string]$DockerEndpoint,
    [Parameter(Mandatory = $true)][string]$BuildImage,
    [string]$PostgresImage = 'postgres:16-alpine@sha256:fd1e8d0274f13f5a03a2673a207b28e14823c2f2efc3ca4bb4197c8a9f841bdc'
)

$ErrorActionPreference = 'Stop'
if ($DockerEndpoint -cnotmatch '^(npipe:////\./pipe/[A-Za-z0-9_.-]{1,128}|unix:///[^\s]+)$') {
    throw 'An explicit local Docker socket or named pipe is required.'
}
$projectRoot = Split-Path -Parent $PSScriptRoot
$fixture = [guid]::NewGuid().ToString('N').Substring(0, 24)
$label = "com.ai.gateway.release-archive-test=$fixture"
$testImage = "ai-gateway-release-archive-test:$fixture"
$savedDocker = @{}
foreach ($entry in Get-ChildItem Env: | Where-Object Name -like 'DOCKER_*') {
    $savedDocker[$entry.Name] = $entry.Value
    [Environment]::SetEnvironmentVariable($entry.Name, $null, 'Process')
}

try {
    & docker --host $DockerEndpoint image inspect $BuildImage *> $null
    if ($LASTEXITCODE -ne 0) { throw 'The local Go build image is unavailable.' }
    $postgresID = (& docker --host $DockerEndpoint image inspect --format '{{json .Id}}' $PostgresImage | ConvertFrom-Json)
    if ($LASTEXITCODE -ne 0 -or $postgresID -cnotmatch '^sha256:[a-f0-9]{64}$') { throw 'The local PostgreSQL image is unavailable.' }
    & docker --host $DockerEndpoint build --pull=false --label $label --build-arg "GO_IMAGE=$BuildImage" --build-arg "POSTGRES_IMAGE=$PostgresImage" `
        --file (Join-Path $PSScriptRoot 'release-postgres-test.Dockerfile') --tag $testImage $projectRoot
    if ($LASTEXITCODE -ne 0) { throw 'Cannot build the PostgreSQL archive test image.' }
    $testID = (& docker --host $DockerEndpoint image inspect --format '{{json .Id}}' $testImage | ConvertFrom-Json)
    if ($LASTEXITCODE -ne 0 -or $testID -cnotmatch '^sha256:[a-f0-9]{64}$') { throw 'Cannot identify the archive test image.' }
    & docker --host $DockerEndpoint run --rm --pull=never --network bridge --label $label `
        --mount "type=bind,source=$projectRoot,target=/src,readonly" --mount 'type=volume,source=ai-gateway-go-mod,target=/go/pkg/mod' `
        --env GOPROXY=https://proxy.golang.org --env GOSUMDB=sum.golang.org --workdir /src $testID go mod download
    if ($LASTEXITCODE -ne 0) { throw 'Cannot prepare checksum-verified archive test dependencies.' }
    $postgres = (& docker --host $DockerEndpoint run --detach --pull=never --network none --label $label `
        --tmpfs '/var/lib/postgresql/data:rw' --env POSTGRES_PASSWORD=release-archive-fixture-only `
        --env 'POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 --auth-local=trust' $postgresID)
    if ($LASTEXITCODE -ne 0 -or $postgres -cnotmatch '^[a-f0-9]{64}$') { throw 'Cannot create the isolated archive test database.' }
    $ready = $false
    $deadline = [DateTime]::UtcNow.AddSeconds(30)
    while ([DateTime]::UtcNow -lt $deadline) {
        & docker --host $DockerEndpoint exec $postgres pg_isready --host 127.0.0.1 --username postgres *> $null
        if ($LASTEXITCODE -eq 0) { $ready = $true; break }
        Start-Sleep -Milliseconds 250
    }
    if (-not $ready) { throw 'The isolated archive test database did not become ready.' }
    & docker --host $DockerEndpoint run --rm --pull=never --network "container:$postgres" --label $label `
        --mount "type=bind,source=$projectRoot,target=/src,readonly" --mount 'type=volume,source=ai-gateway-go-mod,target=/go/pkg/mod' `
        --mount 'type=volume,source=ai-gateway-f04-go-build-cache,target=/go-build' --env GOCACHE=/go-build --env GOPROXY=off `
        --env 'TEST_DATABASE_URL=postgres://postgres:release-archive-fixture-only@127.0.0.1:5432/postgres?sslmode=disable' `
        --env TEST_RELEASE_PG_DUMP=/usr/local/bin/pg_dump --env TEST_RELEASE_PG_RESTORE=/usr/local/bin/pg_restore `
        --workdir /src $testID go test -race -count=2 -timeout=30m -run '^Test(PostgreSQLDump|PostgreSQLDatabase|DatabaseArchive|HostDatabaseArchive|DatabaseTarget|HostDatabaseTarget|DatabaseRestore|HostDatabaseRestore|DatabaseWriter|DatabaseProcess|RuntimeRestore|RuntimeDriverValue)' -v ./internal/release ./internal/database
    if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL archive, restore, TLS or process-crash checks failed.' }
} finally {
  try {
    foreach ($kind in @('container', 'image')) {
        if ($kind -eq 'container') { $ids = @(& docker --host $DockerEndpoint container ls --all --quiet --no-trunc --filter "label=$label") }
        else { $ids = @(& docker --host $DockerEndpoint image ls --quiet --no-trunc --filter "label=$label") }
        if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect archive test fixture cleanup.' }
        foreach ($id in $ids | Select-Object -Unique) {
            if ($id -cnotmatch '^(sha256:)?[a-f0-9]{64}$') { throw 'Unexpected archive fixture resource ID.' }
            $labels = (& docker --host $DockerEndpoint $kind inspect --format '{{json .Config.Labels}}' $id | ConvertFrom-Json)
            if ($LASTEXITCODE -ne 0 -or $labels.'com.ai.gateway.release-archive-test' -cne $fixture) { throw 'Archive fixture ownership changed.' }
            if ($kind -eq 'container') { & docker --host $DockerEndpoint container rm --force $id | Out-Null }
            else { & docker --host $DockerEndpoint image rm $id | Out-Null }
            if ($LASTEXITCODE -ne 0) { throw 'Cannot remove an owned archive fixture.' }
        }
    }
  } finally {
    foreach ($name in $savedDocker.Keys) { [Environment]::SetEnvironmentVariable($name, $savedDocker[$name], 'Process') }
  }
}
