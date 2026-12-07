param([Parameter(Mandatory=$true)][string]$CandidateHash)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$directory = 'C:/ProgramData/AI-Inference-Worker'
$executable = Join-Path $directory 'inference-worker.exe'
$candidate = Join-Path $repo 'artifacts/production-release-20261109-harness-gpu-queue-r1/inference-worker.exe'
$task = 'AI Access Gateway Inference Worker'
$backup = Join-Path $directory ('backups/harness-gpu-queue-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
function Docker([string[]]$argsList) {
  $result = & docker.exe @argsList
  if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($argsList[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $null = Docker @('exec', 'ai-gateway-harness', 'node', '--input-type=module', '-e', (Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec', 'ai-gateway-harness-users', 'node', '-e', $check)
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec', 'ai-gateway-postgres', 'psql', '-U', 'ai_gateway', '-d', 'ai_gateway', '-At', '-c', $sql)).Trim() -ne '0') { throw 'GPU work active; update deferred.' }
}
function WaitReady {
  for ($i = 0; $i -lt 90; $i++) {
    try {
      $state = Invoke-RestMethod 'http://192.168.1.86:8096/healthz' -TimeoutSec 2
      if ($state.ready -and $state.owned -and $state.ollama_admission) { return }
    } catch {}
    Start-Sleep -Seconds 1
  }
  throw 'Worker readiness failed.'
}
function WaitStopped {
  for ($i = 0; $i -lt 60; $i++) {
    if (@(Get-CimInstance Win32_Process -Filter "Name='inference-worker.exe'").Count -eq 0) { return }
    Start-Sleep -Milliseconds 500
  }
  throw 'Worker did not stop; no force termination performed.'
}
if ($CandidateHash -notmatch '^[a-fA-F0-9]{64}$' -or (Get-FileHash -LiteralPath $candidate).Hash -ne $CandidateHash) { throw 'Candidate hash mismatch.' }
if ((Get-FileHash -LiteralPath $executable).Hash -ne '6C12FB1D0459EB0D0A60B8A7445922731CDD071C94D28810B281FEC3FA1DE449') { throw 'Unexpected native baseline.' }
$actions = @((Get-ScheduledTask -TaskName $task).Actions)
if ($actions.Count -ne 1 -or $actions[0].Execute.Replace('\','/') -ne $executable.Replace('\','/')) { throw 'Unexpected worker task.' }
if (@(Get-CimInstance Win32_Process -Filter "Name='inference-worker.exe'").Count -ne 1) { throw 'Expected one worker.' }
AssertIdle
$protected = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|lolMiner|mining-agent' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI[\\/]main\.py') } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $directory)
Copy-Item -LiteralPath $executable -Destination (Join-Path $backup 'inference-worker.exe')
AssertIdle
$stopped = $false
try {
  Stop-ScheduledTask -TaskName $task
  $stopped = $true
  WaitStopped
  Copy-Item -LiteralPath $candidate -Destination $executable -Force
  Start-ScheduledTask -TaskName $task
  WaitReady
} catch {
  $failure = $_
  if ($stopped) {
    try {
      Stop-ScheduledTask -TaskName $task
      WaitStopped
      Copy-Item -LiteralPath (Join-Path $backup 'inference-worker.exe') -Destination $executable -Force
      Start-ScheduledTask -TaskName $task
      WaitReady
    } catch { Write-Warning "Rollback requires attention: $_" }
  }
  throw $failure
}
foreach ($process in $protected) {
  $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($process.ProcessId)"
  if (!$current -or $current.Name -ne $process.Name -or $current.CreationDate -ne $process.CreationDate) { throw 'Protected process changed.' }
}
"Native GPU queue updated. Binary backup: $backup"
