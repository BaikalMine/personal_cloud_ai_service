$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$name='20261027-harness-large-upload-r1'
$baseline='20261024-qwen21-loras-r1'
$harnessBaseline='20261019-harness-moss-r1'
$release=Join-Path $repo "artifacts/production-release-$name"
if(Test-Path (Join-Path $release 'build.json')){throw 'Release already built.'}
$source=Join-Path $release 'source'
$harnessSource=Join-Path $release 'harness-source'
$verification=Join-Path $release 'verification'
if(!(Test-Path $release)){
 $null=New-Item -ItemType Directory -Path $source,$harnessSource,$verification
 Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Where-Object Name -ne '.git'|Copy-Item -Destination $source -Recurse
 Copy-Item -LiteralPath (Join-Path $repo "artifacts/production-release-$harnessBaseline/harness-source/ui") -Destination $harnessSource -Recurse
}
$files=@('internal/gateway/harness.go','internal/gateway/harness_upload_test.go')
$uiFiles=@('build.mjs','files-client.js','ru-files.json','workspace-files.mjs','workspace-files.test.mjs','workspace-upload-client.mjs','workspace-upload-client.test.mjs')
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
foreach($file in $uiFiles){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/ui/$file") -Destination (Join-Path $harnessSource "ui/$file") -Force}
Copy-Item -LiteralPath (Join-Path $repo 'scripts/harness-large-upload.Dockerfile') -Destination (Join-Path $harnessSource 'Dockerfile') -Force
Push-Location $source
try{
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') test ./internal/gateway -count=1 2>&1|Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
 if($LASTEXITCODE -ne 0){throw 'Gateway regression tests failed.'}
}finally{Pop-Location}
& node (Join-Path $harnessSource 'ui/build.mjs')
if($LASTEXITCODE -ne 0){throw 'Harness UI build failed.'}
$tests=Get-ChildItem -LiteralPath (Join-Path $harnessSource 'ui') -Filter '*.test.mjs'|ForEach-Object{'/opt/harness/node_modules/@ai-gateway/harness-ui/'+$_.Name}
& docker.exe run --rm --network none --mount "type=bind,source=$harnessSource/ui,target=/opt/harness/node_modules/@ai-gateway/harness-ui,readonly" --entrypoint node "ai-gateway-harness:$harnessBaseline" --test @tests 2>&1|Tee-Object -FilePath (Join-Path $verification 'harness-tests.txt')
if($LASTEXITCODE -ne 0){throw 'Harness regression tests failed.'}
$revision=(& git.exe -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing source revision.'}
$image="ai-gateway-ready:$name"
$harness="ai-gateway-harness:$name"
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway image build failed.'}
& docker.exe build --pull=false -t $harness $harnessSource
if($LASTEXITCODE -ne 0){throw 'Harness image build failed.'}
$ids=@{}
foreach($tag in @($image,$harness)){$ids[$tag]=(& docker.exe image inspect --format '{{.Id}}' $tag).Trim();if($LASTEXITCODE -ne 0){throw 'Candidate image missing.'}}
[pscustomobject]@{image=$image;harness=$harness;ids=$ids;baseline=$baseline;harness_baseline=$harnessBaseline;files=$files;ui_files=$uiFiles;maxBinaryUploadBytes=536870912}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
