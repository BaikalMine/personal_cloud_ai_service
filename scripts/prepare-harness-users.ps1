$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$name='20261028-harness-users-r1'
$baseline='20261027-harness-large-upload-r1'
$release=Join-Path $repo "artifacts/production-release-$name"
$source=Join-Path $release 'source'
if(Test-Path (Join-Path $release 'build.json')){throw 'Release already built'}
if(!(Test-Path $source)){
 $null=New-Item -ItemType Directory -Path $source
 Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Where-Object Name -ne '.git'|Copy-Item -Destination $source -Recurse
}
$files=@(
 'internal/domain/user.go','internal/domain/access_settings.go','internal/domain/invite.go','internal/domain/harness_access_test.go',
 'internal/database/migrations.go','internal/database/harness_users_migration.go',
 'internal/store/store.go','internal/store/invite.go','internal/store/invite_templates.go','internal/store/access_list.go','internal/store/harness_users_integration_test.go',
 'internal/config/harness.go',
 'internal/gateway/harness.go','internal/gateway/harness_tenants.go','internal/gateway/harness_tenants_test.go',
 'internal/gateway/admin_access_settings.go','internal/gateway/admin_user_profile.go','internal/gateway/admin_invite_templates.go','internal/gateway/admin_invite_form.go','internal/gateway/admin_access_list.go',
 'internal/gateway/navigation.go','internal/gateway/public.go','internal/gateway/static/admin-access.js','internal/gateway/testdata/js/admin-access.test.cjs',
 'internal/gateway/templates/_admin_profile_access.html','internal/gateway/templates/_invite_composer.html',
 'integrations/harness/entry.mjs','integrations/harness/ui/workspace-files.mjs','integrations/harness/ui/index.mjs','integrations/harness/ui/client.template.js'
)
foreach($file in $files){$destination=Join-Path $source $file;$null=New-Item -ItemType Directory -Path (Split-Path $destination -Parent) -Force;Copy-Item -LiteralPath (Join-Path $repo $file) -Destination $destination -Force}
$users=Join-Path $source 'integrations/harness-users'
$null=New-Item -ItemType Directory -Path $users -Force
Get-ChildItem -LiteralPath (Join-Path $repo 'integrations/harness-users') -File|Copy-Item -Destination $users -Force
Push-Location $source
try{
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') test ./internal/gateway ./internal/config ./internal/database ./internal/domain ./internal/store -count=1 2>&1|Tee-Object -FilePath (Join-Path $release 'go-tests.txt')
 if($LASTEXITCODE){throw 'Pinned Gateway tests failed'}
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') test ./... -run '^$' 2>&1|Tee-Object -FilePath (Join-Path $release 'go-compile.txt')
 if($LASTEXITCODE){throw 'Repository compilation failed'}
}finally{Pop-Location}
$revision=(& git.exe -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing source revision'}
$image="ai-gateway-ready:$name"
docker build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE){throw 'Gateway image build failed'}
$usersImage="ai-gateway-harness-users:$name"
docker build --pull=false -f (Join-Path $users 'Dockerfile') -t $usersImage $source
if($LASTEXITCODE){throw 'User Harness image build failed'}
$rollbackSource=Join-Path $release 'rollback-source'
if(!(Test-Path $rollbackSource)){
 $null=New-Item -ItemType Directory -Path $rollbackSource
 Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Where-Object Name -ne '.git'|Copy-Item -Destination $rollbackSource -Recurse
}
foreach($file in @('internal/database/migrations.go','internal/database/harness_users_migration.go')){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $rollbackSource $file) -Force}
$rollback="ai-gateway-ready:$name-rollback"
docker build --pull=false --target gateway -t $rollback --build-arg "BUILD_VERSION=$name-rollback" --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))" --build-arg BUILD_MODIFIED=true $rollbackSource
if($LASTEXITCODE){throw 'Schema-compatible rollback build failed'}
$ids=@{}
foreach($tag in @($image,$usersImage,$rollback)){$ids[$tag]=(& docker image inspect --format '{{.Id}}' $tag).Trim();if($LASTEXITCODE){throw 'Candidate image missing'}}
[pscustomobject]@{image=$image;users=$usersImage;rollback=$rollback;ids=$ids;baseline=$baseline;files=$files;uploadRetentionHours=24}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
