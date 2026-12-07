$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$base = Join-Path $repo 'artifacts/production-release-20261010-mining-recovery-r1/source'
$target = Join-Path $repo 'artifacts/production-release-20261010-harness-retention-r1'
if (Test-Path -LiteralPath $target) { throw 'Candidate already exists.' }
$null = New-Item -ItemType Directory -Path $target
Copy-Item -LiteralPath $base -Destination (Join-Path $target 'source') -Recurse
foreach ($file in @(
 'internal/gateway/harness.go','internal/gateway/harness_test.go',
 'internal/inference/harness_tasks.go','internal/inference/harness_tasks_test.go',
 'internal/inference/ollama_http.go','internal/inference/ollama_http_test.go','internal/inference/ollama_http_integration_test.go',
 'internal/modelruntime/runtime.go','internal/modelruntime/runtime_windows.go','internal/modelruntime/runtime_other.go',
 'internal/modelruntime/http.go','internal/modelruntime/ownership_windows.go','internal/modelruntime/retention_windows_test.go'
)) { Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $target "source/$file") -Force }
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location (Join-Path $target 'source')
try {
 & $go test ./internal/modelruntime ./internal/inference -short -count=1
 if ($LASTEXITCODE -ne 0) { throw 'Runtime tests failed.' }
 & $go test ./internal/gateway -run TestHarness -count=1
 if ($LASTEXITCODE -ne 0) { throw 'Harness proxy tests failed.' }
 & $go build -o (Join-Path $target 'inference-worker.exe') ./cmd/inference-worker
 if ($LASTEXITCODE -ne 0) { throw 'Worker build failed.' }
 $env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'
 & $go build -trimpath -ldflags '-s -w' -o (Join-Path $target 'gateway') ./cmd/gateway
 if ($LASTEXITCODE -ne 0) { throw 'Gateway build failed.' }
} finally { Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED -ErrorAction SilentlyContinue; Pop-Location }
Get-FileHash -LiteralPath (Join-Path $target 'inference-worker.exe'),(Join-Path $target 'gateway') | Select-Object Hash
