param([string]$ReleaseName='20261016-minimax-long-r1',[string]$BaselineName='20261013-aihub-beta6-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BaselineName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release snapshot already exists.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$BaselineName/source") -Force|Copy-Item -Destination $source -Recurse
$files=@(
 'internal/gateway/minimax_long.go','internal/gateway/minimax_long_test.go','internal/gateway/minimax_h3.go',
 'internal/gateway/workflows.go','internal/gateway/workflow_manifest.go','internal/gateway/generation.go',
 'internal/gateway/generation_companion.go','internal/gateway/prompt_assistant.go','internal/gateway/workflow_manifest_test.go',
 'internal/gateway/testdata/object_info/minimax-long.json','internal/gateway/testdata/js/minimax-long.test.cjs',
 'internal/promptassistant/instructions.go','internal/promptassistant/client.go','internal/promptassistant/minimax_long_test.go',
 'internal/gateway/static/generate.js','internal/gateway/static/generation-video.js','internal/gateway/static/generation-output.js',
 'internal/gateway/static/generation-assistant.js','internal/gateway/static/style.css','internal/gateway/templates/_generation_sections.html'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing Git revision.'}
$image="ai-gateway-ready:$ReleaseName"
$built=[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$built" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing release image.'}
[pscustomobject]@{image=$image;id=$id;baseline=$BaselineName;files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
