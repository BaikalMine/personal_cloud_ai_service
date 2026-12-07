$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway/backups/pre-nvidia-driver-20261105-105932'
$intent=Join-Path $root 'miner-resume.json'
$done=Join-Path $root 'miner-resume.completed'
$control=Join-Path $PSScriptRoot 'driver-miner-control.ps1'
if(!(Test-Path -LiteralPath $intent -PathType Leaf) -or (Test-Path -LiteralPath $done)){exit 0}
$deadline=[DateTime]::UtcNow.AddMinutes(15)
$application='codex_driver_resume_'+$PID
function SQL([string]$query) {
  $result=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $query 2>$null
  if($LASTEXITCODE -ne 0){throw 'database unavailable'}
  return ($result -join "`n").Trim()
}
while([DateTime]::UtcNow -lt $deadline){
  $guard=$null
  try {
    $status=(& docker.exe inspect --format '{{.State.Health.Status}}' ai-access-gateway 2>$null)
    if($LASTEXITCODE -ne 0 -or $status -ne 'healthy'){throw 'gateway not ready'}
    $worker=Invoke-RestMethod -Uri 'http://127.0.0.1:8096/healthz' -TimeoutSec 4
    if(!$worker.ready -or !$worker.owned -or !$worker.ollama_admission){throw 'worker not ready'}
    $queue=Invoke-RestMethod -Uri 'http://127.0.0.1:8188/queue' -TimeoutSec 4
    if($null -eq $queue.queue_running -or $null -eq $queue.queue_pending -or @($queue.queue_running).Count -or @($queue.queue_pending).Count){throw 'comfy queue not idle'}
    $gpu=& nvidia-smi --query-gpu=utilization.gpu,memory.used --format=csv,noheader,nounits
    if($LASTEXITCODE -ne 0 -or @($gpu).Count -ne 1){throw 'GPU observation unavailable'}
    $parts=$gpu -split ','
    if($parts.Count -ne 2 -or [int]$parts[0].Trim() -ge 5 -or [int]$parts[1].Trim() -ge 4096){throw 'GPU not idle'}
    $guard=Start-Job -ArgumentList $application -ScriptBlock {
      param($name)
      & docker.exe exec -e "PGAPPNAME=$name" ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c "SELECT pg_advisory_lock(hashtextextended('gateway_gpu_admission_and_mining_resume',0)); SELECT pg_sleep(60);" 2>$null | Out-Null
    }
    $locked=$false
    for($i=0;$i -lt 20;$i++){
      Start-Sleep -Milliseconds 250
      $held=SQL "SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid WHERE a.application_name='$application' AND l.locktype='advisory' AND l.granted;"
      if($held -eq '1'){$locked=$true;break}
    }
    if(!$locked){throw 'GPU admission guard unavailable'}
    & pwsh.exe -NoProfile -NonInteractive -File $control -Action start | Out-Null
    if($LASTEXITCODE -ne 0){throw 'miner start not confirmed'}
    [IO.File]::WriteAllText($done,[DateTime]::UtcNow.ToString('o'),[Text.UTF8Encoding]::new($false))
    exit 0
  } catch {
    Start-Sleep -Seconds 5
  } finally {
    if($guard){
      try{$null=SQL "SELECT pg_cancel_backend(pid) FROM pg_stat_activity WHERE application_name='$application' AND pid<>pg_backend_pid();"}catch{}
      Stop-Job -Job $guard -ErrorAction SilentlyContinue
      Remove-Job -Job $guard -Force -ErrorAction SilentlyContinue
    }
  }
}
exit 1
