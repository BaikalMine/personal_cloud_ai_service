param([string]$ReleaseName='20261016-ultra-input-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$baseline='20261016-ultra-full-r7'
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
if(Test-Path -LiteralPath $release){throw 'Release already exists.'}
$source=Join-Path $release 'source'
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Copy-Item -Destination $source -Recurse
$files=@('internal/gateway/static/generation-krea-pro.js','internal/gateway/workflow_krea_pro_test.go','cmd/ui-preview/main.go','tests/ui/krea-ultra.spec.cjs')
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$go=Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try{
 & $go test ./internal/gateway -run '^TestKreaPro' -count=1
 if($LASTEXITCODE -ne 0){throw 'Ultra tests failed.'}
 & $go build -o (Join-Path $release 'ui-preview.exe') ./cmd/ui-preview
 if($LASTEXITCODE -ne 0){throw 'Preview build failed.'}
}finally{Pop-Location}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing Git revision.'}
$image="ai-gateway-ready:$ReleaseName"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0 -or $id -notmatch '^sha256:[a-f0-9]{64}$'){throw 'Candidate image missing.'}
[pscustomobject]@{image=$image;image_id=$id;baseline=$baseline;files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
