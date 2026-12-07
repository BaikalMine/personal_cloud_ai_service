$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261017-flux-lut-r1'
$name = '20261019-moss-r2'
$release = Join-Path $repo "artifacts/production-release-$name"
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release already exists; inspect before reuse.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force |
    Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse -Force
$files = @(
    'internal/gateway/workflow_moss.go',
    'internal/gateway/workflow_moss_test.go',
    'internal/gateway/workflows/text-to-image-moss.json',
    'internal/gateway/workflow_manifest.go',
    'internal/gateway/workflow_manifest_test.go',
    'internal/gateway/workflows.go',
    'internal/gateway/generation_models.go',
    'internal/gateway/generation.go',
    'internal/gateway/generation_jobs.go',
    'internal/gateway/generation_gallery.go',
    'internal/gateway/generation_batches.go',
    'internal/gateway/generation_companion.go',
    'internal/gateway/workflow_compatibility_admin.go',
    'internal/gateway/prompt_assistant.go',
    'internal/gateway/templates/_generation_moss.html',
    'internal/gateway/templates/_generation_sections.html',
    'internal/gateway/static/generate.js',
    'internal/gateway/static/generation-payload.js',
    'internal/gateway/static/generation-assistant.js',
    'internal/gateway/static/generation-batch.js',
    'internal/gateway/static/generation-output.js',
    'internal/gateway/static/model-library.js',
    'internal/gateway/static/studio.css',
    'internal/gateway/testdata/js/moss-image.test.cjs',
    'internal/modelmanager/install.go',
    'internal/modelmanager/install_test.go',
    'internal/promptassistant/client.go',
    'internal/promptassistant/guidance.go',
    'internal/promptassistant/moss_test.go',
    'cmd/ui-preview/main.go',
    'tests/ui/moss-image.spec.cjs'
)
foreach ($file in $files) {
    $target = Join-Path $source $file
    $null = New-Item -ItemType Directory -Path (Split-Path $target -Parent) -Force
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination $target -Force
}
$verification = Join-Path $release 'verification'
$null = New-Item -ItemType Directory -Path $verification
$previousMoss = $env:MOSS_OBJECT_INFO
$previousFlux = $env:FLUX2_LIVE_OBJECT_INFO
Push-Location $source
try {
    $env:MOSS_OBJECT_INFO = Join-Path $repo 'artifacts/moss-image-20261019/object-info.json'
    $env:FLUX2_LIVE_OBJECT_INFO = '1'
    $go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
    & $go test ./internal/gateway ./internal/modelmanager ./internal/promptassistant -count=1 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned candidate Go tests failed.' }
    $node = 'C:/Users/AI-SERVER/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node.exe'
    & $node --test internal/gateway/testdata/js/moss-image.test.cjs internal/gateway/testdata/js/generation-output.test.cjs internal/gateway/testdata/js/generation_payload.test.cjs internal/gateway/testdata/js/generation_assistant_session.test.cjs internal/gateway/testdata/js/frontend_contract.test.cjs 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'js-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned candidate JavaScript tests failed.' }
} finally {
    $env:MOSS_OBJECT_INFO = $previousMoss
    $env:FLUX2_LIVE_OBJECT_INFO = $previousFlux
    Pop-Location
}
$revision = (& git.exe -c "safe.directory=$($repo.Replace('\', '/'))" -C $repo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Missing source revision.' }
$image = "ai-gateway-ready:$name"
$builtAt = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$builtAt" --build-arg BUILD_MODIFIED=true $source
if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed.' }
$id = (& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if ($LASTEXITCODE -ne 0) { throw 'Cannot identify release image.' }
$hashes = @{}
foreach ($file in $files) { $hashes[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file) -Algorithm SHA256).Hash.ToLowerInvariant() }
[pscustomobject]@{ image = $image; id = $id; baseline = $baseline; files = $files; sha256 = $hashes; comfyCommit = '8f04fd6ecf4a548937971e840af2a985529fab76'; comfyVersion = '0.42.0' } |
    ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
