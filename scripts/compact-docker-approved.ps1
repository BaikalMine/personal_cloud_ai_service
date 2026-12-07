param([Parameter(Mandatory)][Guid]$RunToken,[Parameter(Mandatory)][DateTime]$ExpiresAt)
$ErrorActionPreference = 'Stop'
throw 'This one-shot attempt was cancelled without taking Docker offline. Prepare a new reviewed attempt.'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1/compact-attempt1'
$path = 'C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx'
$resultPath = Join-Path $evidence 'result.json'
$cancelPath = Join-Path $evidence 'cancelled'
$requestPath = Join-Path $evidence 'request.json'
$result = [ordered]@{token=$RunToken.ToString();pid=$PID;path=$path;status='failed';startedAt=[DateTime]::UtcNow.ToString('o')}
function Save-Record($value,[string]$name) {
    [IO.File]::WriteAllText((Join-Path $evidence $name),($value|ConvertTo-Json -Depth 6),[Text.UTF8Encoding]::new($false))
}
function Assert-Current {
    if (Test-Path -LiteralPath $cancelPath) { throw 'This compaction attempt was cancelled.' }
    if ([DateTime]::UtcNow -ge $ExpiresAt.ToUniversalTime()) { throw 'This compaction attempt expired.' }
}
try {
    if (!(Test-Path -LiteralPath $evidence) -or (Test-Path -LiteralPath $resultPath)) { throw 'Missing or previously completed attempt.' }
    Assert-Current
    if ($ExpiresAt.ToUniversalTime() -gt [DateTime]::UtcNow.AddMinutes(12)) { throw 'Authorization lifetime is too long.' }
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Windows administrator token is required.' }
    $disk = Get-VHD -Path $path -ErrorAction Stop
    if ($disk.VhdType -ne 'Dynamic') { throw 'Expected the reviewed dynamic Docker disk.' }
    Save-Record ([ordered]@{token=$RunToken.ToString();pid=$PID;path=$path;readyAt=[DateTime]::UtcNow.ToString('o');expiresAt=$ExpiresAt.ToUniversalTime().ToString('o')}) 'ready.json'
    while (!(Test-Path -LiteralPath $requestPath)) { Assert-Current; Start-Sleep -Milliseconds 500 }
    Assert-Current
    $request = Get-Content -LiteralPath $requestPath -Raw | ConvertFrom-Json
    if ($request.token -ne $RunToken.ToString() -or [DateTime]::Parse($request.expiresAt).ToUniversalTime() -le [DateTime]::UtcNow) { throw 'Invalid or expired offline request.' }
    if (Get-Process -Name 'com.docker.backend' -ErrorAction SilentlyContinue) { throw 'Docker backend is still running.' }
    $item = Get-Item -LiteralPath $path -Force
    if ($item.FullName -ne $path -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Unexpected disk file.' }
    $disk = Get-VHD -Path $path -ErrorAction Stop
    if ($disk.Attached -or $disk.VhdType -ne 'Dynamic') { throw 'Docker disk must be detached and dynamic.' }
    $handle = [IO.File]::Open($path,[IO.FileMode]::Open,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)
    $handle.Dispose()
    Assert-Current
    $result.beforeBytes = $item.Length
    $result.status = 'compacting'
    Save-Record $result 'progress.json'
    Optimize-VHD -Path $path -Mode Full -ErrorAction Stop
    $result.afterBytes = (Get-Item -LiteralPath $path).Length
    $result.reclaimedBytes = $result.beforeBytes - $result.afterBytes
    $result.status = 'completed'
} catch { $result.error = $_.Exception.Message }
finally { $result.completedAt = [DateTime]::UtcNow.ToString('o'); Save-Record $result 'result.json' }
if ($result.status -ne 'completed') { exit 1 }
