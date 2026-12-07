[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/production-release-20261113-lora-checkpoint-frames-r1/source'
$release = Join-Path $repo 'artifacts/production-release-20261113-model-update-count-r1'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$null = New-Item -ItemType Directory -Force -Path $source,$image
Copy-Item -Path (Join-Path $baseline '*') -Destination $source -Recurse -Force
foreach ($file in @('internal/modelmanager/client.go', 'internal/modelmanager/updates_test.go', 'internal/gateway/model_updates_test.go')) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force
}
$catalog = Join-Path $source 'internal/gateway/static/model-library.js'
$js = [IO.File]::ReadAllText($catalog)
$oldKey = 'gateway:model-check:'
$oldLabel = 'С обновлениями:'
if (!$js.Contains($oldKey) -or !$js.Contains($oldLabel)) { throw 'Unexpected model catalog source.' }
[IO.File]::WriteAllText($catalog, $js.Replace($oldKey, 'gateway:model-check:catalog-v2:').Replace($oldLabel, 'С обновлениями во всём каталоге:'), [Text.UTF8Encoding]::new($false))
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Dockerfile.lora-checkpoint-frames') -Destination (Join-Path $image 'Dockerfile') -Force
$env:GOCACHE = Join-Path $repo 'artifacts/native-tools/go-build-cache'
$env:GOPATH = Join-Path $repo 'artifacts/native-tools/gopath'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
$env:CGO_ENABLED = '0'
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    & $go test ./internal/modelmanager ./internal/gateway -run 'CheckUpdate|ListUpdate|ListPreserves|ModelUpdate|GroupedCatalog'
    if ($LASTEXITCODE) { throw 'Release tests failed.' }
    $env:GOOS = 'linux'
    & $go build -trimpath -buildvcs=false -ldflags '-s -w -X ai-access-gateway/internal/buildinfo.Version=20261113-model-update-count-r1 -X ai-access-gateway/internal/buildinfo.Modified=true' -o (Join-Path $image 'gateway') ./cmd/gateway
    if ($LASTEXITCODE) { throw 'Gateway build failed.' }
} finally { Pop-Location }
$base = 'ai-gateway-ready:20261113-lora-checkpoint-frames'
if ((docker.exe image inspect --format '{{.Id}}' $base) -ne 'sha256:29182d4d43a27d9e4c252fd9fdaccf64b16171a276fb75a2df0d49bab5ba261c' -or $LASTEXITCODE) { throw 'Wrong baseline image.' }
$env:DOCKER_BUILDKIT = '0'
docker.exe build --pull=false --build-arg "BASE_IMAGE=$base" -t 'ai-gateway-ready:20261113-model-update-count' $image
if ($LASTEXITCODE) { throw 'Image build failed.' }
