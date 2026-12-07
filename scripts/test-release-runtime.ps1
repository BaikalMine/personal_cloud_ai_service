param(
    [Parameter(Mandatory = $true)][string]$DockerEndpoint,
    [Parameter(Mandatory = $true)][string]$BuildImage,
    [string]$PostgresImage = 'postgres:16-alpine'
)

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT') { throw 'This native release-runtime gate requires Windows and a local Linux Docker Engine.' }
if ($DockerEndpoint -cnotmatch '^npipe:////\./pipe/[A-Za-z0-9_.-]{1,128}$') { throw 'An explicit local Docker named pipe is required.' }
$projectRoot = Split-Path -Parent $PSScriptRoot
$fixture = [guid]::NewGuid().ToString('N').Substring(0, 24)
$temporaryRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$work = Join-Path $temporaryRoot ('gateway-release-runtime-test-' + $fixture)
New-Item -ItemType Directory -Path $work | Out-Null
$saved = @{}
$variables = @('RELEASE_DOCKER_TESTS', 'RELEASE_DOCKER_ENDPOINT', 'RELEASE_DOCKER_SOURCE', 'RELEASE_DOCKER_BUILD_IMAGE',
    'RELEASE_DOCKER_POSTGRES_IMAGE', 'RELEASE_DOCKER_TOOL', 'RELEASE_DOCKER_FIXTURE_ID', 'TMP', 'TEMP')
foreach ($name in $variables) { $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
foreach ($entry in Get-ChildItem Env: | Where-Object Name -like 'DOCKER_*') {
    $saved[$entry.Name] = $entry.Value
    [Environment]::SetEnvironmentVariable($entry.Name, $null, 'Process')
}

try {
    $buildID = (& docker --host $DockerEndpoint image inspect --format '{{json .Id}}' $BuildImage | ConvertFrom-Json)
    if ($LASTEXITCODE -ne 0 -or $buildID -cnotmatch '^sha256:[a-f0-9]{64}$') { throw 'The local build image is unavailable.' }
    $postgresID = (& docker --host $DockerEndpoint image inspect --format '{{json .Id}}' $PostgresImage | ConvertFrom-Json)
    if ($LASTEXITCODE -ne 0 -or $postgresID -cnotmatch '^sha256:[a-f0-9]{64}$') { throw 'The local PostgreSQL image is unavailable.' }
    & docker --host $DockerEndpoint run --rm --pull=never --network bridge --label "com.ai.gateway.release-test=$fixture" `
        --mount "type=bind,source=$projectRoot,target=/src,readonly" --mount 'type=volume,source=ai-gateway-go-mod,target=/go/pkg/mod' `
        --env 'GOPROXY=https://proxy.golang.org' --env 'GOSUMDB=sum.golang.org' --workdir /src $buildID go mod download
    if ($LASTEXITCODE -ne 0) { throw 'Cannot prepare checksum-verified Go dependencies for the native gate.' }
    $buildArgs = @('--host', $DockerEndpoint, 'run', '--rm', '--pull=never', '--network', 'none',
        '--label', "com.ai.gateway.release-test=$fixture",
        '--mount', "type=bind,source=$projectRoot,target=/src,readonly", '--mount', "type=bind,source=$work,target=/out",
        '--mount', 'type=volume,source=ai-gateway-go-mod,target=/go/pkg/mod',
        '--mount', 'type=volume,source=ai-gateway-f04-go-build-cache,target=/go-build',
        '--env', 'GOCACHE=/go-build', '--env', 'GOPROXY=off', '--env', 'GOOS=windows', '--env', 'GOARCH=amd64', '--env', 'CGO_ENABLED=0',
        '--workdir', '/src', $buildID)
    & docker @buildArgs go test -c -o /out/release.test.exe ./internal/release
    if ($LASTEXITCODE -ne 0) { throw 'Cannot build the native release test executable.' }
    & docker @buildArgs go build -o /out/release-tool.exe ./cmd/release-tool
    if ($LASTEXITCODE -ne 0) { throw 'Cannot build the native release tool.' }
    $env:RELEASE_DOCKER_TESTS = '1'
    $env:RELEASE_DOCKER_ENDPOINT = $DockerEndpoint
    $env:RELEASE_DOCKER_SOURCE = $projectRoot
    $env:RELEASE_DOCKER_BUILD_IMAGE = $buildID
    $env:RELEASE_DOCKER_POSTGRES_IMAGE = $postgresID
    $env:RELEASE_DOCKER_TOOL = Join-Path $work 'release-tool.exe'
    $env:RELEASE_DOCKER_FIXTURE_ID = $fixture
    $env:TMP = $work
    $env:TEMP = $work
    $stdout = Join-Path $work 'test.stdout'
    $stderr = Join-Path $work 'test.stderr'
    $process = Start-Process -FilePath (Join-Path $work 'release.test.exe') -ArgumentList '-test.run=^Test(DockerGatewayActualEngine$|HostJournal|HostRecovery|HostPlan|HostDatabaseConfiguration|HostDatabaseArchive|HostDatabaseTarget|PostgreSQLDump|DatabaseWriter|DatabaseProcess|HostDatabaseRestore)', '-test.v', '-test.timeout=7m' `
        -WorkingDirectory $projectRoot -PassThru -WindowStyle Hidden -RedirectStandardOutput $stdout -RedirectStandardError $stderr
    if (-not $process.WaitForExit(450000)) {
        Stop-Process -Id $process.Id -Force
        throw 'The native release-runtime test exceeded its deadline.'
    }
    $process.WaitForExit()
    Get-Content -LiteralPath $stdout
    Get-Content -LiteralPath $stderr
    if ($process.ExitCode -ne 0) { throw 'The native Docker runtime binding gate failed.' }
} finally {
    # The parent knows this random label before any child starts. It can clean
    # up only these fixtures even if the test process exits before Go Cleanup.
    $cleanupComplete = $false
    try {
      foreach ($kind in @('container', 'image', 'network')) {
        if ($kind -eq 'container') { $ids = @(& docker --host $DockerEndpoint container ls --all --quiet --no-trunc --filter "label=com.ai.gateway.release-test=$fixture") }
        elseif ($kind -eq 'image') { $ids = @(& docker --host $DockerEndpoint image ls --quiet --no-trunc --filter "label=com.ai.gateway.release-test=$fixture") }
        else { $ids = @(& docker --host $DockerEndpoint network ls --quiet --no-trunc --filter "label=com.ai.gateway.release-test=$fixture") }
        if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect remaining release test fixtures.' }
        foreach ($id in $ids | Select-Object -Unique) {
            if ($id -cnotmatch '^(sha256:)?[a-f0-9]{64}$') { throw 'Unexpected release fixture resource ID.' }
            $format = '{{json .Config.Labels}}'
            if ($kind -eq 'network') { $format = '{{json .Labels}}' }
            $actual = (& docker --host $DockerEndpoint $kind inspect --format $format $id | ConvertFrom-Json)
            if ($LASTEXITCODE -ne 0 -or $actual.'com.ai.gateway.release-test' -cne $fixture) { throw 'Release fixture ownership changed.' }
            if ($kind -eq 'container') { & docker --host $DockerEndpoint container rm --force $id | Out-Null }
            else { & docker --host $DockerEndpoint $kind rm $id | Out-Null }
            if ($LASTEXITCODE -ne 0) { throw 'Cannot remove an owned release test fixture.' }
        }
      }
      $cleanupComplete = $true
    } finally {
      foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process') }
      if ($cleanupComplete) {
        $resolved = [IO.Path]::GetFullPath($work)
        if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or
            [IO.Path]::GetFileName($resolved) -cne ('gateway-release-runtime-test-' + $fixture)) { throw 'Unsafe release test cleanup path.' }
        Remove-Item -LiteralPath $resolved -Recurse -Force
      }
    }
}
