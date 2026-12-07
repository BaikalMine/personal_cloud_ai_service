[CmdletBinding()]
param(
    [string]$Executable,
    [string]$ExpectedSHA256 = '358D6CF6F145F9E24DB68566EAA2BC697615B2A426CE5987A0CD87B04BCBD9FC',
    [string]$Receipt
)
$ErrorActionPreference = 'Stop'
$artifact = Join-Path $PSScriptRoot '../artifacts/candidate-20261119-realix-design'
if (!$Executable) { $Executable = Join-Path $artifact 'system-monitor.exe' }
if (!$Receipt) { $Receipt = Join-Path $artifact 'system-monitor-upgrade.json' }
$taskName = 'AI Access Gateway System Monitor'
$install = Join-Path $env:ProgramData 'AI-System-Monitor'
$target = Join-Path $install 'system-monitor.exe'
$configPath = Join-Path $install 'system-monitor.json'
$stamp = [Guid]::NewGuid().ToString('N')
$stage = Join-Path $install "system-monitor-$stamp.stage.exe"
$backup = Join-Path $install "system-monitor-$stamp.previous.exe"
$receiptPath = [IO.Path]::GetFullPath($Receipt)
$state = [ordered]@{result='failed'; phase='authorization'; changed=$false; rolled_back=$false}
$stopping = $false
$replaced = $false

function Write-Receipt {
    $state.completed_utc = [DateTime]::UtcNow.ToString('o')
    $tempReceipt = "$receiptPath.$stamp.tmp"
    [IO.File]::WriteAllText($tempReceipt, ($state | ConvertTo-Json -Depth 6), [Text.UTF8Encoding]::new($false))
    Move-Item -LiteralPath $tempReceipt -Destination $receiptPath -Force
}
function Wait-Monitor([int]$Seconds) {
    $deadline = [DateTime]::UtcNow.AddSeconds($Seconds)
    do {
        try {
            $health = Invoke-RestMethod -Uri 'http://127.0.0.1:8094/healthz' -TimeoutSec 2
            if ($health.status -eq 'ok') { return }
        } catch {}
        Start-Sleep -Milliseconds 450
    } while ([DateTime]::UtcNow -lt $deadline)
    throw 'System monitor readiness was not confirmed.'
}
function Stop-Monitor {
    Stop-ScheduledTask -TaskPath '\' -TaskName $taskName
    $deadline = [DateTime]::UtcNow.AddSeconds(18)
    do {
        $current = Get-ScheduledTask -TaskPath '\' -TaskName $taskName
        $running = Get-CimInstance Win32_Process -Filter "Name = 'system-monitor.exe'" |
            Where-Object { $_.ExecutablePath -and $_.ExecutablePath.Equals($target, [StringComparison]::OrdinalIgnoreCase) }
        if ($current.State -ne 'Running' -and !$running) { return }
        Start-Sleep -Milliseconds 350
    } while ([DateTime]::UtcNow -lt $deadline)
    throw 'The existing monitoring task did not stop.'
}

try {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = [Security.Principal.WindowsPrincipal]::new($identity)
    if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw 'An elevated Windows PowerShell is required.'
    }
    $state.phase = 'inspect'
    $source = (Resolve-Path -LiteralPath $Executable).Path
    if ($ExpectedSHA256 -notmatch '^[0-9A-Fa-f]{64}$' -or (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash -ne $ExpectedSHA256) {
        throw 'The staged executable does not match the verified SHA-256.'
    }
    foreach ($file in @($install, $target, $configPath)) {
        $item = Get-Item -LiteralPath $file -Force
        if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) {
            throw 'Unexpected reparse point in the monitor installation.'
        }
    }
    $task = Get-ScheduledTask -TaskPath '\' -TaskName $taskName
    $actions = @($task.Actions)
    if ($actions.Count -ne 1 -or [IO.Path]::GetFullPath($actions[0].Execute.Trim('"')) -ne $target -or
        $actions[0].Arguments -notin @("-config `"$configPath`"", "-config $configPath")) {
        throw 'The existing monitoring task does not point at the expected installation.'
    }
    $config = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
    if (!$config.token -or $config.listen_address -notmatch ':8094$') {
        throw 'The configured system monitor does not match the expected listener.'
    }
    $auth = @{Authorization = 'Bearer ' + $config.token}
    $configSHA = (Get-FileHash -LiteralPath $configPath -Algorithm SHA256).Hash
    $oldSHA = (Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash
    $access = [Security.AccessControl.AccessControlSections]::Access
    $oldAccess = (Get-Acl -LiteralPath $target).GetSecurityDescriptorSddlForm($access)
    $state.previous_sha256 = $oldSHA
    $state.candidate_sha256 = $ExpectedSHA256
    Wait-Monitor 6
    if ($oldSHA -ne $ExpectedSHA256) {
        $state.phase = 'stage'
        Copy-Item -LiteralPath $source -Destination $stage
        if ((Get-FileHash -LiteralPath $stage -Algorithm SHA256).Hash -ne $ExpectedSHA256) {
            throw 'The protected staged binary failed its hash check.'
        }
        $state.phase = 'replace'
        $stopping = $true
        Stop-Monitor
        [IO.File]::Replace($stage, $target, $backup)
        $replaced = $true
        if ((Get-FileHash -LiteralPath $backup -Algorithm SHA256).Hash -ne $oldSHA) {
            throw 'The rollback copy did not match the active binary.'
        }
        Start-ScheduledTask -TaskPath '\' -TaskName $taskName
        Wait-Monitor 35
        if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $ExpectedSHA256 -or
            (Get-FileHash -LiteralPath $configPath -Algorithm SHA256).Hash -ne $configSHA -or
            (Get-Acl -LiteralPath $target).GetSecurityDescriptorSddlForm($access) -ne $oldAccess) {
            throw 'The installed binary, preserved configuration, or access rules failed verification.'
        }
        $state.backup = $backup
        $state.changed = $true
    }
    $state.phase = 'collect'
    $state.result = 'healthy_partial'
    for ($i = 0; $i -lt 5; $i++) {
        try {
            $current = Invoke-RestMethod -Uri 'http://127.0.0.1:8094/v1/system' -Headers $auth -TimeoutSec 9
            $state.volumes = @($current.windows.volumes | Where-Object { $_.total_bytes -gt 0 }).Count
            $state.disks = @($current.windows.physical_disks | Where-Object { $null -ne $_.read_bytes_per_second }).Count
            $state.workloads = @($current.windows.workloads | Where-Object { $null -ne $_.working_set_bytes -or $null -ne $_.private_bytes }).Count
            if ($state.volumes -gt 0 -and $state.disks -gt 0 -and $state.workloads -gt 0) {
                $state.result = 'healthy'
                break
            }
        } catch {}
        Start-Sleep -Seconds 3
    }
    $state.phase = 'complete'
} catch {
    $state.error_type = $_.Exception.GetType().Name
    if ($stopping) {
        try {
            if ($replaced) {
                Stop-Monitor
                $failed = Join-Path $install "system-monitor-$stamp.rejected.exe"
                [IO.File]::Replace($backup, $target, $failed)
                if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -ne $oldSHA) { throw 'Rollback hash mismatch.' }
            }
            Start-ScheduledTask -TaskPath '\' -TaskName $taskName
            Wait-Monitor 35
            $state.rolled_back = $true
        } catch {
            $state.rollback_error_type = $_.Exception.GetType().Name
        }
    }
    $state.result = 'failed'
} finally {
    Write-Receipt
}
if ($state.result -eq 'failed') { exit 1 }
