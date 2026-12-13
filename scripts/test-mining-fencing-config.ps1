$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'mining-fencing-config.ps1')
function AssertEqual($actual, $expected, $name) {
    if ($actual -ne $expected) { throw "Failed: $name" }
}
AssertEqual (Resolve-MiningFencingMode -Explicit $false -Existing ([pscustomobject]@{require_fenced_commands=$true})) $true 'preserve coordinated mode'
AssertEqual (Resolve-MiningFencingMode -Explicit $false -Existing ([pscustomobject]@{require_fenced_commands=$false})) $false 'preserve legacy mode'
AssertEqual (Resolve-MiningFencingMode -Explicit $false) $false 'legacy default'
AssertEqual (Resolve-MiningFencingMode -Explicit $true -Requested $true) $true 'explicit coordinated mode'
AssertEqual (Resolve-MiningFencingMode -Explicit $true -Requested $false -Existing ([pscustomobject]@{require_fenced_commands=$true})) $false 'explicit override'
$tokens=$null
$errors=$null
$ast=[Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot 'install-mining-agent.ps1'),[ref]$tokens,[ref]$errors)
if ($errors.Count) { throw 'Installer syntax invalid' }
if (-not $ast.Find({param($node) $node -is [Management.Automation.Language.HashtableAst] -and
    @($node.KeyValuePairs | Where-Object {$_.Item1.Value -eq 'require_fenced_commands'}).Count}, $true)) {
    throw 'Installer must persist coordinated command mode'
}
Write-Output 'Mining installer fencing contract verified.'
