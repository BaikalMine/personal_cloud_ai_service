$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$source = Join-Path $repo 'artifacts/production-release-20261010-mining-recovery-r1/source'
$target = Join-Path $repo 'artifacts/production-release-20261010-harness-timeout-r1'
if (Test-Path -LiteralPath $target) { throw 'Candidate directory already exists.' }
$null = New-Item -ItemType Directory -Path $target
Copy-Item -LiteralPath $source -Destination (Join-Path $target 'source') -Recurse
foreach ($file in @('internal/inference/ollama_http.go','internal/inference/ollama_http_test.go')) {
 Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $target "source/$file") -Force
}
Push-Location (Join-Path $target 'source')
try {
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') test ./internal/inference -run TestOllama -count=1
 if ($LASTEXITCODE -ne 0) { throw 'Inference tests failed.' }
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') build -o (Join-Path $target 'inference-worker.exe') ./cmd/inference-worker
 if ($LASTEXITCODE -ne 0) { throw 'Worker build failed.' }
} finally { Pop-Location }
Get-FileHash -LiteralPath (Join-Path $target 'inference-worker.exe') -Algorithm SHA256 | Select-Object Hash
