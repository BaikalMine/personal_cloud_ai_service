$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/production-release-20261010-harness-gpu-r1/source'
$release = Join-Path $repo 'artifacts/production-release-20261012-mining-stop-r1'
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release already exists.' }
$null = New-Item -ItemType Directory -Path (Join-Path $source 'cmd') -Force
foreach($name in @('go.mod','go.sum','internal')) {
  Copy-Item -LiteralPath (Join-Path $baseline $name) -Destination $source -Recurse
}
Copy-Item -LiteralPath (Join-Path $baseline 'cmd/mining-agent') -Destination (Join-Path $source 'cmd') -Recurse
foreach($name in @('group_windows.go','group_windows_test.go')) {
  Copy-Item -LiteralPath (Join-Path $repo "internal/processowner/$name") -Destination (Join-Path $source "internal/processowner/$name")
}
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$env:TEMP = Join-Path $release 'test-temp'
$env:TMP = $env:TEMP
$null = New-Item -ItemType Directory -Path $env:TEMP
Push-Location $source
try {
  & $go test ./internal/processowner ./internal/miningagent ./internal/mining -count=1
  if ($LASTEXITCODE -ne 0) { throw 'Mining stop release tests failed.' }
  & $go build -buildvcs=false -trimpath -ldflags '-X ai-access-gateway/internal/buildinfo.Version=20261012-mining-stop-r1 -X ai-access-gateway/internal/buildinfo.Modified=true' -o (Join-Path $release 'mining-agent.exe') ./cmd/mining-agent
  if ($LASTEXITCODE -ne 0) { throw 'Mining stop build failed.' }
} finally { Pop-Location }
Get-FileHash -LiteralPath (Join-Path $release 'mining-agent.exe') | Select-Object Hash
