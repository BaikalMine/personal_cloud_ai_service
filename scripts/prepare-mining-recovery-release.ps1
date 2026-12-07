$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$previous = Join-Path $root 'artifacts/production-release-20261010-assistant-image-r1/source'
$release = Join-Path $root 'artifacts/production-release-20261010-mining-recovery-r1'
$source = Join-Path $release 'source'
if (Test-Path -LiteralPath $release) { throw 'Release snapshot already exists.' }
$null = New-Item -ItemType Directory -Path $source -Force
Get-ChildItem -LiteralPath $previous -Force | Copy-Item -Destination $source -Recurse -Force
foreach ($file in @('internal/mining/fenced.go','internal/mining/fenced_test.go',
 'internal/gateway/mining_commands.go','internal/gateway/mining_commands_integration_test.go')) {
 Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $source $file) -Force
}
Write-Output $source
