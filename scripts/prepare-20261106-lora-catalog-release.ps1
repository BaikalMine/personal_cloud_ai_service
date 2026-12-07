$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/production-release-20261104-model-maintenance-r1/source'
$release = Join-Path $repo 'artifacts/production-release-20261106-lora-catalog-r1'
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release already exists.' }
if (-not (Test-Path -LiteralPath $baseline)) { throw 'Production baseline is missing.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath $baseline -Force | Where-Object Name -ne '.git' | Copy-Item -Destination $source -Recurse -Force
$files = @(
  'internal/gateway/model_library.go', 'internal/gateway/model_library_groups.go', 'internal/gateway/model_library_groups_test.go',
  'internal/gateway/model_maintenance.go', 'internal/gateway/model_maintenance_test.go',
  'internal/gateway/static/model-library.js', 'internal/gateway/static/model-library.css', 'internal/gateway/templates/model_library.html',
  'internal/gateway/lora_training.go', 'internal/gateway/task_details.go', 'internal/gateway/lora_training_progress.go', 'internal/gateway/lora_training_progress_test.go',
  'internal/gateway/static/tasks.js', 'internal/gateway/static/lora-training.js',
  'internal/gateway/lora_caption_assistant.go', 'internal/gateway/lora_caption_inference.go', 'internal/gateway/lora_caption_worker.go', 'internal/gateway/lora_caption_validation_test.go',
  'internal/gateway/lora_dataset_zip.go', 'internal/gateway/lora_dataset_zip_test.go', 'internal/gateway/static/lora-dataset-editor.js', 'internal/gateway/templates/lora_training.html',
  'internal/promptassistant/caption.go', 'internal/promptassistant/caption_prepared_test.go',
  'internal/loratraining/model_architecture.go', 'internal/loratraining/model_architecture_test.go',
  'internal/trainingagent/controller.go', 'internal/trainingagent/controller_test.go',
  'docs/lora-training-quality.md'
)
foreach ($file in $files) {
  $src = Join-Path $repo $file
  $dst = Join-Path $source $file
  if (-not (Test-Path -LiteralPath $src -PathType Leaf)) { throw "Missing source: $file" }
  $null = New-Item -ItemType Directory -Path (Split-Path $dst -Parent) -Force
  Copy-Item -LiteralPath $src -Destination $dst -Force
}
$hashes = @{}
foreach ($file in $files) { $hashes[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file) -Algorithm SHA256).Hash.ToLowerInvariant() }
$revision = (& git.exe -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Source revision unavailable.' }
[pscustomobject]@{ baseline = '20261104-model-maintenance-r1'; revision = $revision; modified = $true; files = $files; sha256 = $hashes } |
  ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'source-manifest.json') -Encoding utf8
Write-Host "Prepared $source"
