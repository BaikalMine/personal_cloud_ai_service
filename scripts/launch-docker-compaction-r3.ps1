$ErrorActionPreference = 'Stop'
throw 'This one-shot attempt completed successfully on 2026-10-20 and is disabled against reuse.'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1/compact-attempt3'
if (Test-Path -LiteralPath $evidence) { throw 'This one-shot attempt already exists.' }
$null = New-Item -ItemType Directory -Path $evidence
$token = [Guid]::NewGuid()
$expires = [DateTime]::UtcNow.AddMinutes(12).ToString('o')
$helper = Join-Path $PSScriptRoot 'compact-docker-approved-r3.ps1'
$record = [ordered]@{
    token = $token.ToString(); launcherPid = $PID
    launcherStartedAt = (Get-Process -Id $PID).StartTime.ToUniversalTime().ToString('o')
    expiresAt = $expires; helperSHA256 = (Get-FileHash -LiteralPath $helper).Hash
}
[IO.File]::WriteAllText((Join-Path $evidence 'launch.json'), ($record | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
$arguments = '-NoProfile -NonInteractive -ExecutionPolicy Bypass -File "' + $helper + '" -RunToken ' + $token.ToString() + ' -ExpiresAt "' + $expires + '"'
try {
    $process = Start-Process -FilePath 'C:/Windows/System32/WindowsPowerShell/v1.0/powershell.exe' -ArgumentList $arguments -Verb RunAs -WindowStyle Hidden -PassThru
    [pscustomobject]@{ helperPid = $process.Id; status = 'launched' } | ConvertTo-Json
} catch {
    [IO.File]::WriteAllText((Join-Path $evidence 'cancelled'), 'Elevation did not complete.', [Text.UTF8Encoding]::new($false))
    [pscustomobject]@{ status = 'elevation_failed'; message = $_.Exception.Message } | ConvertTo-Json
}
