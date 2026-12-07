param([string]$Release='20261010-harness-gpu-r1', [string]$Baseline='20261010-harness-origin-r4')
$ErrorActionPreference='Stop'
if ($Release -notmatch '^20261010-harness-gpu-r[12]$' -or $Baseline -notmatch '^20261010-harness-(origin-r4|gpu-r1)$') {throw 'Unexpected release selection.'}
$directory='C:/ai-access-gateway'
$override=Join-Path $directory 'docker-compose.override.yml'
$backup=Join-Path $directory ('backups/'+$Release)
$sql="SELECT (SELECT count(*) FROM gpu_work WHERE state IN ('waiting','held','uncertain'))+(SELECT count(*) FROM gpu_executor_permits WHERE state IN ('reserved','running'))+(SELECT count(*) FROM quick_generation_mining_leases);"
$busy=& docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if($LASTEXITCODE -ne 0 -or $busy -ne '0'){throw 'GPU tasks/reservations active; deployment deferred.'}
$admin=& docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c "SELECT id FROM users WHERE role='admin' AND NOT disabled AND (account_expires_at IS NULL OR account_expires_at>now()) ORDER BY id;"
if($LASTEXITCODE -ne 0 -or @($admin).Count -ne 1 -or $admin -ne '1'){throw 'Shared Harness operator must be reviewed.'}
$config=Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
if($config.services.app.image -ne ('ai-gateway-ready:'+$Baseline)){throw 'Gateway baseline changed.'}
if(Test-Path $backup){throw 'Backup exists.'}
$protected=@(Get-CimInstance Win32_Process | Where-Object {$_.Name -in @('onezerominer.exe','python.exe','ollama.exe','mining-agent.exe','inference-worker.exe')} | Select-Object ProcessId,CreationDate)
$harness=& docker inspect -f '{{.Id}}' ai-gateway-harness
$envHash=(Get-FileHash -LiteralPath (Join-Path $directory '.env')).Hash
New-Item -ItemType Directory $backup | Out-Null
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
$config.services.app.image='ai-gateway-ready:'+$Release
$config.services.app.environment | Add-Member HARNESS_PAUSE_MINING 'true' -Force
$config.services.app.environment | Add-Member HARNESS_MINING_USER_ID '1' -Force
[IO.File]::WriteAllText($override,($config | ConvertTo-Json -Depth 20),[Text.UTF8Encoding]::new($false))
try {
 & docker compose --project-directory $directory -f (Join-Path $directory 'docker-compose.yml') -f $override up -d --no-deps app
 if($LASTEXITCODE -ne 0){throw 'Gateway recreation failed.'}
 $ready=$false
 for($i=0;$i -lt 50;$i++){
  try {$r=Invoke-WebRequest 'http://127.0.0.1:8090/healthz' -TimeoutSec 2; if($r.StatusCode -eq 200){$ready=$true;break}}catch{}
  Start-Sleep -Milliseconds 500
 }
 if(!$ready){throw 'Gateway failed readiness.'}
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
 & docker compose --project-directory $directory -f (Join-Path $directory 'docker-compose.yml') -f $override up -d --no-deps app
 throw
}
$now=@(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach($p in $protected){if(!($now | Where-Object {$_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate})){throw 'Unrelated process changed during Gateway deployment.'}}
if((& docker inspect -f '{{.Id}}' ai-gateway-harness) -ne $harness -or (Get-FileHash -LiteralPath (Join-Path $directory '.env')).Hash -ne $envHash){throw 'Unrelated configuration changed.'}
'Harness mining lifecycle enabled; only Gateway recreated.'
