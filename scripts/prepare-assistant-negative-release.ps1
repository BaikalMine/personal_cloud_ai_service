$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261019-harness-moss-r1'
$name = '20261019-assistant-negative-r4'
$release = Join-Path $repo "artifacts/production-release-$name"
if (Test-Path -LiteralPath $release) { throw 'Release already exists; inspect before reuse.' }
$source = Join-Path $release 'source'
$verification = Join-Path $release 'verification'
$null = New-Item -ItemType Directory -Path $source,$verification
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force | Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse
$files = @('internal/promptassistant/enhancement.go','internal/promptassistant/enhancement_test.go','internal/gateway/prompt_assistant.go','internal/gateway/prompt_assistant_negative_test.go','internal/gateway/static/generation-assistant.js','internal/gateway/static/generate.js','internal/gateway/testdata/js/generation_assistant_session.test.cjs','cmd/ui-preview/main.go','tests/ui/assistant-negative.spec.cjs')
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force }
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try {
    & $go test ./internal/gateway ./internal/promptassistant ./internal/inference -count=1 2>&1 | Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned Go tests failed.' }
    $node = 'C:/Users/AI-SERVER/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node.exe'
    & $node --test internal/gateway/testdata/js/generation_assistant_session.test.cjs internal/gateway/testdata/js/assistant_jobs.test.cjs internal/gateway/testdata/js/assistant_progress.test.cjs internal/gateway/testdata/js/frontend_contract.test.cjs 2>&1 | Tee-Object -FilePath (Join-Path $verification 'js-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned JavaScript tests failed.' }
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
[pscustomobject]@{image=$image;id=$id;baseline=$baseline;files=$files;sha256=$hashes;runtimeScope='Prompt Assistant negative prompt propagation and Qwen T2I form support'} | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
