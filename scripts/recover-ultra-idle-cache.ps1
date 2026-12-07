param([string]$JobID='d0659eae-adbe-4d23-9ae4-b0d7cfe4c56b')
$ErrorActionPreference='Stop'
if($JobID -notmatch '^[a-f0-9-]{36}$'){throw 'Invalid job ID.'}
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
function Docker([string[]]$arguments){$result=& docker.exe @arguments;if($LASTEXITCODE -ne 0){throw 'Docker check failed.'};return $result}
$history=Invoke-RestMethod -Uri "http://127.0.0.1:8188/history/$JobID" -TimeoutSec 15
$queue=Invoke-RestMethod -Uri 'http://127.0.0.1:8188/queue' -TimeoutSec 15
$stats=Invoke-RestMethod -Uri 'http://127.0.0.1:8188/system_stats' -TimeoutSec 15
if($history.$JobID.status.status_str -ne 'success' -or !$history.$JobID.status.completed -or $queue.queue_running.Count -ne 0 -or $queue.queue_pending.Count -ne 0){throw 'Executor is not successfully idle; no change.'}
foreach($device in $stats.devices){if($device.type -ne 'cuda' -or $device.torch_vram_total -gt 512MB -or $device.vram_free -lt $device.vram_total*0.75){throw 'Memory observation exceeds the bounded idle profile.'}}
$sql="SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled') AND NOT (kind='harness_ultra' AND job_key='$JobID');"
if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'Another GPU owner is present.'}
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne 'ai-gateway-ready:20261016-harness-loras-r2'){throw 'Production baseline changed.'}
$backup=Join-Path $root ('backups/ultra-cache512-'+[DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$envHash=(Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$harnessID=(Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim()
$ultraID=(Docker @('inspect','--format','{{.Id}}','ai-gateway-harness-ultra')).Trim()
$settings.services.app.environment.HARNESS_ULTRA_IDLE_CACHE_MIB='512'
try{
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 $healthy=$false
 for($i=0;$i -lt 45;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy'){$healthy=$true;break};Start-Sleep -Seconds 2}
 if(!$healthy){throw 'Gateway did not become healthy.'}
 if((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash -or (Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim() -ne $harnessID -or (Docker @('inspect','--format','{{.Id}}','ai-gateway-harness-ultra')).Trim() -ne $ultraID){throw 'Unrelated service identity changed.'}
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 throw
}
'Bounded idle cache profile set to 512 MiB. Existing Harness and ComfyUI were not restarted; no job was resubmitted.'
