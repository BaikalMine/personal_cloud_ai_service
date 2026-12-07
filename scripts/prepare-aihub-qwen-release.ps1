$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
$previous=Join-Path $root 'artifacts/production-release-20261001-aihub-v2/source'
$release=Join-Path $root 'artifacts/production-release-20261001-aihub-qwen'
$source=Join-Path $release 'source'
if(Test-Path -LiteralPath $source){throw 'Snapshot already exists; inspect before reuse.'}
New-Item -ItemType Directory -Path $source -Force | Out-Null
Get-ChildItem -LiteralPath $previous -Force | Copy-Item -Destination $source -Recurse -Force
$files=@(
 'internal/gateway/workflows.go','internal/gateway/aihub_minimax.go','internal/gateway/aihub_manifest.go',
 'internal/gateway/aihub_minimax_test.go','internal/gateway/aihub_carousel_v2.go','internal/gateway/aihub_carousel_v2_test.go',
 'internal/gateway/testdata/aihub_v2_object_info.json',
 'internal/gateway/static/generate.js','internal/gateway/static/generation-output.js','internal/gateway/static/generation-assistant.js',
 'internal/gateway/templates/_generation_sections.html','tests/ui/aihub-v2.spec.cjs'
)
foreach($file in $files){Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $source $file) -Force}
Copy-Item -LiteralPath (Join-Path $root 'artifacts/production-release-20261001-aihub-v2/deploy.ps1') -Destination (Join-Path $release 'deploy.ps1')
Write-Output $source
