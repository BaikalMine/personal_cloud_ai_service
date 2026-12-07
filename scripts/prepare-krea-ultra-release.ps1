$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$baseline=Join-Path $repo 'artifacts/production-release-20261010-harness-retention-r1/source'
$release=Join-Path $repo 'artifacts/production-release-20261013-krea-ultra-r1'
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Release already exists; inspect it before reuse.'}
$null=New-Item -ItemType Directory -Path $source
Get-ChildItem -LiteralPath $baseline -Force | Copy-Item -Destination $source -Recurse
$files=@(
 'internal/gateway/workflows.go','internal/gateway/workflow_manifest.go','internal/gateway/generation_models.go',
 'internal/gateway/generation.go','internal/gateway/workflow_krea_ultra.go','internal/gateway/workflow_krea_ultra_test.go',
 'internal/gateway/workflows/text-to-image-krea2-ultra.json','internal/gateway/workflow_compatibility_fixture_test.go',
 'internal/gateway/testdata/object_info/krea2-ultra.json',
 'internal/gateway/static/generate.js','internal/gateway/static/generation-output.js',
 'internal/gateway/templates/_generation_options.html','internal/gateway/testdata/js/generation-output.test.cjs'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force}
$revision=(& git -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing source revision.'}
$builtAt=[DateTime]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")
& docker.exe build --pull=false --target gateway -t ai-gateway-ready:20261013-krea-ultra-r1 --build-arg BUILD_VERSION=20261013-krea-ultra-r1 --build-arg "BUILD_REVISION=$revision" --build-arg "BUILD_BUILT_AT=$builtAt" --build-arg BUILD_MODIFIED=true $source
if($LASTEXITCODE -ne 0){throw 'Gateway build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' ai-gateway-ready:20261013-krea-ultra-r1).Trim()
[pscustomobject]@{image='ai-gateway-ready:20261013-krea-ultra-r1';id=$id;baseline='20261010-harness-retention-r1';files=$files}|ConvertTo-Json -Depth 5|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
