$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
. (Join-Path $PSScriptRoot 'comfy-storage-backup-common.ps1')

foreach ($name in @('backup.ps1', 'restore.ps1', 'comfy-storage-backup-common.ps1', 'test-comfy-storage-backup.ps1')) {
    $tokens = $null
    $errors = $null
    [Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot $name), [ref] $tokens, [ref] $errors) | Out-Null
    if (@($errors).Count -ne 0) { throw "Syntax error in ${name}: $($errors[0].Message)" }
}
$files = @([pscustomobject]@{ Name = 'database.dump' }, [pscustomobject]@{ Name = 'web.tar.gz' },
    [pscustomobject]@{ Name = 'training.zip' }, [pscustomobject]@{ Name = 'comfy.zip' })
$source = '{"Version":3,"Training":{"Archive":"training.zip"},"ComfyStorage":{"Status":"included","Included":true,"Archive":"comfy.zip","JournalVersion":1}}'
$document = $source | ConvertFrom-Json
if ((Resolve-ComfyStorageBackupRole $document $files).Name -cne 'comfy.zip') { throw 'ComfyUI archive role was lost.' }
foreach ($version in @(1, 2)) {
    if ($null -ne (Resolve-ComfyStorageBackupRole ([pscustomobject]@{ Version = $version }) $files)) {
        throw 'Legacy manifest invented a ComfyUI journal.'
    }
}
foreach ($mode in @('future', 'missing_metadata', 'wrong_version', 'wrong_name', 'role_alias', 'duplicate', 'false_included', 'unknown_status', 'wrong_type')) {
    $document = $source | ConvertFrom-Json
    $selected = $files
    switch ($mode) {
        future { $document.Version = 4 }
        missing_metadata { $document.PSObject.Properties.Remove('ComfyStorage') }
        wrong_version { $document.ComfyStorage.JournalVersion = 2 }
        wrong_name { $document.ComfyStorage.Archive = '../comfy.zip' }
        role_alias { $document.ComfyStorage.Archive = 'training.zip' }
        duplicate { $selected = @($files) + $files[-1] }
        false_included { $document.ComfyStorage.Included = $false }
        unknown_status { $document.ComfyStorage.Status = 'ok' }
        wrong_type { $document.ComfyStorage.Included = 'true' }
    }
    $failed = $false
    try { Resolve-ComfyStorageBackupRole $document $selected | Out-Null } catch { $failed = $true }
    if (-not $failed) { throw "Invalid archive role was accepted: $mode" }
}
foreach ($status in @('not_configured', 'skipped_incomplete')) {
    $document = $source | ConvertFrom-Json
    $document.ComfyStorage.Status = $status
    $document.ComfyStorage.Included = $false
    $document.ComfyStorage.Archive = $null
    if ($null -ne (Resolve-ComfyStorageBackupRole $document $files)) { throw 'Excluded policy selected an archive.' }
}
if ((Get-ComfyStorageBackupPolicy -Config 'nonexistent-fixture.json' -Skip) -ne 'skipped_incomplete') { throw 'Explicit skip lost incompleteness.' }
$failed = $false
try { Get-ComfyStorageBackupPolicy -Config 'nonexistent-fixture.json' | Out-Null } catch { $failed = $true }
if (-not $failed) { throw 'Missing config silently excluded the journals.' }
Write-Host 'ComfyUI backup syntax, archive roles, legacy compatibility and omission policy passed. No services contacted.'
