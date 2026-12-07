$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$baseline=Join-Path $repo 'artifacts/production-release-20261013-krea-ultra-r1/source'
$release=Join-Path $repo 'artifacts/production-release-20261013-generation-fixes-r1'
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release already exists; inspect before reuse.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath $baseline -Force | Copy-Item -Destination $source -Recurse
$files=@(
 'internal/gateway/minimax_eros.go','internal/gateway/minimax_eros_test.go',
 'internal/gateway/generation_models.go','internal/gateway/minimax_h3.go','internal/gateway/workflow_manifest.go',
 'internal/gateway/prompt_assistant.go','internal/gateway/prompt_assistant_jobs.go',
 'internal/promptassistant/client.go','internal/promptassistant/instructions_krea_ultra_test.go',
 'internal/gateway/static/generate.js','internal/gateway/static/generation-assistant.js',
 'internal/gateway/templates/_generation_options.html'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing source revision.'}
$image='ai-gateway-ready:20261013-generation-fixes-r1'
$builtAt=[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg BUILD_VERSION=20261013-generation-fixes-r1 --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$builtAt" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Cannot identify release image.'}
[pscustomobject]@{image=$image;id=$id;baseline='20261013-krea-ultra-r1';files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
