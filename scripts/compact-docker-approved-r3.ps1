param([Parameter(Mandatory)][Guid]$RunToken, [Parameter(Mandatory)][DateTime]$ExpiresAt)
$ErrorActionPreference = 'Stop'
throw 'This one-shot attempt completed successfully on 2026-10-20 and is disabled against reuse.'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1/compact-attempt3'
$path = 'C:\Users\AI-SERVER\AppData\Local\Docker\wsl\disk\docker_data.vhdx'
$resultPath = Join-Path $evidence 'result.json'
$cancelPath = Join-Path $evidence 'cancelled'
$requestPath = Join-Path $evidence 'request.json'
$result = [ordered]@{ token = $RunToken.ToString(); pid = $PID; path = $path; status = 'failed'; startedAt = [DateTime]::UtcNow.ToString('o') }
function Save-Record($value, [string]$name) {
    $destination = Join-Path $evidence $name
    $temporary = $destination + '.tmp'
    [IO.File]::WriteAllText($temporary, ($value | ConvertTo-Json -Depth 8), [Text.UTF8Encoding]::new($false))
    Move-Item -LiteralPath $temporary -Destination $destination -Force
}
function Assert-Current {
    if (Test-Path -LiteralPath $cancelPath) { throw 'This attempt was cancelled.' }
    if ([DateTime]::UtcNow -ge $ExpiresAt.ToUniversalTime()) { throw 'This attempt expired.' }
}
function Assert-Path {
    $item = Get-Item -LiteralPath $path -Force
    if ($item.FullName -ne $path) { throw 'Unexpected disk path.' }
    $part = $item
    while ($null -ne $part) {
        if ($part.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Reparse points are not allowed on the disk path.' }
        if ($part -is [IO.FileInfo]) { $part = $part.Directory } else { $part = $part.Parent }
    }
}
try {
    if (!(Test-Path -LiteralPath $evidence) -or (Test-Path -LiteralPath $resultPath)) { throw 'Missing or completed one-shot attempt.' }
    Assert-Current
    if ($ExpiresAt.ToUniversalTime() -gt [DateTime]::UtcNow.AddMinutes(13)) { throw 'Authorization lifetime is too long.' }
    $launch = Get-Content -LiteralPath (Join-Path $evidence 'launch.json') -Raw | ConvertFrom-Json
    if ($launch.token -ne $RunToken.ToString() -or (Get-FileHash -LiteralPath $PSCommandPath).Hash -ne $launch.helperSHA256) { throw 'Helper identity mismatch.' }
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Windows administrator token is required.' }
    Assert-Path
    $disk = Get-VHD -Path $path -ErrorAction Stop
    if ($disk.VhdType -ne 'Dynamic') { throw 'Expected the reviewed dynamic Docker disk.' }
    Save-Record ([ordered]@{
        token = $RunToken.ToString(); pid = $PID; path = $path
        processStartedAt = (Get-Process -Id $PID).StartTime.ToUniversalTime().ToString('o')
        executablePath = [Diagnostics.Process]::GetCurrentProcess().MainModule.FileName
        readyAt = [DateTime]::UtcNow.ToString('o'); expiresAt = $ExpiresAt.ToUniversalTime().ToString('o')
        administrator = $true
    }) 'ready.json'
    while (!(Test-Path -LiteralPath $requestPath)) { Assert-Current; Start-Sleep -Milliseconds 500 }
    Assert-Current
    $request = Get-Content -LiteralPath $requestPath -Raw | ConvertFrom-Json
    $requestExpiry = ([DateTime]$request.expiresAt).ToUniversalTime()
    if ($request.token -ne $RunToken.ToString() -or $request.path -ne $path -or $requestExpiry -le [DateTime]::UtcNow -or $requestExpiry -gt $ExpiresAt.ToUniversalTime()) { throw 'Invalid offline request.' }
    if (Get-Process -Name 'com.docker.backend' -ErrorAction SilentlyContinue) { throw 'Docker backend is still running.' }
    Assert-Path
    $disk = Get-VHD -Path $path -ErrorAction Stop
    if ($disk.Attached -or $disk.VhdType -ne 'Dynamic') { throw 'Docker disk must be detached and dynamic.' }
    $handle = [IO.File]::Open($path, [IO.FileMode]::Open, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
    $handle.Dispose()
    Assert-Current
    $result.beforeBytes = (Get-Item -LiteralPath $path).Length
    $result.status = 'compacting'
    Save-Record $result 'progress.json'
    Optimize-VHD -Path $path -Mode Full -ErrorAction Stop
    $result.afterBytes = (Get-Item -LiteralPath $path).Length
    $result.reclaimedBytes = $result.beforeBytes - $result.afterBytes
    $result.status = 'completed'
} catch {
    $result.status = 'failed'
    $result.error = $_.Exception.Message
} finally {
    $result.completedAt = [DateTime]::UtcNow.ToString('o')
    Save-Record $result 'result.json'
}
if ($result.status -ne 'completed') { exit 1 }
