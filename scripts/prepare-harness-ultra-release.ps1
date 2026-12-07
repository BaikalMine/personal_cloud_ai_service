param([string]$ReleaseName='20261016-harness-ultra-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release snapshot already exists.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo 'artifacts/production-release-20261016-service-retirement-r2/source') -Force|Copy-Item -Destination $source -Recurse
$files=@(
 'internal/domain/gpu_work.go','internal/config/harness.go','internal/database/migrations.go','internal/database/harness_ultra_migration.go',
 'internal/store/gpu_executor_permit.go','internal/store/gpu_inference_recovery.go','internal/store/mining_pause.go','internal/store/gpu_work.go','internal/store/harness_ultra.go','internal/store/harness_ultra_integration_test.go',
 'internal/gateway/harness.go','internal/gateway/harness_ultra.go','internal/gateway/harness_ultra_test.go','internal/gateway/gpu_coordinator.go'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing Git revision.'}
$image="ai-gateway-ready:$ReleaseName"
$harness="ai-gateway-harness:0.2.1-alpha.2-ultra-r2"
$ultra="ai-gateway-harness-ultra:$ReleaseName"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway build failed.'}
& docker.exe build --pull=false -t $harness -f (Join-Path $repo 'integrations/harness/ultra.Dockerfile') (Join-Path $repo 'integrations/harness')
if($LASTEXITCODE -ne 0){throw 'Harness build failed.'}
& docker.exe build --pull=false -t $ultra (Join-Path $repo 'integrations/harness-ultra')
if($LASTEXITCODE -ne 0){throw 'Ultra build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing release image.'}
[pscustomobject]@{image=$image;id=$id;harness=$harness;ultra=$ultra;baseline='20261016-service-retirement-r2';files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
