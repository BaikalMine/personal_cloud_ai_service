param(
    [string] $Destination,
    [ValidateRange(1, 100)]
    [int] $Keep = 3,
    [switch] $SkipRestoreDrill,
    [string] $TrainingConfig = (Join-Path $env:ProgramData 'AI-LoRA-Training-Agent/config.json'),
    [string] $TrainingBackupTool,
    [ValidateSet('database')]
    [string] $DatasetPolicy,
    [switch] $SkipTrainingBackup,
    [string] $UpdateConfig = (Join-Path $env:ProgramData 'AI-Update-Agent/config.json'),
    [string] $ComfyStorageBackupTool,
    [string] $ComfyStorageRestorePython,
    [switch] $SkipComfyStorageBackup
)

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'training-backup-common.ps1')
. (Join-Path $PSScriptRoot 'comfy-storage-backup-common.ps1')
if ([string]::IsNullOrWhiteSpace($ComfyStorageBackupTool)) {
    $ComfyStorageBackupTool = Join-Path $projectRoot 'bin/comfy-storage-backup.exe'
}
$comfyPolicy = Get-ComfyStorageBackupPolicy -Config $UpdateConfig -Skip:$SkipComfyStorageBackup
if ($comfyPolicy -eq 'required') {
    if (-not (Test-Path -LiteralPath $ComfyStorageBackupTool -PathType Leaf)) {
        throw 'Build cmd/comfy-storage-backup before backing up enabled ComfyUI storage journals.'
    }
    if (-not $SkipRestoreDrill -and ([string]::IsNullOrWhiteSpace($ComfyStorageRestorePython) -or
        -not [IO.Path]::IsPathFullyQualified($ComfyStorageRestorePython) -or
        -not (Test-Path -LiteralPath $ComfyStorageRestorePython -PathType Leaf))) {
        throw 'Supply -ComfyStorageRestorePython with an absolute Python executable for the isolated SQLite drill.'
    }
}
if ([string]::IsNullOrWhiteSpace($TrainingBackupTool)) {
    $TrainingBackupTool = Join-Path $projectRoot 'bin/training-backup.exe'
}
if (-not $SkipTrainingBackup) {
    if ($DatasetPolicy -ne 'database') {
        throw 'Choose -DatasetPolicy database to include saved datasets in the PostgreSQL dump.'
    }
    if (-not (Test-Path -LiteralPath $TrainingConfig -PathType Leaf) -or
        -not (Test-Path -LiteralPath $TrainingBackupTool -PathType Leaf)) {
        throw 'Training config or backup tool is missing. Build cmd/training-backup, or explicitly choose -SkipTrainingBackup for an incomplete backup.'
    }
}
if ([string]::IsNullOrWhiteSpace($Destination)) {
    $Destination = Join-Path $projectRoot 'backups'
}
$Destination = [IO.Path]::GetFullPath($Destination)
New-Item -ItemType Directory -Path $Destination -Force | Out-Null

$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$databaseName = "ai-gateway-$stamp.dump"
$openWebName = "openwebui-data-$stamp.tar.gz"
$databasePath = Join-Path $Destination $databaseName
$openWebPath = Join-Path $Destination $openWebName
$trainingPath = Join-Path $Destination "training-$stamp.zip"
$comfyPath = Join-Path $Destination "comfy-storage-$stamp.zip"
$databaseTempPath = "/tmp/$databaseName"
$openWebPaused = $false

function Assert-NativeSuccess([string] $message) {
    if ($LASTEXITCODE -ne 0) {
        throw $message
    }
}

try {
    $postgresUser = (docker exec ai-gateway-postgres printenv POSTGRES_USER).Trim()
    Assert-NativeSuccess 'Cannot read the PostgreSQL user from the container.'
    $postgresDatabase = (docker exec ai-gateway-postgres printenv POSTGRES_DB).Trim()
    Assert-NativeSuccess 'Cannot read the PostgreSQL database from the container.'

    docker exec ai-gateway-postgres pg_dump -U $postgresUser -d $postgresDatabase `
        --format=custom --file=$databaseTempPath
    Assert-NativeSuccess 'PostgreSQL backup failed.'
    docker exec ai-gateway-postgres pg_restore --list $databaseTempPath | Out-Null
    Assert-NativeSuccess 'PostgreSQL backup validation failed.'
    docker cp "ai-gateway-postgres:${databaseTempPath}" $databasePath
    Assert-NativeSuccess 'Cannot copy the PostgreSQL backup to Windows.'

    $backupPaths = @($databasePath, $openWebPath)
    $comfySummary = [ordered]@{ Included = $false; Status = $comfyPolicy; Archive = $null; JournalVersion = 1 }
    if ($comfyPolicy -eq 'required') {
        $comfy = Invoke-ComfyStorageBackupTool -Tool $ComfyStorageBackupTool -ToolArguments @(
            '-mode', 'export', '-config', $UpdateConfig, '-archive', $comfyPath
        )
        $backupPaths += $comfyPath
        $comfySummary.Included = $true
        $comfySummary.Status = 'included'
        $comfySummary.Archive = [IO.Path]::GetFileName($comfyPath)
        $comfySummary.ExecutorID = $comfy.executor_id
        $comfySummary.GuardJournalID = $comfy.guard_journal_id
    } elseif ($comfyPolicy -eq 'skipped_incomplete') {
        Write-Warning 'ComfyUI storage journals are excluded. This is an incomplete backup.'
    }
    $trainingSummary = [ordered]@{ Included = $false; DatasetPolicy = 'database'; Archive = $null }
    if (-not $SkipTrainingBackup) {
        $training = Invoke-TrainingBackupTool -Tool $TrainingBackupTool -ToolArguments @(
            '-mode', 'export', '-config', $TrainingConfig, '-archive', $trainingPath,
            '-dataset-policy', $DatasetPolicy
        )
        Assert-TrainingBackupJournal -TrainingManifest $training
        $backupPaths += $trainingPath
        $trainingSummary.Included = $true
        $trainingSummary.Archive = [IO.Path]::GetFileName($trainingPath)
        $trainingSummary.CleanupJournalVersion = $training.cleanup_journal_version
        if ($training.PSObject.Properties['warnings']) {
            foreach ($warning in @($training.warnings)) { Write-Warning $warning }
        }
        foreach ($model in @($training.external_models)) {
            if ($null -ne $model -and $model.PSObject.Properties['error']) {
                Write-Warning "External model inventory: $($model.path): $($model.error)"
            }
        }
    } else {
        Write-Warning 'Trained LoRA files are excluded. This is not a complete training backup.'
    }

    docker pause openwebui | Out-Null
    Assert-NativeSuccess 'Cannot pause OpenWebUI for a consistent volume backup.'
    $openWebPaused = $true
    docker run --rm --volumes-from openwebui -v "${Destination}:/backup" `
        alpine:3.23@sha256:fd791d74b68913cbb027c6546007b3f0d3bc45125f797758156952bc2d6daf40 `
        tar -czf "/backup/$openWebName" -C /app/backend/data .
    Assert-NativeSuccess 'OpenWebUI volume backup failed.'
    docker unpause openwebui | Out-Null
    Assert-NativeSuccess 'Cannot unpause OpenWebUI after backup.'
    $openWebPaused = $false

    docker run --rm -v "${Destination}:/backup:ro" `
        alpine:3.23@sha256:fd791d74b68913cbb027c6546007b3f0d3bc45125f797758156952bc2d6daf40 `
        tar -tzf "/backup/$openWebName" | Out-Null
    Assert-NativeSuccess 'OpenWebUI archive validation failed.'

    $files = $backupPaths | ForEach-Object {
        $item = Get-Item -LiteralPath $_
        $hash = Get-FileHash -LiteralPath $_ -Algorithm SHA256
        [pscustomobject] [ordered]@{
            Name   = $item.Name
            Bytes  = $item.Length
            SHA256 = $hash.Hash.ToLowerInvariant()
        }
    }
    $manifest = [ordered]@{
        Version   = 3
        CreatedAt = (Get-Date).ToUniversalTime().ToString('o')
        Files     = $files
        Training  = $trainingSummary
        ComfyStorage = $comfySummary
    }
    $manifestPath = Join-Path $Destination "backup-$stamp.json"
    $manifest | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $manifestPath -Encoding UTF8

    if (-not $SkipRestoreDrill) {
        & (Join-Path $PSScriptRoot 'restore.ps1') -Manifest $manifestPath -TrainingBackupTool $TrainingBackupTool `
            -ComfyStorageBackupTool $ComfyStorageBackupTool -ComfyStorageRestorePython $ComfyStorageRestorePython
        $expiredManifests = @(Get-ChildItem -LiteralPath $Destination -Filter 'backup-*.json' -File |
            Sort-Object Name -Descending | Select-Object -Skip $Keep)
        foreach ($expiredManifest in $expiredManifests) {
            $expired = Get-Content -LiteralPath $expiredManifest.FullName -Raw -Encoding UTF8 | ConvertFrom-Json
            foreach ($file in @($expired.Files)) {
                $candidate = [IO.Path]::GetFullPath((Join-Path $Destination ([IO.Path]::GetFileName($file.Name))))
                if ([IO.Path]::GetDirectoryName($candidate) -ne $Destination) {
                    throw "Refusing to remove a backup outside $Destination"
                }
                if (Test-Path -LiteralPath $candidate -PathType Leaf) {
                    Remove-Item -LiteralPath $candidate -Force
                }
            }
            Remove-Item -LiteralPath $expiredManifest.FullName -Force
        }
    } else {
        Write-Warning 'Restore drill and backup retention were skipped; no previously verified set was removed.'
    }
    Write-Host "Backup completed: $manifestPath" -ForegroundColor Green
    $files | Format-Table -AutoSize
} finally {
    if ($openWebPaused) {
        docker unpause openwebui | Out-Null
    }
    docker exec ai-gateway-postgres rm -f $databaseTempPath 2>$null
}
