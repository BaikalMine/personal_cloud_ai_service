$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$previous = Join-Path $root 'artifacts/production-release-20261009-comfy-runtime-r1/source'
$release = Join-Path $root 'artifacts/production-release-20261009-harness-r1'
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $source) { throw 'Snapshot already exists; inspect before reuse.' }
New-Item -ItemType Directory -Path $source -Force | Out-Null
Get-ChildItem -LiteralPath $previous -Force | Copy-Item -Destination $source -Recurse -Force
$files = @(
 'internal/config/config.go','internal/config/harness.go','internal/config/harness_test.go',
 'internal/gateway/app.go','internal/gateway/navigation.go','internal/gateway/navigation_test.go',
 'internal/gateway/release_validation.go','internal/gateway/harness.go','internal/gateway/harness_test.go',
 'internal/gateway/harness_busy_test.go','internal/gateway/harness_ui_integration_test.go',
 'internal/gateway/ollama_gpu_gate_integration_test.go',
 'internal/gateway/gpu_coordinator.go',
 'internal/inference/ollama_http.go','internal/inference/ollama_http_test.go',
 'internal/processowner/group_windows.go'
)
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $source $file) -Force }
Copy-Item -LiteralPath (Join-Path $root 'integrations/harness') -Destination (Join-Path $source 'integrations/harness') -Recurse -Force
Write-Output $source
