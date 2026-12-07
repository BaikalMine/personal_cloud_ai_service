param([string]$BackupName='harness-gpu-20261010-r1', [string]$ModelAddress='')
$ErrorActionPreference = 'Stop'
$directory = 'C:/ProgramData/AI-Inference-Worker'
$executable = Join-Path $directory 'inference-worker.exe'
$configPath = Join-Path $directory 'config.json'
if ($ModelAddress -ne '') {
    if ($ModelAddress -notmatch '^127\.0\.0\.1:([0-9]{4,5})$') { throw 'Expected a private loopback model address.' }
    $port = [int]$Matches[1]
    if ($port -gt 65535 -or (Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue)) { throw 'Private model port is already occupied.' }
}
$task = 'AI Access Gateway Inference Worker'
$candidate = Join-Path (Split-Path $PSScriptRoot -Parent) 'artifacts/production-release-20261010-harness-gpu-r1/inference-worker.exe'
$sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state IN ('held','uncertain'))+(SELECT count(*) FROM gpu_executor_permits WHERE state IN ('reserved','running'))+(SELECT count(*) FROM gpu_inference_requests r JOIN gpu_work w ON w.id=r.id WHERE r.state IN ('queued','running','uncertain') AND w.state NOT IN ('released','cancelled'));"
$busy = & docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if ($LASTEXITCODE -ne 0 -or $busy -ne '0') { throw 'Text/GPU work active; worker update deferred.' }
$action = @((Get-ScheduledTask -TaskName $task).Actions)
if ($action.Count -ne 1 -or $action[0].Execute.Replace('\','/') -ne $executable.Replace('\','/')) { throw 'Unexpected worker task.' }
$old = @(Get-CimInstance Win32_Process | Where-Object {$_.Name -eq 'inference-worker.exe'})
if ($old.Count -ne 1) { throw 'Expected exactly one worker.' }
if($BackupName -notmatch '^harness-gpu-[a-z0-9-]+$'){throw 'Invalid backup name.'}
$backup = Join-Path $directory (Join-Path 'backups' $BackupName)
if (Test-Path $backup) { throw 'Backup already exists.' }
New-Item -ItemType Directory $backup | Out-Null
Copy-Item -LiteralPath $executable -Destination (Join-Path $backup 'inference-worker.exe')
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'config.json')
$protected = @(Get-CimInstance Win32_Process | Where-Object {$_.Name -in @('onezerominer.exe','python.exe','ollama.exe','mining-agent.exe')} | Select-Object ProcessId,CreationDate)
Stop-ScheduledTask -TaskName $task
for ($i=0;$i -lt 50;$i++) {
    if (!(Get-Process -Id $old[0].ProcessId -ErrorAction SilentlyContinue)) { break }
    Start-Sleep -Milliseconds 200
}
if (Get-Process -Id $old[0].ProcessId -ErrorAction SilentlyContinue) { throw 'Worker did not stop; no force termination performed.' }
try {
    if ($ModelAddress -ne '') {
        $settings = Get-Content -LiteralPath $configPath -Raw | ConvertFrom-Json
        $settings.INFERENCE_MODEL_ADDR = $ModelAddress
        $settings | ConvertTo-Json -Depth 20 | Set-Content -LiteralPath $configPath -Encoding utf8NoBOM
    }
    Copy-Item -LiteralPath $candidate -Destination $executable -Force
    Start-ScheduledTask -TaskName $task
    $ready=$false
    for ($i=0;$i -lt 40;$i++) {
        try {$state=Invoke-RestMethod 'http://192.168.1.86:8096/healthz' -TimeoutSec 2; if($state.ready -and $state.owned -and $state.ollama_admission){$ready=$true;break}} catch {}
        Start-Sleep -Milliseconds 500
    }
    if(!$ready){throw 'Updated worker not ready.'}
} catch {
    Stop-ScheduledTask -TaskName $task
    Start-Sleep -Seconds 2
    Copy-Item -LiteralPath (Join-Path $backup 'inference-worker.exe') -Destination $executable -Force
    Copy-Item -LiteralPath (Join-Path $backup 'config.json') -Destination $configPath -Force
    Start-ScheduledTask -TaskName $task
    throw
}
$now=@(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach($p in $protected){if(!($now | Where-Object {$_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate})){throw 'Unrelated process changed during update.'}}
'Protected worker diagnostic logging enabled. Other executors unchanged.'
