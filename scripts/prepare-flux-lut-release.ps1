$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = '20261017-image-comparison-r3'
$name = '20261017-flux-lut-r1'
$release = Join-Path $repo "artifacts/production-release-$name"
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release already exists; inspect before reuse.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force |
    Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse -Force
$files = @(
    'internal/gateway/workflows/image-to-image-flux2.json',
    'internal/gateway/workflows/image-to-image-krea2.json',
    'internal/gateway/workflow_lut_test.go',
    'internal/gateway/workflow_flux2_live_test.go'
)
foreach ($file in $files) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force
}
$verification = Join-Path $release 'verification'
$null = New-Item -ItemType Directory -Path $verification
$previousLiveCheck = $env:FLUX2_LIVE_OBJECT_INFO
Push-Location $source
try {
    $env:FLUX2_LIVE_OBJECT_INFO = '1'
    $go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
    & $go test ./internal/gateway -run '^Test(ImageEditLUTIncludesRequiredInterpolation|Flux2EditAgainstLiveComfySchema|Flux2ImageWorkflow.*|Krea2ImageWorkflow.*|NormalizeLUT.*|KreaEditDefaultsDoNotEnableLUT|CurrentKreaFluxAndMiniMaxFixturesValidateRepresentativeGraphs|GenerationComparison.*|GenerationJavaScriptModulesAreServed|EveryEmbeddedJavaScriptHasAProductionRoute)$' -count=1 -v 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Pinned candidate tests failed.' }
} finally {
    $env:FLUX2_LIVE_OBJECT_INFO = $previousLiveCheck
    Pop-Location
}
$revision = (& git -c "safe.directory=$($repo.Replace('\', '/'))" -C $repo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Missing source revision.' }
$image = "ai-gateway-ready:$name"
$builtAt = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$builtAt" --build-arg BUILD_MODIFIED=true $source
if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed.' }
$id = (& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if ($LASTEXITCODE -ne 0) { throw 'Cannot identify release image.' }
$hashes = @{}
foreach ($file in $files) { $hashes[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file) -Algorithm SHA256).Hash.ToLowerInvariant() }
[pscustomobject]@{ image = $image; id = $id; baseline = $baseline; files = $files; sha256 = $hashes } |
    ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
