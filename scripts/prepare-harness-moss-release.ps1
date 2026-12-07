param([string]$ReleaseName = '20261019-harness-moss-r1')
$ErrorActionPreference = 'Stop'
if ($ReleaseName -notmatch '^[a-z0-9-]+$') { throw 'Invalid release name.' }
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261019-studio-picker-r2'
$harnessBaseline = '20261016-harness-compact-r2'
$ultraBaseline = '20261016-ultra-size-r1'
$release = Join-Path $repo "artifacts/production-release-$ReleaseName"
if (Test-Path -LiteralPath $release) { throw 'Release already exists; inspect it before reuse.' }
$source = Join-Path $release 'source'
$harnessSource = Join-Path $release 'harness-source'
$ultraSource = Join-Path $release 'ultra-source'
$verification = Join-Path $release 'verification'
$null = New-Item -ItemType Directory -Path $source,$harnessSource,$ultraSource,$verification
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force | Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$harnessBaseline/harness-source") -Force | Copy-Item -Destination $harnessSource -Recurse
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$ultraBaseline/ultra-source") -Force | Copy-Item -Destination $ultraSource -Recurse
$files = @('internal/gateway/harness_ultra.go','internal/gateway/harness_ultra_guides.go','internal/gateway/harness_ultra_loras.go','internal/gateway/harness_moss.go','internal/gateway/harness_moss_test.go','internal/gateway/testdata/object_info/moss-image.json')
$uiFiles = @('ultra-tool.mjs','ultra-tool.test.mjs','moss-profile.mjs','image-model-choice.mjs','prompt-guides.mjs','lora-knowledge.mjs','lora-knowledge.test.mjs','ultra-progress.mjs','ultra-files.mjs','ultra-client.mjs','index.mjs','ultra-client-ui.js','assistant-format.mjs','assistant-format.test.mjs','patch-ultra-ui.mjs')
$ultraFiles = @('server.py','history.py','moss.py','test_moss.py','Dockerfile','README.md')
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force }
foreach ($file in $uiFiles) { Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/ui/$file") -Destination (Join-Path $harnessSource "ui/$file") -Force }
foreach ($file in $ultraFiles) { Copy-Item -LiteralPath (Join-Path $repo "integrations/harness-ultra/$file") -Destination (Join-Path $ultraSource $file) -Force }
Copy-Item -LiteralPath (Join-Path $repo 'scripts/harness-moss.Dockerfile') -Destination (Join-Path $harnessSource 'moss.Dockerfile')
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try {
    & $go test ./internal/gateway ./internal/promptassistant ./internal/modelmanager -count=1 2>&1 | Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned Gateway tests failed.' }
} finally { Pop-Location }
$node = 'C:/Users/AI-SERVER/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node.exe'
& $node (Join-Path $harnessSource 'ui/build.mjs')
if ($LASTEXITCODE -ne 0) { throw 'Harness client build failed.' }
$tests = Get-ChildItem -LiteralPath (Join-Path $harnessSource 'ui') -Filter '*.test.mjs' | ForEach-Object { '/opt/harness/node_modules/@ai-gateway/harness-ui/' + $_.Name }
& docker.exe run --rm --name harness-moss-pinned-tests --network none --mount "type=bind,source=$harnessSource/ui,target=/opt/harness/node_modules/@ai-gateway/harness-ui,readonly" --entrypoint node "ai-gateway-harness:$harnessBaseline" --test @tests 2>&1 | Tee-Object -FilePath (Join-Path $verification 'harness-tests.txt')
if ($LASTEXITCODE -ne 0) { throw 'Pinned Harness tests failed.' }
& docker.exe run --rm --name harness-moss-python-tests --network none --mount "type=bind,source=$ultraSource,target=/app,readonly" --entrypoint /usr/bin/python3 "ai-gateway-harness-ultra:$ultraBaseline" -m unittest discover -q 2>&1 | Tee-Object -FilePath (Join-Path $verification 'python-tests.txt')
if ($LASTEXITCODE -ne 0) { throw 'Pinned image service tests failed.' }
$revision = (& git.exe -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Missing source revision.' }
$image = "ai-gateway-ready:$ReleaseName"
$harness = "ai-gateway-harness:$ReleaseName"
$ultra = "ai-gateway-harness-ultra:$ReleaseName"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed.' }
& docker.exe build --pull=false -t $harness -f (Join-Path $harnessSource 'moss.Dockerfile') $harnessSource
if ($LASTEXITCODE -ne 0) { throw 'Harness build failed.' }
& docker.exe build --pull=false -t $ultra $ultraSource
if ($LASTEXITCODE -ne 0) { throw 'Image service build failed.' }
$ids = @{}
foreach ($name in @($image,$harness,$ultra)) { $ids[$name] = (& docker.exe image inspect --format '{{.Id}}' $name).Trim(); if ($LASTEXITCODE -ne 0) { throw 'Candidate image missing.' } }
[pscustomobject]@{image=$image;harness=$harness;ultra=$ultra;ids=$ids;baseline=$baseline;harness_baseline=$harnessBaseline;ultra_baseline=$ultraBaseline;files=$files;ui_files=$uiFiles;ultra_files=$ultraFiles} | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
