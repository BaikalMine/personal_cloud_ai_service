function Resolve-MiningFencingMode {
    param([bool]$Explicit, [bool]$Requested, $Existing, [string]$GatewayEnvPath)
    if ($Explicit) { return $Requested }
    if (-not [string]::IsNullOrWhiteSpace($GatewayEnvPath)) {
        $line = Get-Content -LiteralPath $GatewayEnvPath | Where-Object {$_ -match '^MINING_FENCED_COMMANDS='} | Select-Object -Last 1
        if ($line) {
            $value = $line.Split('=', 2)[1].Trim().Trim('"', "'").ToLowerInvariant()
            switch ($value) {
                {$_ -in 'true','1','t','yes','y','on'} { return $true }
                {$_ -in 'false','0','f','no','n','off'} { return $false }
                default { throw 'Invalid MINING_FENCED_COMMANDS value.' }
            }
        }
    }
    if ($null -ne $Existing -and $null -ne $Existing.PSObject.Properties['require_fenced_commands']) {
        if ($Existing.require_fenced_commands -isnot [bool]) { throw 'Invalid existing require_fenced_commands value.' }
        return $Existing.require_fenced_commands
    }
    return $false
}
