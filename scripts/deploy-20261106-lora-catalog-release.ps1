$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:\ai-access-gateway'
$compose = Join-Path $root 'docker-compose.override.yml'
$agentDir = 'C:\ProgramData\AI-LoRA-Training-Agent'
$agent = Join-Path $agentDir 'lora-training-agent.exe'
$agentConfig = Join-Path $agentDir 'config.json'
$task = 'AI Access Gateway LoRA Training Agent'
$release = Join-Path $repo 'artifacts\production-release-20261106-lora-catalog-r1'
$candidate = Join-Path $release 'binaries\windows-amd64\lora-training-agent.exe'
$backup = Join-Path $release 'production-backup'
$newImage = 'ai-gateway-ready:20261106-lora-catalog-r1'
$oldImage = 'ai-gateway-ready:20261104-model-maintenance-r1'
function Docker([string[]]$argsList) {
  $result = & docker.exe @argsList
  if ($LASTEXITCODE -ne 0) { throw "Docker command failed: $($argsList[0])" }
  return ($result -join "`n")
}
function TrainingActivity {
  $cfg = Get-Content -Raw -LiteralPath $agentConfig | ConvertFrom-Json
  $activity = Invoke-RestMethod -Uri 'http://127.0.0.1:8095/v1/activity' -Headers @{Authorization=('Bearer '+$cfg.token)} -TimeoutSec 5
  if ($activity.protocol_version -ne 1 -or $activity.state -ne 'idle' -or $activity.active_jobs -ne 0 -or $activity.pending_submissions -ne 0 -or $activity.unconfirmed_jobs -ne 0 -or $activity.storage_cleanup_active) { throw 'Training agent is not confirmed idle.' }
}
function AssertIdle {
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state IN ('queued','preparing','caching','running','installing'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active gateway jobs.' }
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $userCheck = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$userCheck)
  $imageCheck = "import sqlite3`nprint(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute(`"SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')`").fetchone()[0])"
  if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$imageCheck)).Trim() -ne '0') { throw 'Active image jobs.' }
  TrainingActivity
}
function WaitAgent {
  for ($i=0; $i -lt 30; $i++) {
    try { TrainingActivity; return } catch { Start-Sleep -Seconds 1 }
  }
  throw 'Training agent did not become healthy and idle.'
}
function WaitGateway {
  for ($i=0; $i -lt 90; $i++) {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  }
  throw 'Gateway did not become healthy.'
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) { throw 'Agent candidate missing.' }
$cfg = Get-Content -Raw -LiteralPath $compose | ConvertFrom-Json -AsHashtable
if ($cfg.services.app.image -ne $oldImage) { throw 'Production image differs from expected baseline.' }
$manifest = Get-Content -Raw -LiteralPath (Join-Path $release 'source-manifest.json') | ConvertFrom-Json -AsHashtable
foreach ($item in $manifest.sha256.GetEnumerator()) {
  if ((Get-FileHash -LiteralPath (Join-Path (Join-Path $release 'source') $item.Key) -Algorithm SHA256).Hash.ToLowerInvariant() -ne $item.Value) { throw "Release source changed: $($item.Key)" }
}
if ((Docker @('image','inspect',$newImage,'--format','{{.Id}}')).Trim() -ne 'sha256:263912b7fae9ffec61745e7e5d4f8875614e03d0f38e30c6716fe2fe749d316c') { throw 'Candidate image changed.' }
if ((Get-FileHash -LiteralPath $candidate -Algorithm SHA256).Hash -ne 'EE79CA950CB05A6DEDC53C119E3C368F3C509BE4181D94F571E81E1EE30A90E1') { throw 'Candidate agent changed.' }
$agentAction = (Get-ScheduledTask -TaskName $task).Actions | Select-Object -First 1
if ($agentAction.Execute -ine $agent) { throw 'Unexpected training agent task path.' }
AssertIdle
$null = New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $compose -Destination (Join-Path $backup 'docker-compose.override.yml')
Copy-Item -LiteralPath $agent -Destination (Join-Path $backup 'lora-training-agent.exe')
if ((Get-FileHash -LiteralPath $agent -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath (Join-Path $backup 'lora-training-agent.exe') -Algorithm SHA256).Hash) { throw 'Agent backup verification failed.' }
$gatewayStopped = $false
$agentStopped = $false
$composeChanged = $false
try {
  AssertIdle
  if ((Get-FileHash -LiteralPath $compose -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Algorithm SHA256).Hash) { throw 'Gateway configuration changed after backup.' }
  $null = Docker @('compose','--project-directory',$root,'stop','app')
  $gatewayStopped = $true
  TrainingActivity
  Stop-ScheduledTask -TaskName $task
  $agentStopped = $true
  for ($i=0; $i -lt 30 -and (Get-Process -Name 'lora-training-agent' -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Seconds 1 }
  if (Get-Process -Name 'lora-training-agent' -ErrorAction SilentlyContinue) { throw 'Training agent did not stop.' }
  Copy-Item -LiteralPath $candidate -Destination $agent -Force
  if ((Get-FileHash -LiteralPath $candidate -Algorithm SHA256).Hash -ne (Get-FileHash -LiteralPath $agent -Algorithm SHA256).Hash) { throw 'Agent binary verification failed.' }
  Start-ScheduledTask -TaskName $task
  $agentStopped = $false
  WaitAgent
  $cfg.services.app.image = $newImage
  [IO.File]::WriteAllText($compose, ($cfg | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  $composeChanged = $true
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
  $gatewayStopped = $false
  WaitGateway
  Write-Host 'Gateway and training agent updated; other services were not restarted.'
} catch {
  $failure = $_
  Write-Warning 'Deployment failed; attempting to restore the previous agent and gateway configuration.'
  try {
    if (-not $agentStopped) { Stop-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue }
    for ($i=0; $i -lt 30 -and (Get-Process -Name 'lora-training-agent' -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Seconds 1 }
    if (Get-Process -Name 'lora-training-agent' -ErrorAction SilentlyContinue) { throw 'Cannot restore a running agent.' }
    Copy-Item -LiteralPath (Join-Path $backup 'lora-training-agent.exe') -Destination $agent -Force
    Start-ScheduledTask -TaskName $task
    WaitAgent
    if ($composeChanged) { Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $compose -Force }
    if ($gatewayStopped -or $composeChanged) { $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app'); WaitGateway }
  } catch { Write-Warning "Automatic recovery requires attention: $($_.Exception.Message)" }
  throw $failure
}
