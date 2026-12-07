param([switch]$Resume)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261017-image-comparison-r2'
$name = '20261017-image-comparison-r3'
$release = Join-Path $repo "artifacts/production-release-$name"
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath (Join-Path $release 'build.json')) { throw 'Built release is immutable.' }
if ((Test-Path -LiteralPath $source) -and !$Resume) { throw 'Release already exists; inspect before reuse.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force |
    Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse -Force
$files = @(
    'internal/gateway/app.go', 'internal/gateway/generation.go', 'internal/gateway/generation_comparison.go',
    'internal/gateway/generation_comparison_test.go',
    'internal/gateway/static/image-comparison.js', 'internal/gateway/static/image-comparison.css',
    'internal/gateway/static/generation-lightbox.js', 'internal/gateway/static/generation-results.js',
    'internal/gateway/static/generate.js', 'internal/gateway/static/gallery-viewport.js',
    'internal/gateway/static/gallery-viewer.js', 'internal/gateway/static/gallery.css',
    'internal/gateway/static/theme.css', 'internal/gateway/static/style.css',
    'internal/gateway/templates/_generation_sections.html', 'internal/gateway/templates/generate.html',
    'internal/gateway/templates/_gallery_viewer.html', 'internal/gateway/templates/gallery.html',
    'internal/gateway/testdata/js/image-comparison.test.cjs', 'tests/ui/image-comparison.spec.cjs', 'tests/ui/generation-results.spec.cjs', 'tests/ui/gallery-workspace.spec.cjs',
    'cmd/ui-preview/main.go', 'docs/frontend/FRONTEND_CONTRACT.md'
)
foreach ($file in $files) {
    $null = New-Item -ItemType Directory -Path (Split-Path (Join-Path $source $file) -Parent) -Force
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force
}
$revision = (& git -c "safe.directory=$($repo.Replace('\', '/'))" -C $repo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Missing source revision.' }
$image = "ai-gateway-ready:$name"
$builtAt = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$builtAt" --build-arg BUILD_MODIFIED=true $source
if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed.' }
$id = (& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if ($LASTEXITCODE -ne 0) { throw 'Cannot identify release image.' }
[pscustomobject]@{ image = $image; id = $id; baseline = $baseline; files = $files } |
    ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
