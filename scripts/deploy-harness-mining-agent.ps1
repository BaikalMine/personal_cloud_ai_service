param([string]$BackupName='harness-gpu-20261010-r1')
$ErrorActionPreference = 'Stop'
$task = 'AI Access Gateway Mining Agent'
$directory = 'C:/ProgramData/AI-Mining-Agent'
$executable = Join-Path $directory 'mining-agent.exe'
$candidate = Join-Path (Split-Path $PSScriptRoot -Parent) 'artifacts/production-release-20261010-harness-gpu-r1/mining-agent.exe'
$settings = Get-Content (Join-Path $directory 'config.json') -Raw | ConvertFrom-Json
$headers = @{Authorization='Bearer '+$settings.token}
$busy = & docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state <> 'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
if ($LASTEXITCODE -ne 0 -or $busy -ne '0') { throw 'GPU work or mining pause active; agent update deferred.' }
$inventory = Invoke-RestMethod 'http://127.0.0.1:8092/v1/inventory' -Headers $headers
$active = @($inventory.states | Where-Object running)
if ($active.Count -gt 1 -or ($active.Count -eq 1 -and (!$active[0].available -or !$active[0].script_path))) { throw 'Active miner identity is not confirmed.' }
$scriptHash = if ($active.Count) {(Get-FileHash -LiteralPath $active[0].script_path -Algorithm SHA256).Hash} else {''}
$action = @((Get-ScheduledTask -TaskName $task).Actions)
if ($action.Count -ne 1 -or $action[0].Execute.Replace('\','/') -ne $executable.Replace('\','/')) { throw 'Unexpected agent task.' }
$old = @(Get-CimInstance Win32_Process | Where-Object Name -eq 'mining-agent.exe')
if ($old.Count -ne 1) { throw 'Expected exactly one agent.' }
if ($BackupName -notmatch '^harness-gpu-[a-z0-9-]+$') {throw 'Invalid backup name.'}
$backup = Join-Path $directory (Join-Path 'backups' $BackupName)
if (Test-Path $backup) { throw 'Backup already exists.' }
New-Item -ItemType Directory $backup | Out-Null
Copy-Item -LiteralPath $executable -Destination (Join-Path $backup 'mining-agent.exe')
$protected = @(Get-CimInstance Win32_Process | Where-Object {$_.Name -in @('python.exe','ollama.exe','ollama-proxy.exe','inference-worker.exe')} | Select-Object ProcessId,CreationDate)
Stop-ScheduledTask -TaskName $task
for ($i=0;$i -lt 50;$i++) {
    if (!(Get-Process -Id $old[0].ProcessId -ErrorAction SilentlyContinue)) {break}
    Start-Sleep -Milliseconds 200
}
if (Get-Process -Id $old[0].ProcessId -ErrorAction SilentlyContinue) {throw 'Agent did not stop; no force termination performed.'}
Start-Sleep -Seconds 2
try {
    Copy-Item -LiteralPath $candidate -Destination $executable -Force
    Start-ScheduledTask -TaskName $task
    $ready=$false
    for ($i=0;$i -lt 40;$i++) {
        try {$session=Invoke-RestMethod 'http://127.0.0.1:8092/v2/session' -Headers $headers -TimeoutSec 2; if($session.protocol -eq 2 -and $session.required){$ready=$true;break}} catch {}
        Start-Sleep -Milliseconds 500
    }
    if (!$ready) {throw 'Updated mining agent not ready.'}
} catch {
    Stop-ScheduledTask -TaskName $task
    Start-Sleep -Seconds 2
    Copy-Item -LiteralPath (Join-Path $backup 'mining-agent.exe') -Destination $executable -Force
    Start-ScheduledTask -TaskName $task
    throw
}
if ($active.Count -and (Get-FileHash -LiteralPath $active[0].script_path -Algorithm SHA256).Hash -ne $scriptHash) {throw 'Selected miner script changed.'}
$now=@(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach($p in $protected){if(!($now|Where-Object {$_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate})){throw 'Unrelated executor changed.'}}
'Mining agent updated; selected BAT unchanged. Automatic Harness lifecycle test must restore mining.'
