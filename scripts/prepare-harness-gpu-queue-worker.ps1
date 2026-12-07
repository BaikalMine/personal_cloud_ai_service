$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/production-release-20261016-minimax-assistant-r5'
$target = Join-Path $repo 'artifacts/production-release-20261109-harness-gpu-queue-r1'
if ((Get-FileHash -LiteralPath (Join-Path $baseline 'inference-worker.exe')).Hash -ne '6C12FB1D0459EB0D0A60B8A7445922731CDD071C94D28810B281FEC3FA1DE449') { throw 'Native baseline changed.' }
if (Test-Path -LiteralPath $target) { throw 'Candidate directory already exists.' }
$source = Join-Path $target 'source'
$null = New-Item -ItemType Directory -Path $source
foreach ($name in @('cmd', 'internal', 'go.mod', 'go.sum')) {
  Copy-Item -LiteralPath (Join-Path $baseline "source/$name") -Destination $source -Recurse
}
foreach ($name in @('harness_tasks.go', 'ollama_http.go', 'harness_tasks_test.go', 'harness_queue_test.go')) {
  Copy-Item -LiteralPath (Join-Path $repo "internal/inference/$name") -Destination (Join-Path $source "internal/inference/$name") -Force
}
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
Push-Location $source
try {
  & $go test ./internal/inference -run 'TestHarness|TestOllama' -count=1 -timeout 180s
  if ($LASTEXITCODE -ne 0) { throw 'Native tests failed.' }
  & $go build -buildvcs=false -o (Join-Path $target 'inference-worker.exe') ./cmd/inference-worker
  if ($LASTEXITCODE -ne 0) { throw 'Native build failed.' }
} finally { Pop-Location }
Get-FileHash -LiteralPath (Join-Path $target 'inference-worker.exe') | Select-Object Hash
