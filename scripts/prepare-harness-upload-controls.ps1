$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$name='20261027-harness-upload-controls-r1'
$baseline='20261027-harness-large-upload-r1'
$release=Join-Path $repo "artifacts/production-release-$name"
if(Test-Path (Join-Path $release 'build.json')){throw 'Release already built.'}
$source=Join-Path $release 'harness-source'
$verification=Join-Path $release 'verification'
if(!(Test-Path $release)){
 $null=New-Item -ItemType Directory -Path $source,$verification
 Copy-Item -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/harness-source/ui") -Destination $source -Recurse
}
$files=@('build.mjs','files-client.js','ru-files.json','mobile.css','workspace-files.mjs','workspace-files.test.mjs','upload-meter.mjs','upload-meter.test.mjs','patch-upload-ui.mjs','patch-upload-ui.test.mjs')
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/ui/$file") -Destination (Join-Path $source "ui/$file") -Force}
Copy-Item -LiteralPath (Join-Path $repo 'scripts/harness-upload-controls.Dockerfile') -Destination (Join-Path $source 'Dockerfile') -Force
& node (Join-Path $source 'ui/build.mjs')
if($LASTEXITCODE -ne 0){throw 'Client build failed.'}
$tests=Get-ChildItem -LiteralPath (Join-Path $source 'ui') -Filter '*.test.mjs'|ForEach-Object{'/opt/harness/node_modules/@ai-gateway/harness-ui/'+$_.Name}
& docker.exe run --rm --network none --mount "type=bind,source=$source/ui,target=/opt/harness/node_modules/@ai-gateway/harness-ui,readonly" --entrypoint node "ai-gateway-harness:$baseline" --test @tests 2>&1|Tee-Object -FilePath (Join-Path $verification 'harness-tests.txt')
if($LASTEXITCODE -ne 0){throw 'Harness tests failed.'}
$image="ai-gateway-harness:$name"
& docker.exe build --pull=false -t $image $source
if($LASTEXITCODE -ne 0){throw 'Image build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Candidate identity missing.'}
[pscustomobject]@{image=$image;id=$id;baseline=$baseline;files=$files}|ConvertTo-Json -Depth 4|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
