$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261019-moss-r2'
$name = '20261019-studio-picker-r2'
$release = Join-Path $repo "artifacts/production-release-$name"
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release already exists; inspect before reuse.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force |
    Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse -Force
$files = @(
    'internal/gateway/templates/_generation_sections.html',
    'internal/gateway/templates/generate.html',
    'internal/gateway/static/controls.css',
    'internal/gateway/static/studio.css',
    'internal/gateway/static/generation-studio.js',
    'internal/gateway/static/generate.js',
    'internal/gateway/testdata/js/generation-studio.test.cjs',
    'cmd/ui-preview/main.go',
    'docs/frontend/FRONTEND_CONTRACT.md',
    'tests/ui/helpers.cjs',
    'tests/ui/studio-picker.spec.cjs',
    'tests/ui/controls.spec.cjs',
    'tests/ui/gateway.spec.cjs'
)
foreach ($test in @('aihub-dlss','aihub-duration','aihub-editing','aihub-fg','aihub-generation','aihub-resolution-sync','aihub-switch-upload','aihub-v2','assistant-ltx','assistant-panel','generation-mode-switch','generation-payload','krea-ultra','lora-remove','moss-image','qwen21','studio-clipping','studio-summary','studio','video-reference-preview')) {
    $files += "tests/ui/$test.spec.cjs"
}
foreach ($file in $files) {
    $target = Join-Path $source $file
    $null = New-Item -ItemType Directory -Path (Split-Path $target -Parent) -Force
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination $target -Force
}
$verification = Join-Path $release 'verification'
$null = New-Item -ItemType Directory -Path $verification
Push-Location $source
try {
    $go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
    & $go test ./internal/gateway ./internal/modelmanager ./internal/promptassistant -count=1 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned candidate Go tests failed.' }
    $node = 'C:/Users/AI-SERVER/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node.exe'
    & $node --test internal/gateway/testdata/js/generation-studio.test.cjs internal/gateway/testdata/js/frontend_contract.test.cjs internal/gateway/testdata/js/generation_payload.test.cjs internal/gateway/testdata/js/generation_assistant_session.test.cjs 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'js-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned candidate JavaScript tests failed.' }
} finally { Pop-Location }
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
[pscustomobject]@{image=$image;id=$id;baseline=$baseline;files=$files;sha256=$hashes;runtimeScope='workflow picker presentation only'} |
    ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
