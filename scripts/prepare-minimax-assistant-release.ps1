param([string]$ReleaseName='20261016-minimax-assistant-r1',[string]$BaselineName='20261016-minimax-long-r2')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BaselineName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release snapshot already exists.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$BaselineName/source") -Force|Copy-Item -Destination $source -Recurse
$files=@(
 'internal/promptassistant/long_video.go','internal/promptassistant/result.go','internal/promptassistant/client.go',
 'internal/promptassistant/enhancement.go','internal/promptassistant/instructions.go','internal/promptassistant/minimax_long_test.go',
 'internal/gateway/minimax_long.go','internal/gateway/minimax_long_test.go','internal/gateway/prompt_assistant.go',
 'internal/gateway/prompt_assistant_jobs.go','internal/gateway/workflows.go','internal/gateway/generation_companion.go',
 'internal/gateway/generation_draft.go','internal/domain/gpu_inference.go','internal/store/prompt_assistant_jobs.go',
 'internal/inference/chat_stream.go','internal/gateway/static/generation-assistant.js','internal/gateway/static/generate.js',
 'internal/gateway/testdata/js/minimax-long.test.cjs'
 'internal/database/migrations.go','internal/database/prompt_assistant_long_migration.go'
 'internal/database/prompt_assistant_long_migration_test.go','internal/inference/chat_stream_long_test.go'
 'internal/database/prompt_assistant_long_transport_migration.go','internal/store/generation_collection_context.go'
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
Push-Location $source
try {
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') build -trimpath -o (Join-Path $release 'inference-worker.exe') ./cmd/inference-worker
 if($LASTEXITCODE -ne 0){throw 'Worker build failed.'}
} finally {Pop-Location}
[pscustomobject]@{image=$image;id=$id;baseline=$BaselineName;files=$files;worker_hash=(Get-FileHash (Join-Path $release 'inference-worker.exe')).Hash}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
