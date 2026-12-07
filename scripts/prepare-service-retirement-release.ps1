param([string]$ReleaseName='20261016-service-retirement-r1',[string]$BaselineName='20261016-minimax-seams-r3')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BaselineName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release snapshot already exists.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$BaselineName/source") -Force|Copy-Item -Destination $source -Recurse
$files=@(
 'navigation.go','app.go','public.go','admin.go','admin_resources.go','admin_updates_view.go',
 'dependency_health.go','health.go','admin_access_settings.go','admin_access_list.go','admin_invite_form.go',
 'generation.go','generation_websocket.go','service_retirement_test.go','navigation_test.go',
 'admin_access_list_test.go','admin_updates_workspace_test.go',
 'templates/app.html','templates/admin_service.html','templates/admin_mining.html','templates/admin_metrics.html',
 'templates/_admin_profile_access.html','templates/_invite_composer.html','templates/_account_access.html',
 'templates/_access_list.html','templates/invite.html','templates/generate.html',
 'static/admin-access.js','static/generate.js','testdata/js/admin-access.test.cjs'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo "internal/gateway/$file") -Destination (Join-Path $source "internal/gateway/$file") -Force}
Copy-Item -LiteralPath (Join-Path $repo 'internal/store/access_list.go') -Destination (Join-Path $source 'internal/store/access_list.go') -Force
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing Git revision.'}
$image="ai-gateway-ready:$ReleaseName"
$built=[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$ReleaseName" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$built" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing release image.'}
[pscustomobject]@{image=$image;id=$id;baseline=$BaselineName;files=$files;store_files=@('internal/store/access_list.go')}|ConvertTo-Json -Depth 4|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
