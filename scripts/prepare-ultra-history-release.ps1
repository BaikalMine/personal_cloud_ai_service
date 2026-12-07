param([string]$ReleaseName='20261016-harness-ultra-r6',[string]$Baseline='20261016-harness-ultra-r5')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $Baseline -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $release){throw 'Release already exists.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$Baseline/source") -Force|Copy-Item -Destination $source -Recurse
$files=@('internal/config/harness.go','internal/config/harness_test.go','internal/gateway/app.go','internal/gateway/admin.go','internal/gateway/navigation.go','internal/gateway/admin_ultra.go','internal/gateway/admin_ultra_test.go','internal/gateway/templates/admin_ultra.html','internal/gateway/static/admin-ultra.css','internal/gateway/static/admin-ultra.js')
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$ultraSource=Join-Path $release 'ultra-source'
$harnessSource=Join-Path $release 'harness-source'
$null=New-Item -ItemType Directory -Path $ultraSource,$harnessSource
foreach($file in @('server.py','builder.py','history.py','test_service.py','test_history.py','README.md','Dockerfile','.dockerignore')){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness-ultra/$file") -Destination $ultraSource}
Copy-Item -LiteralPath (Join-Path $repo 'integrations/harness-ultra/graphs') -Destination $ultraSource -Recurse
foreach($file in @('ultra.Dockerfile','.dockerignore')){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/$file") -Destination $harnessSource}
Copy-Item -LiteralPath (Join-Path $repo 'integrations/harness/ui') -Destination $harnessSource -Recurse
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing Git revision.'}
$image="ai-gateway-ready:$ReleaseName"
$harness="ai-gateway-harness:$ReleaseName"
$ultra="ai-gateway-harness-ultra:$ReleaseName"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway build failed.'}
& docker.exe build --pull=false -t $harness -f (Join-Path $harnessSource 'ultra.Dockerfile') $harnessSource
if($LASTEXITCODE -ne 0){throw 'Harness build failed.'}
& docker.exe build --pull=false -t $ultra $ultraSource
if($LASTEXITCODE -ne 0){throw 'Ultra build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing release image.'}
[pscustomobject]@{image=$image;id=$id;harness=$harness;ultra=$ultra;baseline=$Baseline;history=$true;files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
