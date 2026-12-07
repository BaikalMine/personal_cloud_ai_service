[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$baseline = Join-Path $root 'artifacts/production-release-20261112-manual-mining-resume-r1/source'
$stage = Join-Path $root 'artifacts/production-release-20261113-lora-checkpoint-pilot-r1'
$source = Join-Path $stage 'source'
$image = Join-Path $stage 'image'
if (Test-Path -LiteralPath $stage) { throw 'Stage already exists; use a new release ID.' }
New-Item -ItemType Directory -Path $source,$image | Out-Null
foreach ($entry in @('internal','integrations','cmd','go.mod','go.sum','Dockerfile','.dockerignore')) {
    Copy-Item -LiteralPath (Join-Path $baseline $entry) -Destination $source -Recurse
}
$files = @(
    'internal/domain/lora_dataset.go','internal/store/lora_dataset.go',
    'internal/gateway/lora_training.go','internal/gateway/lora_dataset.go','internal/gateway/lora_dataset_training.go',
    'internal/gateway/lora_checkpoint_versions.go','internal/gateway/static/lora-dataset-editor.js',
    'internal/gateway/static/lora-auto-verification.js','internal/gateway/static/lora-auto-verification.css',
    'internal/gateway/templates/lora_training.html','internal/loratraining/types.go','internal/loratraining/client.go'
)
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $source $file) }
Get-ChildItem -LiteralPath (Join-Path $root 'internal/trainingagent') -File | ForEach-Object {
    Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $source 'internal/trainingagent')
}
Write-Output $stage
