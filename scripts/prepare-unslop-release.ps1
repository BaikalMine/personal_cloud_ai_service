$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261029-krea-one-x-r1'
$name = '20261104-unslop-r1'
$release = Join-Path $repo "artifacts/production-release-$name"
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release already exists.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force |
    Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse -Force
$files = @(
    'internal/gateway/templates/app.html',
    'internal/gateway/templates/gallery.html',
    'internal/gateway/static/style.css',
    'internal/gateway/static/shell.css',
    'internal/gateway/static/gallery.css'
)
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force }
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
[pscustomobject]@{image=$image;id=$id;baseline=$baseline;files=$files;sha256=$hashes} |
    ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
