$ErrorActionPreference = 'Stop'
$directory = 'C:\ProgramData\AI-Mining-Agent'
$configPath = Join-Path $directory 'config.json'
$executable = Join-Path $directory 'mining-agent.exe'
$taskName = 'AI Access Gateway Mining Agent'
$config = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
$headers = @{Authorization = "Bearer $($config.token)"}
$inventory = Invoke-RestMethod -Uri 'http://127.0.0.1:8092/v1/inventory' -Headers $headers
if (@($inventory.states | Where-Object {$_.running}).Count) { throw 'A miner is running; agent restart cancelled.' }
$session = Invoke-RestMethod -Uri 'http://127.0.0.1:8092/v2/session' -Headers $headers
if ($session.protocol -ne 2) { throw 'Installed agent does not support protocol 2.' }
if ($session.required) { Write-Output 'Mining fencing is already enabled.'; exit 0 }
$task = Get-ScheduledTask -TaskName $taskName
if ($task.Actions.Count -ne 1 -or $task.Actions[0].Execute -ne $executable) { throw 'Unexpected mining agent task action.' }
$processes = @(Get-CimInstance Win32_Process | Where-Object {$_.Name -eq 'mining-agent.exe'})
$listeners = @(Get-NetTCPConnection -LocalPort 8092 -State Listen)
if ($processes.Count -ne 1 -or -not @($listeners | Where-Object {$_.OwningProcess -eq $processes[0].ProcessId}).Count) {
    throw 'Expected one mining agent process owning its authenticated listener.'
}
$protected = @(Get-CimInstance Win32_Process | Where-Object {
    $_.Name -match 'ollama|inference-worker' -or ($_.Name -eq 'python.exe' -and $_.ExecutablePath -like 'C:\Work\Python312\*')
} | Select-Object ProcessId,CreationDate,Name)
$backup = Join-Path $directory ('config.json.pre-fencing-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '.bak')
Copy-Item -LiteralPath $configPath -Destination $backup
$backupAcl = Get-Acl -LiteralPath $backup
$backupAcl.SetSecurityDescriptorSddlForm((Get-Acl -LiteralPath $configPath).Sddl, [Security.AccessControl.AccessControlSections]::Access)
Set-Acl -LiteralPath $backup -AclObject $backupAcl
$config | Add-Member -NotePropertyName require_fenced_commands -NotePropertyValue $true -Force
try {
    [IO.File]::WriteAllText($configPath, ($config | ConvertTo-Json -Depth 20), [Text.UTF8Encoding]::new($false))
    Stop-ScheduledTask -TaskName $taskName
    for ($i=0;$i -lt 30;$i++) {
        if (-not (Get-Process -Id $processes[0].ProcessId -ErrorAction SilentlyContinue)) { break }
        Start-Sleep -Milliseconds 200
    }
    if (Get-Process -Id $processes[0].ProcessId -ErrorAction SilentlyContinue) { throw 'Mining agent task did not stop.' }
    Start-ScheduledTask -TaskName $taskName
    $ready = $false
    for ($i=0;$i -lt 40;$i++) {
        Start-Sleep -Milliseconds 250
        try {
            $s = Invoke-RestMethod -Uri 'http://127.0.0.1:8092/v2/session' -Headers $headers
            if ($s.protocol -eq 2 -and $s.required) { $ready = $true; break }
        } catch {}
    }
    if (-not $ready) { throw 'Coordinated mining agent did not become ready.' }
} catch {
    Copy-Item -LiteralPath $backup -Destination $configPath -Force
    Stop-ScheduledTask -TaskName $taskName
    Start-Sleep -Seconds 1
    Start-ScheduledTask -TaskName $taskName
    throw
}
$after = @(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach ($p in $protected) {
    if (-not @($after | Where-Object {$_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate}).Count) {
        throw "Protected process changed: $($p.Name)"
    }
}
Write-Output 'Mining agent ready: coordinated command protocol 2 required.'
Write-Output 'Miner scripts, selected profile, ComfyUI and text executors unchanged.'
