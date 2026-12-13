function Get-ComfyStorageBackupPolicy {
    param([string] $Config, [switch] $Skip)
    if ($Skip) { return 'skipped_incomplete' }
    if (-not (Test-Path -LiteralPath $Config -PathType Leaf)) {
        throw 'Update-agent config is missing. Supply -UpdateConfig or explicitly use -SkipComfyStorageBackup for an incomplete backup.'
    }
    $document = Get-Content -LiteralPath $Config -Raw -Encoding UTF8 | ConvertFrom-Json
    if (-not $document.PSObject.Properties['comfyui']) {
        throw 'Update-agent config has no comfyui section.'
    }
    if ($null -eq $document.comfyui -or -not $document.comfyui.PSObject.Properties['storage'] -or
        $null -eq $document.comfyui.storage) { return 'not_configured' }
    return 'required'
}

function Invoke-ComfyStorageBackupTool {
    param([string] $Tool, [string[]] $ToolArguments)
    if (-not (Test-Path -LiteralPath $Tool -PathType Leaf)) {
        throw 'ComfyUI storage backup tool is missing. Build cmd/comfy-storage-backup for Windows first.'
    }
    $output = @(& $Tool @ToolArguments)
    $exitCode = $LASTEXITCODE
    try { $result = ($output -join "`n") | ConvertFrom-Json } catch {
        throw "ComfyUI storage backup returned an invalid report (exit $exitCode)."
    }
    if ($exitCode -ne 0 -or -not $result.success) {
        throw 'ComfyUI storage backup failed. The journal pair has not been verified.'
    }
    if ($result.manifest.version -ne 1 -or $result.manifest.executor_id -cnotmatch '^[a-f0-9]{64}$' -or
        $result.manifest.guard_journal_id -cnotmatch '^[a-f0-9]{32}$') {
        throw 'ComfyUI storage backup returned an unsupported manifest.'
    }
    return $result.manifest
}

function Resolve-ComfyStorageBackupRole {
    param([object] $Document, [object[]] $Files)
    $hasMetadata = $null -ne $Document.PSObject.Properties['ComfyStorage']
    if ($Document.Version -notin @(1, 2, 3) -or ($Document.Version -eq 3) -ne $hasMetadata) {
        throw 'Unsupported backup version or missing ComfyUI storage policy.'
    }
    if (-not $hasMetadata) { return $null }
    $policy = $Document.ComfyStorage
    if ($policy.Status -notin @('included', 'not_configured', 'skipped_incomplete') -or
        $policy.Included -isnot [bool] -or $policy.Included -ne ($policy.Status -eq 'included')) {
        throw 'Invalid ComfyUI storage backup policy.'
    }
    if (-not $policy.Included) {
        if ($null -ne $policy.Archive) { throw 'Excluded ComfyUI journal has an archive name.' }
        return $null
    }
    $selected = @($Files | Where-Object { $_.Name -ceq $policy.Archive })
    if ($selected.Count -ne 1 -or -not $selected[0].Name.EndsWith('.zip', [StringComparison]::Ordinal) -or
        $policy.JournalVersion -ne 1) {
        throw 'ComfyUI storage archive role does not match the verified files.'
    }
    if ($Document.PSObject.Properties['Training'] -and $Document.Training.Archive -ceq $policy.Archive) {
        throw 'Training and ComfyUI journals cannot share an archive role.'
    }
    return $selected[0]
}
