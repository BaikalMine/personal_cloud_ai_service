$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261020-harness-agent-api-r1'
$name = '20261024-qwen21-loras-r1'
$release = Join-Path $repo "artifacts/production-release-$name"
if (Test-Path -LiteralPath (Join-Path $release 'build.json')) { throw 'Release already built.' }
$source = Join-Path $release 'source'
$verification = Join-Path $release 'verification'
if (!(Test-Path -LiteralPath $release)) {
    $null = New-Item -ItemType Directory -Path $source,$verification
    Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force |
        Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse
} elseif (!(Test-Path -LiteralPath (Join-Path $source 'go.mod'))) { throw 'Incomplete source snapshot.' }
$files = @('internal/gateway/generation_models.go','internal/gateway/generation.go','internal/gateway/workflow_qwen21.go',
    'internal/gateway/workflow_qwen21_lora_test.go','internal/gateway/workflows.go','internal/gateway/workflow_manifest_qwen21.go',
    'internal/gateway/static/generate.js','internal/gateway/templates/_generation_qwen.html','internal/gateway/templates/_generation_sections.html')
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force }
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try {
    & $go test ./internal/gateway -count=1 2>&1 | Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Gateway regression tests failed.' }
} finally { Pop-Location }
$revision = (& git.exe -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Missing source revision.' }
$image = "ai-gateway-ready:$name"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed.' }
$id = (& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if ($LASTEXITCODE -ne 0) { throw 'Candidate identity unavailable.' }
$hashes = @{}
foreach ($file in $files) { $hashes[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file) -Algorithm SHA256).Hash.ToLowerInvariant() }
[pscustomobject]@{image=$image;id=$id;baseline=$baseline;files=$files;sha256=$hashes;runtimeScope='Qwen Image 2.1 optional model-only LoRA stack for text and edit; no GPU, model or mining restart'} |
    ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
