param([string]$ReleaseName='20261016-harness-images-r3',[string]$Baseline='20261016-harness-images-r2')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $Baseline -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$baseline=$Baseline
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
if(Test-Path -LiteralPath $release){throw 'Release already exists.'}
$source=Join-Path $release 'source'
$harnessSource=Join-Path $release 'harness-source'
$null=New-Item -ItemType Directory -Path $source,$harnessSource
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Copy-Item -Destination $source -Recurse
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/harness-source") -Force|Copy-Item -Destination $harnessSource -Recurse
$files=@('internal/gateway/harness_ultra.go','internal/gateway/harness_ultra_loras.go','internal/gateway/harness_ultra_test.go')
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$uiFiles=@('assistant-format.mjs','assistant-format.test.mjs','assistant-client-ui.js','build.mjs','client.js','client.template.js','compaction-calls.mjs','compaction-calls.test.mjs','image-model-choice.mjs','image-model-choice.test.mjs','index.mjs','mobile.css','native-tools.test.mjs','package.json','patch-chat-ui.mjs','patch-compaction.mjs','patch-compaction.test.mjs','patch-ultra-ui.mjs','ru-assistant.json','ru-ultra.json','task-lease.mjs','task-lease.test.mjs','ultra-client-ui.js','ultra-client.mjs','ultra-files.mjs','ultra-files.test.mjs','ultra-progress.mjs','ultra-progress.test.mjs','ultra-tool.mjs','ultra-tool.test.mjs','ultra-uploads.mjs','workspace-files.mjs','workspace-files.test.mjs')
foreach($file in $uiFiles){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/ui/$file") -Destination (Join-Path $harnessSource "ui/$file") -Force}
$compactFiles=@('compact-feedback.mjs','compact-feedback.test.mjs','ru-compact.json')
foreach($file in $compactFiles){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/ui/$file") -Destination (Join-Path $harnessSource "ui/$file") -Force}
$uiFiles+=$compactFiles
Copy-Item -LiteralPath (Join-Path $repo 'integrations/harness/ultra.Dockerfile') -Destination (Join-Path $harnessSource 'ultra.Dockerfile') -Force
$go=Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try{& $go test ./internal/gateway -run 'TestHarnessUltra|TestKreaPro|TestKreaUltra' -count=1;if($LASTEXITCODE -ne 0){throw 'Gateway tests failed.'}}finally{Pop-Location}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing revision.'}
$image="ai-gateway-ready:$ReleaseName";$harness="ai-gateway-harness:$ReleaseName"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway build failed.'}
& docker.exe build --pull=false -t $harness -f (Join-Path $harnessSource 'ultra.Dockerfile') $harnessSource
if($LASTEXITCODE -ne 0){throw 'Harness build failed.'}
& docker.exe run --rm --network none --entrypoint node --workdir /opt/harness $harness --test '/opt/harness/node_modules/@ai-gateway/harness-ui/*.test.mjs'
if($LASTEXITCODE -ne 0){throw 'Harness tests failed.'}
$ids=@{}
foreach($name in @($image,$harness)){$ids[$name]=(& docker.exe image inspect --format '{{.Id}}' $name).Trim();if($LASTEXITCODE -ne 0){throw 'Image missing.'}}
[pscustomobject]@{image=$image;harness=$harness;ids=$ids;baseline=$baseline;files=$files;ui_files=$uiFiles}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
