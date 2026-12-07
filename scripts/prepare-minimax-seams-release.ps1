param([string]$ReleaseName='20261016-minimax-seams-r1',[string]$BaselineName='20261016-minimax-assistant-r5')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BaselineName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release snapshot already exists.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$BaselineName/source") -Force|Copy-Item -Destination $source -Recurse
$files=@(
 'internal/gateway/workflows.go','internal/gateway/minimax_long.go','internal/gateway/workflow_manifest.go',
 'internal/gateway/generation_companion.go','internal/gateway/generation.go','internal/gateway/prompt_assistant.go',
 'internal/promptassistant/client.go','internal/promptassistant/instructions.go','internal/promptassistant/minimax_long_test.go',
 'internal/gateway/minimax_long_test.go','internal/gateway/testdata/js/minimax-long.test.cjs',
 'internal/gateway/testdata/object_info/minimax-long.json','internal/gateway/templates/_generation_sections.html',
 'internal/gateway/static/generate.js','internal/gateway/static/generation-assistant.js','internal/gateway/static/style.css'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$native=Join-Path $release 'native/gateway_minimax_long'
$nativeSource=Join-Path $repo 'integrations/comfyui/gateway_minimax_long'
$nativeHashes=@{}
foreach($file in Get-ChildItem -LiteralPath $nativeSource -File -Recurse|Where-Object{$_.Extension -eq '.py' -or $_.Name -in @('LICENSE','UPSTREAM.md')}){
 $relative=$file.FullName.Substring($nativeSource.Length).TrimStart('\','/').Replace('\','/')
 $destination=Join-Path $native $relative
 $null=New-Item -ItemType Directory -Path (Split-Path $destination -Parent) -Force
 Copy-Item -LiteralPath $file.FullName -Destination $destination
 $nativeHashes[$relative]=(Get-FileHash -LiteralPath $destination).Hash
}
$installed='C:/Work/ComfyUI/custom_nodes/gateway_minimax_long'
$baselineHashes=@{}
foreach($file in Get-ChildItem -LiteralPath $installed -File -Recurse|Where-Object{$_.Extension -eq '.py' -or $_.Name -in @('LICENSE','UPSTREAM.md')}){
 $relative=$file.FullName.Substring($installed.Length).TrimStart('\','/').Replace('\','/')
 $baselineHashes[$relative]=(Get-FileHash -LiteralPath $file.FullName).Hash
}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing Git revision.'}
$image="ai-gateway-ready:$ReleaseName"
$built=[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$built" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing release image.'}
[pscustomobject]@{image=$image;id=$id;baseline=$BaselineName;files=$files;native_hashes=$nativeHashes;native_baseline_hashes=$baselineHashes}|ConvertTo-Json -Depth 8|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
