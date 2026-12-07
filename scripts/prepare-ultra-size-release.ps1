param([string]$ReleaseName='20261016-ultra-size-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$baseline='20261016-ultra-input-r1'
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
if(Test-Path -LiteralPath $release){throw 'Release already exists.'}
$source=Join-Path $release 'source'
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Copy-Item -Destination $source -Recurse
$files=@('internal/gateway/harness_ultra.go','internal/gateway/harness_ultra_test.go')
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$ultraSource=Join-Path $release 'ultra-source'
$harnessSource=Join-Path $release 'harness-source'
$null=New-Item -ItemType Directory -Path $ultraSource,$harnessSource
foreach($file in @('server.py','builder.py','history.py','workflow.py','resolution.py','test_service.py','test_history.py','test_workflow.py','test_resolution.py','resolution-cases.json','check_parity.py','export_reference.mjs','README.md','WORKFLOW.md','Dockerfile','.dockerignore')){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness-ultra/$file") -Destination $ultraSource}
foreach($directory in @('graphs','reference')){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness-ultra/$directory") -Destination $ultraSource -Recurse}
foreach($file in @('ultra.Dockerfile','.dockerignore')){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/$file") -Destination $harnessSource}
Copy-Item -LiteralPath (Join-Path $repo 'integrations/harness/ui') -Destination $harnessSource -Recurse
$go=Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try{
 & $go test ./internal/gateway -run 'TestHarnessUltra|TestKreaPro|TestKreaUltra' -count=1
 if($LASTEXITCODE -ne 0){throw 'Gateway Ultra tests failed.'}
}finally{Pop-Location}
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
$ids=@{}
foreach($name in @($image,$harness,$ultra)){$ids[$name]=(& docker.exe image inspect --format '{{.Id}}' $name).Trim();if($LASTEXITCODE -ne 0){throw 'Candidate image missing.'}}
[pscustomobject]@{image=$image;harness=$harness;ultra=$ultra;ids=$ids;baseline=$baseline;harness_baseline='20261016-ultra-full-r8';ultra_baseline='20261016-ultra-full-r7';files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
