[CmdletBinding()]
param([Parameter(Mandatory)][string]$Candidate, [Parameter(Mandatory)][string]$SHA256,
      [ValidatePattern('^[a-zA-Z0-9._-]+$')][string]$ExpectedVersion='20261110-comfy-runtime-r2')
$ErrorActionPreference='Stop'
$root='C:/ProgramData/AI-Update-Agent'
$task='AI Access Gateway Update Agent'
$target=Join-Path $root 'update-agent.exe'
$config=Join-Path $root 'config.json'
$settings=Get-Content -Raw -LiteralPath $config|ConvertFrom-Json
$headers=@{Authorization='Bearer '+$settings.token}
function Runtime { Invoke-RestMethod 'http://127.0.0.1:8093/v1/comfy-runtime' -Headers $headers -TimeoutSec 10 }
function AssertIdle {
  $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state IN ('queued','preparing','caching','running','installing'));"
  $count=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -v ON_ERROR_STOP=1 -c $sql
  if($LASTEXITCODE -ne 0 -or "$count".Trim() -ne '0'){throw 'Active work; deployment deferred'}
  $q=Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 10
  if(!$q.PSObject.Properties['queue_running'] -or !$q.PSObject.Properties['queue_pending'] -or @($q.queue_running).Count -or @($q.queue_pending).Count){throw 'ComfyUI not confirmed idle'}
}
if($SHA256 -notmatch '^[a-fA-F0-9]{64}$' -or (Get-FileHash -LiteralPath $Candidate).Hash -ine $SHA256){throw 'Candidate hash mismatch'}
$version=& $Candidate -version-json|ConvertFrom-Json
if($LASTEXITCODE -ne 0 -or $version.component -ne 'update-agent' -or $version.build.version -ne $ExpectedVersion){throw 'Unexpected candidate build'}
$actions=@((Get-ScheduledTask -TaskName $task).Actions)
if($actions.Count -ne 1 -or [IO.Path]::GetFullPath($actions[0].Execute) -ine [IO.Path]::GetFullPath($target)){throw 'Unexpected scheduled task'}
AssertIdle
$before=Runtime
if(!$before.ready -or !$before.running){throw 'Restore ComfyUI before replacing the control agent'}
$configHash=(Get-FileHash -LiteralPath $config).Hash
$backup=Join-Path $root ('backups/comfy-runtime-'+[DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$null=New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $target -Destination (Join-Path $backup 'update-agent.exe')
$oldHash=(Get-FileHash -LiteralPath $target).Hash
$stopped=$false
$changed=$false
try {
  Stop-ScheduledTask -TaskName $task
  $stopped=$true
  $end=[DateTime]::UtcNow.AddSeconds(15)
  do {
    $listening=Get-NetTCPConnection -LocalPort 8093 -State Listen -ErrorAction SilentlyContinue
    if(!$listening){break}
    Start-Sleep -Milliseconds 250
  }while([DateTime]::UtcNow -lt $end)
  if($listening){throw 'Agent did not stop; no forced termination attempted'}
  if((Get-FileHash -LiteralPath $config).Hash -ne $configHash){throw 'Configuration changed; refusing deployment'}
  Copy-Item -LiteralPath $Candidate -Destination $target -Force
  $changed=$true
  if((Get-FileHash -LiteralPath $target).Hash -ine $SHA256){throw 'Installed hash mismatch'}
  Start-ScheduledTask -TaskName $task
  $ready=$false
  for($i=0;$i -lt 40;$i++){
    try {
      $b=Invoke-RestMethod 'http://127.0.0.1:8093/v1/build' -Headers $headers -TimeoutSec 2
      if($b.build.version -eq $version.build.version){$ready=$true;break}
    }catch{}
    Start-Sleep -Milliseconds 500
  }
  if(!$ready){throw 'Candidate agent did not become ready'}
  $after=Runtime
  if(!$after.ready -or $after.pid -ne $before.pid -or $after.version -ne $before.version){throw 'ComfyUI identity changed during agent deployment'}
  if((Get-FileHash -LiteralPath $config).Hash -ne $configHash){throw 'Configuration changed'}
  [pscustomobject]@{deployed=$true;version=$b.build.version;sha256=$SHA256;old_sha256=$oldHash;comfy_pid=$after.pid;backup=$backup}|ConvertTo-Json
}catch{
  $failure=$_
  if($changed){
    Stop-ScheduledTask -TaskName $task
    Start-Sleep -Seconds 2
    Copy-Item -LiteralPath (Join-Path $backup 'update-agent.exe') -Destination $target -Force
  }
  if($stopped){Start-ScheduledTask -TaskName $task}
  throw $failure
}
