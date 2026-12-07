param([string]$ReleaseName='20261016-ultra-handoff-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
if(Test-Path -LiteralPath $release){throw 'Release already exists.'}
$source=Join-Path $release 'harness-source'
& node.exe (Join-Path $repo 'integrations/harness/ui/build.mjs')
if($LASTEXITCODE-ne 0){throw 'Harness UI build failed.'}
$null=New-Item -ItemType Directory -Path $source
foreach($file in @('ultra.Dockerfile','.dockerignore')){Copy-Item -LiteralPath (Join-Path $repo "integrations/harness/$file") -Destination $source}
Copy-Item -LiteralPath (Join-Path $repo 'integrations/harness/ui') -Destination $source -Recurse
$image="ai-gateway-harness:$ReleaseName"
& docker.exe build --pull=false -t $image -f (Join-Path $source 'ultra.Dockerfile') $source
if($LASTEXITCODE -ne 0){throw 'Harness build failed.'}
$id=(& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if($LASTEXITCODE -ne 0){throw 'Missing release image.'}
[pscustomobject]@{harness=$image;id=$id;baseline='ai-gateway-harness:20261016-harness-ultra-r8';scope='harness-only'}|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
