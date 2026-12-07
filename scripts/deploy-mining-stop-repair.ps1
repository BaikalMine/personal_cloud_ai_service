$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$directory = 'C:/ProgramData/AI-Mining-Agent'
$executable = Join-Path $directory 'mining-agent.exe'
$candidate = Join-Path $repo 'artifacts/production-release-20261012-mining-stop-r1/mining-agent.exe'
$backup = Join-Path $directory 'backups/mining-stop-20261012-r2'
$taskName = 'AI Access Gateway Mining Agent'
function SQL([string]$statement) {
  $result = & docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $statement
  if ($LASTEXITCODE -ne 0) { throw 'Database diagnostic failed.' }
  return $result
}
# The caller holds the existing admission guard in a separate connection.
$locked = SQL "SELECT pg_try_advisory_lock(hashtextextended('gateway_gpu_admission_and_mining_resume',0));"
if ($locked -ne 'f') { throw 'An external admission guard must be held during this repair.' }
if ((SQL "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('waiting','released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);") -ne '0') { throw 'An executor is active; repair deferred.' }
if ((Get-FileHash $executable).Hash -ne '5F3BD6A9EF2582CA141C63BB9285E38C4CF71850E4B503653E502F28962B2DBB' -or
    (Get-FileHash $candidate).Hash -ne '4AA39FDCA21A46E24A0D2368ED73C85944D90EE0DA25FB86D8835DE44F443DEF') { throw 'Agent baseline or candidate changed.' }
$settings = Get-Content (Join-Path $directory 'config.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$headers = @{Authorization='Bearer '+$settings.token}
function Agent([string]$route, [byte[]]$body=$null) {
  $parameters=@{Uri="http://127.0.0.1:8092/$route";Headers=$headers;TimeoutSec=25;UseBasicParsing=$true}
  if ($null -ne $body) { $parameters.Method='Post'; $parameters.ContentType='application/json; charset=utf-8'; $parameters.Body=$body }
  $response=Invoke-WebRequest @parameters
  return ([Text.Encoding]::UTF8.GetString($response.RawContentStream.ToArray()) | ConvertFrom-Json)
}
$inventory = Agent 'v1/inventory'
$active = @($inventory.states | Where-Object running)
$expectedScript = Join-Path $inventory.catalog.root 'onezerominer-win64-1.8.0/quantus.bat'
if ($active.Count -ne 1 -or !$active[0].available -or $active[0].process_name -ne 'onezerominer.exe' -or
    $active[0].script_path.Replace('/','\') -ne $expectedScript.Replace('/','\')) { throw 'Expected selected miner identity is not confirmed.' }
$profile = @{script_path=$active[0].script_path;process_name=$active[0].process_name}
$scriptHash = (Get-FileHash -LiteralPath $active[0].script_path).Hash
$configHash = (Get-FileHash (Join-Path $directory 'config.json')).Hash
$old = @(Get-CimInstance Win32_Process | Where-Object Name -eq 'mining-agent.exe')
if ($old.Count -ne 1) { throw 'Expected one agent.' }
$action = @((Get-ScheduledTask -TaskName $taskName).Actions)
if ($action.Count -ne 1 -or $action[0].Execute.Replace('\','/') -ne $executable.Replace('\','/')) { throw 'Unexpected mining agent task.' }
$protected = @(Get-CimInstance Win32_Process | Where-Object {$_.Name -in @('python.exe','ollama.exe','inference-worker.exe')} | Select-Object ProcessId,CreationDate)
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
$backupAcl = Get-Acl -LiteralPath $backup
$backupAcl.SetSecurityDescriptorSddlForm((Get-Acl -LiteralPath $directory).Sddl, [Security.AccessControl.AccessControlSections]::Access)
Set-Acl -LiteralPath $backup -AclObject $backupAcl
Copy-Item -LiteralPath $executable -Destination (Join-Path $backup 'mining-agent.exe')
function StopAgent {
  Stop-ScheduledTask -TaskName $taskName
  for ($i=0;$i -lt 60;$i++) {
    if (!(Get-CimInstance Win32_Process | Where-Object Name -eq 'mining-agent.exe')) { return }
    Start-Sleep -Milliseconds 250
  }
  throw 'Agent task did not stop; no forced termination performed.'
}
function WaitAgent {
  for ($i=0;$i -lt 40;$i++) {
    try {
      $value=Agent 'v2/session'
      if ($value.protocol -eq 2 -and $value.required) { return }
    } catch {}
    Start-Sleep -Milliseconds 500
  }
  throw 'Mining agent did not become ready.'
}
function Command([string]$action) {
  $session = Agent 'v2/session'
  $revision = [long](SQL "SELECT nextval('mining_command_revision_seq');")
  $body = @{session=$session.session;revision=$revision;action=$action;miner=$profile} | ConvertTo-Json -Depth 5 -Compress
  $result = Agent 'v2/command' ([Text.Encoding]::UTF8.GetBytes($body))
  if (!$result.state.available -or ($action -eq 'stop' -and $result.state.running) -or ($action -eq 'start' -and !$result.state.running)) { throw 'Miner command not confirmed.' }
  [pscustomobject]@{action=$action;running=$result.state.running;pidCount=@($result.state.pids | Where-Object {$_}).Count} | ConvertTo-Json -Compress
}
$changed=$false
try {
  StopAgent
  $remaining=@(Get-CimInstance Win32_Process | Where-Object {$_.ProcessId -in $active[0].pids})
  if ($remaining.Count) { throw 'Old owned miner tree is still present; update aborted.' }
  Copy-Item -LiteralPath $candidate -Destination $executable -Force
  $changed=$true
  Start-ScheduledTask -TaskName $taskName
  WaitAgent
  Command 'start'
  Start-Sleep -Seconds 3
  Command 'stop'
  Command 'start'
} catch {
  $failure=$_
  if ($changed) { StopAgent; Copy-Item -LiteralPath (Join-Path $backup 'mining-agent.exe') -Destination $executable -Force }
  Start-ScheduledTask -TaskName $taskName
  WaitAgent
  throw $failure
}
if ((Get-FileHash -LiteralPath $active[0].script_path).Hash -ne $scriptHash -or
    (Get-FileHash (Join-Path $directory 'config.json')).Hash -ne $configHash) { throw 'Selected BAT or agent configuration changed.' }
$now=@(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach($process in $protected) {
  if (!($now | Where-Object {$_.ProcessId -eq $process.ProcessId -and $_.CreationDate -eq $process.CreationDate})) { throw 'Unrelated executor changed.' }
}
'Mining agent repaired; selected miner start/stop/start confirmed; release the admission guard to resume the queued generation.'
