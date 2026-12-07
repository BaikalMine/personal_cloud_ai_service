$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$previous = Join-Path $root 'artifacts/production-release-20261001-qwen-mode-switch/source'
$release = Join-Path $root 'artifacts/production-release-20261001-assistant-stream'
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $source) { throw 'Snapshot already exists; inspect it before reuse.' }
New-Item -ItemType Directory -Path $source -Force | Out-Null
Get-ChildItem -LiteralPath $previous -Force | Copy-Item -Destination $source -Recurse -Force
$files = @(
 'internal/database/migrations.go', 'internal/database/inference_progress_migration.go',
 'internal/store/gpu_inference.go', 'internal/store/gpu_inference_progress.go',
 'internal/inference/worker.go', 'internal/inference/chat_stream.go', 'internal/inference/chat_stream_test.go', 'internal/inference/progress.go',
 'internal/gateway/app.go', 'internal/gateway/prompt_assistant_jobs.go', 'internal/gateway/prompt_assistant_jobs_integration_test.go', 'internal/gateway/generation_draft.go', 'internal/gateway/assistant_progress_assets_test.go',
 'internal/gateway/static/generate.js', 'internal/gateway/static/generation-assistant.js', 'internal/gateway/static/generation-assistant-jobs.js',
 'internal/gateway/static/generation-assistant-progress.js', 'internal/gateway/static/generation-assistant.css', 'internal/gateway/static/generation-payload.js',
 'internal/gateway/templates/generate.html', 'internal/gateway/templates/_generation_sections.html',
 'internal/gateway/testdata/js/generation_assistant_session.test.cjs', 'internal/gateway/testdata/js/assistant_progress.test.cjs',
 'tests/ui/assistant-stream.spec.cjs', 'tests/ui/assistant-ltx.spec.cjs'
)
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $source $file) -Force }
Write-Output $source
