param([string]$Release='20261010-service-repair-r1', [string]$Baseline='20261010-harness-gpu-r2')
$ErrorActionPreference='Stop'
if ($Release -ne '20261010-service-repair-r1' -or $Baseline -ne '20261010-harness-gpu-r2') {throw 'Unexpected release selection.'}
$directory='C:/ai-access-gateway'
$override=Join-Path $directory 'docker-compose.override.yml'
$backup=Join-Path $directory ('backups/'+$Release)
$sql="SELECT (SELECT count(*) FROM gpu_work WHERE state IN ('waiting','held','uncertain'))+(SELECT count(*) FROM gpu_executor_permits WHERE state IN ('reserved','running'))+(SELECT count(*) FROM quick_generation_mining_leases);"
$busy=& docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if($LASTEXITCODE -ne 0 -or $busy -ne '0'){throw 'GPU tasks/reservations active; deployment deferred.'}
$config=Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
if($config.services.app.image -ne ('ai-gateway-ready:'+$Baseline)){throw 'Gateway baseline changed.'}
if($config.services.app.environment.HARNESS_INGRESS_HOST -ne '192.168.1.86'){throw 'Ingress host changed; inspect before deployment.'}
$inspection=& docker inspect ai-access-gateway
if($LASTEXITCODE -ne 0){throw 'Gateway inspection failed.'}
$networks=($inspection | ConvertFrom-Json)[0].NetworkSettings.Networks
$peers=@()
foreach($name in @('ai-access-backend','ai-access-gateway_default')){
 $network=$networks.PSObject.Properties[$name]
 if($null -eq $network){continue}
 $address=[Net.IPAddress]::None
 if(![Net.IPAddress]::TryParse($network.Value.Gateway,[ref]$address) -or $address.AddressFamily -ne [Net.Sockets.AddressFamily]::InterNetwork -or $address.Equals([Net.IPAddress]::Any)){throw 'Invalid Docker ingress gateway.'}
 $peers+=($address.ToString()+'/32')
}
if($peers.Count -eq 0){throw 'No known host-facing Docker networks found.'}
if(Test-Path -LiteralPath $backup){throw 'Backup exists.'}
$protected=@(Get-CimInstance Win32_Process | Where-Object {$_.Name -in @('onezerominer.exe','python.exe','ollama.exe','mining-agent.exe','inference-worker.exe')} | Select-Object ProcessId,CreationDate)
$harness=& docker inspect -f '{{.Id}}' ai-gateway-harness
$envHash=(Get-FileHash -LiteralPath (Join-Path $directory '.env')).Hash
New-Item -ItemType Directory -Path $backup | Out-Null
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
$config.services.app.image='ai-gateway-ready:'+$Release
$config.services.app.environment | Add-Member HARNESS_INGRESS_PEERS (($peers | Sort-Object -Unique) -join ',') -Force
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
'Service repair deployed; only Gateway recreated; exact Docker ingress peers refreshed.'
