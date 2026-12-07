param([switch]$CheckOnly)
$ErrorActionPreference = 'Stop'
throw 'This one-shot attempt completed successfully on 2026-10-20 and is disabled against reuse.'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1/compact-attempt3'
$diskPath = 'C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx'
$helper = Join-Path $PSScriptRoot 'compact-docker-approved-r3.ps1'
$resultPath = Join-Path $evidence 'result.json'
$cancelPath = Join-Path $evidence 'cancelled'
$expectedRunning = @('ai-access-gateway', 'ai-gateway-harness', 'ai-gateway-harness-ultra', 'ai-gateway-harness-egress', 'ai-gateway-mining-files-preview-20261005', 'interminer-fleet', 'interminer-fleet-postgres', 'ai-content-moderator', 'ai-gateway-postgres', 'comfyui-nginx')
$expectedStopped = @('ai-inference-worker', 'ai-gateway-ui-40768-preview', 'ai-gateway-ui-38312-preview')
$native = @()
$before = @()
$servicesTouched = $false
$desktopTouched = $false
$requestIssued = $false
$recoveryErrors = [Collections.Generic.List[string]]::new()
$report = [ordered]@{ startedAt = [DateTime]::UtcNow.ToString('o'); status = 'failed'; path = $diskPath }
function Save-Record($value, [string]$name) {
    $destination = Join-Path $evidence $name
    $temporary = $destination + '.tmp'
    [IO.File]::WriteAllText($temporary, ($value | ConvertTo-Json -Depth 12), [Text.UTF8Encoding]::new($false))
    Move-Item -LiteralPath $temporary -Destination $destination -Force
}
function Docker([string[]]$Arguments) {
    $output = & docker.exe @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw "Docker command failed ($($Arguments[0])): $($output -join ' ')" }
    return ($output -join "`n")
}
function Read-Containers {
    [string[]]$ids = @((Docker -Arguments @('ps', '-aq')) -split '\s+' | Where-Object { $_ })
    $items = ConvertFrom-Json -InputObject (Docker -Arguments (@('inspect') + $ids)) -NoEnumerate
    foreach ($item in $items) {
        $mounts = @($item.Mounts | Sort-Object Destination | ForEach-Object {
            [ordered]@{ type = $_.Type; name = $_.Name; source = $_.Source; destination = $_.Destination; rw = $_.RW; mode = $_.Mode; propagation = $_.Propagation }
        })
        $identity = [ordered]@{
            id = $item.Id; name = $item.Name.TrimStart('/'); image = $item.Image; imageRef = $item.Config.Image
            mounts = $mounts; restart = $item.HostConfig.RestartPolicy; autoRemove = $item.HostConfig.AutoRemove
        }
        [pscustomobject]@{
            id = $item.Id; name = $item.Name.TrimStart('/'); running = $item.State.Running
            health = $item.State.Health.Status; startedAt = $item.State.StartedAt
            identity = $identity; signature = ($identity | ConvertTo-Json -Depth 10 -Compress)
        }
    }
}
function Assert-Identities($saved, $current) {
    if (@($saved).Count -ne @($current).Count) { throw 'Container inventory changed.' }
    foreach ($old in $saved) {
        $now = @($current | Where-Object { $_.id -eq $old.id })
        if ($now.Count -ne 1 -or $now[0].signature -cne $old.signature) { throw "Container identity changed: $($old.name)" }
    }
}
function Assert-Native {
    foreach ($old in $native) {
        $now = Get-Process -Id $old.id -ErrorAction Stop
        if ($now.ProcessName -ne $old.name -or $now.StartTime.ToUniversalTime().ToString('o') -ne $old.startedAt) { throw 'A protected native process changed.' }
    }
}
function Assert-Idle {
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM model_install_jobs WHERE state IN ('queued','running','reconciling'));"
    if ((Docker -Arguments @('exec', 'ai-gateway-postgres', 'psql', '-U', 'ai_gateway', '-d', 'ai_gateway', '-At', '-c', $sql)).Trim() -ne '0') { throw 'Gateway has active work; maintenance cancelled.' }
    $check = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
    $harness = Docker -Arguments @('exec', 'ai-gateway-harness', 'node', '--input-type=module', '-e', $check) | ConvertFrom-Json
    if ($harness.running -ne 0) { throw 'Harness has active work.' }
    $check = 'import sqlite3; print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
    if ((Docker -Arguments @('exec', 'ai-gateway-harness-ultra', '/usr/bin/python3', '-c', $check)).Trim() -ne '0') { throw 'Ultra has active work.' }
    $queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 10
    if (@($queue.queue_running).Count -ne 0 -or @($queue.queue_pending).Count -ne 0) { throw 'ComfyUI has active work.' }
}
function Assert-Ready {
    if (Test-Path -LiteralPath $cancelPath) { throw 'Attempt cancelled.' }
    if (Test-Path -LiteralPath $resultPath) { throw 'Helper already finished.' }
    $launch = Get-Content -LiteralPath (Join-Path $evidence 'launch.json') -Raw | ConvertFrom-Json
    $ready = Get-Content -LiteralPath (Join-Path $evidence 'ready.json') -Raw | ConvertFrom-Json
    if ($ready.token -ne $launch.token -or !$ready.administrator -or $ready.path -ne $diskPath) { throw 'Invalid administrator readiness.' }
    if ((Get-FileHash -LiteralPath $helper).Hash -ne $launch.helperSHA256) { throw 'Helper changed after authorization.' }
    if (([DateTime]$ready.expiresAt).ToUniversalTime() -ne ([DateTime]$launch.expiresAt).ToUniversalTime() -or ([DateTime]$ready.expiresAt).ToUniversalTime() -lt [DateTime]::UtcNow.AddMinutes(4)) { throw 'Not enough authorization time remains.' }
    $process = Get-CimInstance Win32_Process -Filter "ProcessId = $($ready.pid)"
    if (!$process -or $process.Name -ne 'powershell.exe' -or [Math]::Abs(($process.CreationDate.ToUniversalTime() - ([DateTime]$ready.processStartedAt).ToUniversalTime()).TotalMilliseconds) -gt 1) { throw 'Elevated helper PID or creation time mismatch.' }
    $actualPath = Get-LimitedProcessPath ([int]$ready.pid)
    if ($actualPath -ne 'C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe' -or $ready.executablePath -ne $actualPath) { throw 'Elevated helper executable identity mismatch.' }
    return $ready
}
function Get-LimitedProcessPath([int]$processId) {
    if (!('DockerCompactionProcessQuery' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.Text;
using System.Runtime.InteropServices;
public static class DockerCompactionProcessQuery {
    [DllImport("kernel32.dll", SetLastError=true)] public static extern IntPtr OpenProcess(uint access, bool inherit, int id);
    [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)] public static extern bool QueryFullProcessImageName(IntPtr process, uint flags, StringBuilder name, ref uint length);
    [DllImport("kernel32.dll")] public static extern bool CloseHandle(IntPtr handle);
}
'@
    }
    $handle = [DockerCompactionProcessQuery]::OpenProcess(0x1000, $false, $processId)
    if ($handle -eq [IntPtr]::Zero) { throw 'Cannot query helper process identity.' }
    try {
        $name = [Text.StringBuilder]::new(1024)
        [uint32]$length = 1024
        if (![DockerCompactionProcessQuery]::QueryFullProcessImageName($handle, 0, $name, [ref]$length)) { throw 'Cannot read helper executable path.' }
        return $name.ToString()
    } finally { $null = [DockerCompactionProcessQuery]::CloseHandle($handle) }
}
function Wait-Healthy([string]$id, [int]$seconds = 180) {
    $deadline = [DateTime]::UtcNow.AddSeconds($seconds)
    do {
        $items = ConvertFrom-Json -InputObject (Docker -Arguments @('inspect', $id)) -NoEnumerate
        $item = $items[0]
        if ($item.State.Running -and (!$item.State.Health -or $item.State.Health.Status -eq 'healthy')) { return }
        Start-Sleep -Seconds 3
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "Container did not recover: $id"
}
if ($CheckOnly) {
    $ready = Assert-Ready
    $checkContainers = @(Read-Containers)
    Assert-Identities $checkContainers @(Read-Containers)
    Assert-Idle
    [pscustomobject]@{ elevatedHelperPid = $ready.pid; ready = $true; containerCount = $checkContainers.Count; idle = $true } | ConvertTo-Json
    exit 0
}
try {
    $ready = Assert-Ready
    $before = @(Read-Containers)
    $running = @($before | Where-Object { $_.running })
    $stopped = @($before | Where-Object { !$_.running })
    if (@(Compare-Object ($expectedRunning | Sort-Object) ($running.name | Sort-Object)).Count -or @(Compare-Object ($expectedStopped | Sort-Object) ($stopped.name | Sort-Object)).Count) { throw 'Unexpected running or stopped container set.' }
    if (@($running | Where-Object { $_.identity.autoRemove }).Count) { throw 'Auto-remove containers cannot be preserved.' }
    $native = @(Get-Process -Id 21600, 26932 | ForEach-Object { [ordered]@{ id = $_.Id; name = $_.ProcessName; startedAt = $_.StartTime.ToUniversalTime().ToString('o') } })
    if ($native.Count -ne 2 -or $native[0].name -ne 'python' -or $native[1].name -ne 'SRBMiner-MULTI') { throw 'Unexpected protected native processes.' }
    $distros = ((& wsl --list --quiet --running) -join "`n").Replace([string][char]0, '').Trim()
    if ($LASTEXITCODE -ne 0 -or $distros -ne 'docker-desktop') { throw 'Unexpected WSL work; do not shut it down.' }
    Assert-Idle
    Save-Record $before 'containers-before.json'
    Save-Record $native 'native-before.json'
    $report.freeBeforeBytes = [IO.DriveInfo]::new('C:\').AvailableFreeSpace
    $report.diskBeforeBytes = (Get-Item -LiteralPath $diskPath).Length
    $null = Assert-Ready
    Assert-Native
    $current = @(Read-Containers)
    Assert-Identities $before $current
    Assert-Idle
    Write-Output 'Preflight passed; gracefully stopping the ten original containers.'
    $servicesTouched = $true
    $stopOrder = @('ai-access-gateway', 'ai-gateway-mining-files-preview-20261005', 'ai-gateway-harness', 'ai-gateway-harness-ultra', 'ai-gateway-harness-egress', 'interminer-fleet', 'comfyui-nginx', 'ai-content-moderator', 'interminer-fleet-postgres', 'ai-gateway-postgres')
    foreach ($name in $stopOrder) {
        $item = $before | Where-Object { $_.name -eq $name }
        $null = Docker -Arguments @('stop', '--time', '60', $item.id)
    }
    if ((Docker -Arguments @('ps', '-q')).Trim()) { throw 'A container is still running.' }
    Write-Output 'Containers stopped; stopping Docker Desktop and WSL.'
    $desktopTouched = $true
    $null = Docker -Arguments @('desktop', 'stop')
    & wsl --shutdown
    if ($LASTEXITCODE -ne 0) { throw 'WSL shutdown failed.' }
    $deadline = [DateTime]::UtcNow.AddSeconds(45)
    while (Get-Process -Name 'com.docker.backend' -ErrorAction SilentlyContinue) {
        if ([DateTime]::UtcNow -ge $deadline) { throw 'Docker backend did not stop.' }
        Start-Sleep -Seconds 1
    }
    Assert-Native
    $launch = Get-Content -LiteralPath (Join-Path $evidence 'launch.json') -Raw | ConvertFrom-Json
    if (([DateTime]$launch.expiresAt).ToUniversalTime() -lt [DateTime]::UtcNow.AddMinutes(1)) { throw 'Authorization expired before offline request.' }
    Save-Record ([ordered]@{ token = $launch.token; path = $diskPath; issuedAt = [DateTime]::UtcNow.ToString('o'); expiresAt = [DateTime]::UtcNow.AddSeconds(45).ToString('o') }) 'request.json'
    $requestIssued = $true
    Write-Output 'Disk is offline; elevated compaction requested.'
    while (!(Test-Path -LiteralPath $resultPath)) {
        if (!(Get-Process -Id $ready.pid -ErrorAction SilentlyContinue)) { throw 'Compactor exited without a terminal result.' }
        Start-Sleep -Seconds 2
    }
    $compact = Get-Content -LiteralPath $resultPath -Raw | ConvertFrom-Json
    $report.compaction = $compact
    if ($compact.token -ne $launch.token -or $compact.status -ne 'completed') { throw "Compaction failed: $($compact.error)" }
    Write-Output "Compaction completed; reclaimed $($compact.reclaimedBytes) bytes. Restoring services."
    $report.status = 'compacted'
} catch {
    $report.error = $_.Exception.Message
    Write-Output "Maintenance notice: $($report.error)"
} finally {
    if (!(Test-Path -LiteralPath $resultPath)) {
        [IO.File]::WriteAllText($cancelPath, 'Controller will not issue any further request.', [Text.UTF8Encoding]::new($false))
    }
    if ($requestIssued) {
        # Never reopen a disk while the privileged compactor may still own it.
        while (!(Test-Path -LiteralPath $resultPath) -and (Get-Process -Id $ready.pid -ErrorAction SilentlyContinue)) { Start-Sleep -Seconds 2 }
    }
    if ($servicesTouched) {
        try {
            if ($desktopTouched) {
                Write-Output 'Starting Docker Desktop.'
                $null = Docker -Arguments @('desktop', 'start')
                $deadline = [DateTime]::UtcNow.AddMinutes(4)
                do {
                    $probe = & docker.exe info --format '{{.ServerVersion}}' 2>$null
                    if ($LASTEXITCODE -eq 0) { break }
                    if ([DateTime]::UtcNow -ge $deadline) { throw 'Docker engine restart timed out.' }
                    Start-Sleep -Seconds 3
                } while ($true)
            }
            $current = @(Read-Containers)
            Assert-Identities $before $current
            $startOrder = @('ai-gateway-postgres', 'interminer-fleet-postgres', 'ai-content-moderator', 'ai-gateway-harness-egress', 'ai-gateway-harness-ultra', 'ai-gateway-harness', 'ai-access-gateway', 'interminer-fleet', 'comfyui-nginx', 'ai-gateway-mining-files-preview-20261005')
            foreach ($name in $startOrder) {
                $item = $before | Where-Object { $_.name -eq $name }
                try {
                    $null = Docker -Arguments @('start', $item.id)
                    Wait-Healthy $item.id
                    Write-Output "Recovered: $name"
                } catch { $recoveryErrors.Add("${name}: $($_.Exception.Message)") }
            }
            $after = @(Read-Containers)
            Assert-Identities $before $after
            foreach ($item in $before) {
                $now = $after | Where-Object { $_.id -eq $item.id }
                if ($now.running -ne $item.running) { $recoveryErrors.Add("Running-state mismatch: $($item.name)") }
            }
            Save-Record $after 'containers-after.json'
        } catch { $recoveryErrors.Add($_.Exception.Message) }
    }
    try { Assert-Native } catch { $recoveryErrors.Add($_.Exception.Message) }
    $report.recoveryErrors = @($recoveryErrors.ToArray())
    $report.diskAfterRecoveryBytes = (Get-Item -LiteralPath $diskPath).Length
    $report.freeAfterBytes = [IO.DriveInfo]::new('C:\').AvailableFreeSpace
    $report.completedAt = [DateTime]::UtcNow.ToString('o')
    if ($report.status -eq 'compacted' -and $recoveryErrors.Count -eq 0) { $report.status = 'completed' }
    Save-Record $report 'controller-result.json'
    $report | ConvertTo-Json -Depth 10
}
if ($report.status -ne 'completed') { exit 1 }
