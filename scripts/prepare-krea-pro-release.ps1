param([string]$ReleaseName='20261013-krea-pro-r1',[string]$BaselineName='20261013-generation-fixes-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BaselineName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release path.'}
$repo=Split-Path $PSScriptRoot -Parent
$baseline=Join-Path $repo "artifacts/production-release-$BaselineName/source"
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release exists; inspect before reuse.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath $baseline -Force|Copy-Item -Destination $source -Recurse
$files=@(
 'internal/gateway/app.go','internal/gateway/workflows.go','internal/gateway/workflow_manifest.go',
 'internal/gateway/workflow_manifest_test.go','internal/gateway/generation.go','internal/gateway/generation_models.go',
 'internal/gateway/workflow_krea_pro.go','internal/gateway/workflow_krea_pro_test.go',
 'internal/gateway/workflows/text-to-image-krea2-pro.json','internal/gateway/testdata/object_info/krea2-pro.json',
 'internal/gateway/templates/generate.html','internal/gateway/templates/_generation_options.html',
 'internal/gateway/static/generate.js','internal/gateway/static/generation-wizard.js',
 'internal/gateway/static/generation-krea-pro.js','internal/gateway/static/krea-pro-options.json',
 'internal/gateway/static/generation-output.js','internal/gateway/static/generation-assistant.js',
 'internal/gateway/testdata/js/generation-output.test.cjs','internal/gateway/testdata/js/generation_assistant_session.test.cjs',
 'internal/gateway/prompt_assistant.go'
 'internal/gateway/generation_companion.go','internal/gateway/generation_jobs.go','internal/gateway/static/studio.css'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
if(Test-Path -LiteralPath (Join-Path $source 'internal/gateway/krea_pro_graphs')){Get-ChildItem (Join-Path $repo 'internal/gateway/krea_pro_graphs') -File|Copy-Item -Destination (Join-Path $source 'internal/gateway/krea_pro_graphs') -Force}else{Copy-Item -LiteralPath (Join-Path $repo 'internal/gateway/krea_pro_graphs') -Destination (Join-Path $source 'internal/gateway/krea_pro_graphs') -Recurse}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing revision.'}
$image="ai-gateway-ready:$ReleaseName"
$built=[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$built" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Release build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing image.'}
[pscustomobject]@{image=$image;id=$id;baseline=$BaselineName;files=$files;source_nodes=332;mode_exports=17}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
