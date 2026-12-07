#requires -Version 5.1
[CmdletBinding()]
param(
    [switch]$Inspect,
    [switch]$RecordStatus
)

$ErrorActionPreference = 'Stop'
$wsl = Join-Path $env:SystemRoot 'System32\wsl.exe'
$guest = 'docker-desktop'
$statusPath = Join-Path $PSScriptRoot 'last-wsl-cache-check.json'
$status = [ordered]@{
    checkedAtUtc = [DateTimeOffset]::UtcNow.ToString('o')
    decision = 'unknown'
    hostAvailableGiB = $null
    fileCacheGiB = $null
    inactiveFileGiB = $null
    guestIoPressure10s = $null
    busyLogicalCpus = $null
    diskMiBPerSecond = $null
    guestQuiet = $false
}

function Get-IdleSample {
    # Use aggregate CPU ticks and disk counters, not Windows idle or miner GPU use.
    $rows = (& $wsl -d $guest --user root -- timeout 12 sh -c 'head -n 1 /proc/stat; grep -E ''^(pgpgin|pgpgout) '' /proc/vmstat; sleep 5; head -n 1 /proc/stat; grep -E ''^(pgpgin|pgpgout) '' /proc/vmstat; grep -c ''^cpu[0-9]'' /proc/stat')
    if ($LASTEXITCODE -ne 0 -or $rows.Count -ne 7 -or $rows[6] -notmatch '^\d+$') { throw 'Cannot sample WSL activity.' }
    $before = @(($rows[0].Trim() -split '\s+') | Select-Object -Skip 1 -First 8)
    $after = @(($rows[3].Trim() -split '\s+') | Select-Object -Skip 1 -First 8)
    if ($before.Count -ne 8 -or $after.Count -ne 8) { throw 'Missing WSL CPU counters.' }
    $total = 0L
    $busy = 0L
    for ($i = 0; $i -lt 8; $i++) {
        $delta = [long]$after[$i] - [long]$before[$i]
        $total += $delta
        if ($i -notin 3, 4) { $busy += $delta }
    }
    $diskKiB = 0L
    foreach ($i in 1, 2) {
        if ($rows[$i] -notmatch '^pgpg(in|out) (\d+)$' -or $rows[$i+3] -notmatch '^pgpg(in|out) (\d+)$') { throw 'Missing WSL I/O counters.' }
        $diskKiB += ([long]($rows[$i+3] -split ' ')[1] - [long]($rows[$i] -split ' ')[1])
    }
    if ($total -le 0 -or $busy -lt 0 -or $diskKiB -lt 0) { throw 'WSL counters reset during the sample.' }
    return @{
        cores = $busy * [int]$rows[6] / $total
        diskMiBPerSecond = $diskKiB / 5120.0
    }
}

try {
    $os = Get-CimInstance -ClassName Win32_OperatingSystem
    $available = [long]$os.FreePhysicalMemory * 1KB
    $status.hostAvailableGiB = [math]::Round($available / 1GB, 2)
    $env:WSL_UTF8 = '1'
    $running = @(& $wsl --list --quiet --running | ForEach-Object { ($_ -replace "`0", '').Trim() } | Where-Object { $_ })
    if ($LASTEXITCODE -ne 0) { throw 'Cannot list running WSL distributions.' }
    if ($running.Count -ne 1 -or $running[0] -ne $guest) {
        $status.decision = 'docker_not_the_only_running_guest'
        return
    }

    $metrics = (& $wsl -d $guest --user root -- sh -c 'timeout 5 cat /sys/fs/cgroup/memory.stat /proc/pressure/io') -join "`n"
    if ($LASTEXITCODE -ne 0) { throw 'Cannot read WSL memory or I/O pressure.' }
    if ($metrics -notmatch '(?m)^inactive_file ([0-9]+)\s*$') { throw 'Missing inactive file cache counter.' }
    $inactive = [long]$Matches[1]
    $status.inactiveFileGiB = [math]::Round($inactive / 1GB, 2)
    if ($metrics -notmatch '(?m)^file ([0-9]+)\s*$') { throw 'Missing file cache counter.' }
    $fileCache = [long]$Matches[1]
    if ($metrics -notmatch '(?m)^shmem ([0-9]+)\s*$') { throw 'Missing shared memory counter.' }
    $fileCache -= [long]$Matches[1]
    $status.fileCacheGiB = [math]::Round($fileCache / 1GB, 2)
    if ($metrics -notmatch '(?m)^some avg10=([0-9]+\.[0-9]+) ') { throw 'Missing WSL I/O pressure counter.' }
    $ioPressure = [double]::Parse($Matches[1], [Globalization.CultureInfo]::InvariantCulture)
    $status.guestIoPressure10s = $ioPressure

    $reclaim = $null
    if (!$Inspect -and $ioPressure -ge 1.0) {
        $status.decision = 'guest_io_busy'
    } elseif (!$Inspect -and $available -lt 24GB -and $inactive -ge 8GB) {
        $reclaim = 'pressure'
    } elseif (!$Inspect -and $fileCache -le 8GB) {
        $status.decision = 'file_cache_below_threshold'
    } else {
        $sample = Get-IdleSample
        $status.busyLogicalCpus = [math]::Round($sample.cores, 2)
        $status.diskMiBPerSecond = [math]::Round($sample.diskMiBPerSecond, 2)
        $status.guestQuiet = $sample.cores -lt 1 -and $sample.diskMiBPerSecond -lt 4 -and $ioPressure -lt 0.1

        if ($Inspect) {
            $status.decision = 'inspect_only'
        } elseif (!$status.guestQuiet) {
            $status.decision = 'guest_not_idle'
        } else {
            $status.decision = 'waiting_for_second_idle_check'
            if (Test-Path -LiteralPath $statusPath) {
                try {
                    $previous = Get-Content -LiteralPath $statusPath -Raw | ConvertFrom-Json
                    $age = [DateTimeOffset]::UtcNow - [DateTimeOffset]::Parse($previous.checkedAtUtc)
                    if ($previous.guestQuiet -eq $true -and $age.TotalMinutes -ge 5 -and $age.TotalMinutes -le 25) {
                        $reclaim = 'idle'
                    }
                } catch {
                    Write-Verbose 'Previous check unavailable; require another quiet sample.'
                }
            }
        }
    }

    if ($reclaim) {
        # Leave a cache reserve on the idle path and avoid swapping application memory.
        & $wsl -d $guest --user root -- timeout 30 sh -c 'printf ''4G swappiness=0\n'' > /sys/fs/cgroup/memory.reclaim'
        if ($LASTEXITCODE -ne 0) { throw "WSL reclaim returned $LASTEXITCODE (some cache may have been reclaimed)." }
        $status.decision = "${reclaim}_reclaim_completed"
    }
} catch {
    $status.decision = 'error'
    $status.message = $_.Exception.Message
    throw
} finally {
    $json = $status | ConvertTo-Json -Compress
    if ($RecordStatus) {
        $json | Set-Content -LiteralPath $statusPath -Encoding UTF8
    } else {
        Write-Output $json
    }
}
