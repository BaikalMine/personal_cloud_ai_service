[CmdletBinding()]
param([Parameter(Mandatory)][string]$Gateway,[Parameter(Mandatory)][string]$Ultra,
      [Parameter(Mandatory)][string]$OldVolume,[Parameter(Mandatory)][string]$NewVolume,
      [switch]$Execute)
$ErrorActionPreference='Stop'
$base='C:/ai-access-gateway'
$file=Join-Path $base 'docker-compose.override.yml'
$old=@{app='sha256:a3ddb0281c5116715af356b85d4092bf2ab34dc7ecd2b06bf75342c14727b268'; harness='sha256:d08564e5440e88e880757f2f81ba8a5658b2df6d43262c8ec1c735a6ca8a44ec'; 'krea-ultra'='sha256:559e11461c3ebb7054bd666d04201a7fa99f9c4308593069cf8f34b027f7bbda'}
$containers=@{app='ai-access-gateway';harness='ai-gateway-harness';'krea-ultra'='ai-gateway-harness-ultra'}
$new=@{app=$Gateway;harness='sha256:87180b8d976016213ad0263d33779d977f615dd22357789177bf7f503822836c';'krea-ultra'=$Ultra}
function D([string[]]$argv) {
  $r=& docker.exe @argv
  if ($LASTEXITCODE) {throw "Docker $($argv[0]) failed"}
  return ($r -join "`n").Trim()
}
function CheckIdle {
  $idle=Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot '../integrations/harness/tools/idle-check.mjs')
  $null=D @('exec','ai-gateway-harness','node','--input-type=module','-e',$idle)
  $tenant='fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok||(await r.json()).running!==0)process.exit(1)}).catch(()=>process.exit(1))'
  $null=D @('exec','ai-gateway-harness-users','node','-e',$tenant)
  $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));"
  if ((D @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)) -ne '0') {throw 'Gateway tasks active'}
  $count='import sqlite3;print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
  if ((D @('exec','ai-gateway-harness-ultra','python3','-c',$count)) -ne '0') {throw 'Ultra tasks active'}
  $queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
  if ($null -eq $queue.queue_running -or $null -eq $queue.queue_pending -or $queue.queue_running.Count -or $queue.queue_pending.Count) {throw 'ComfyUI queue not confirmed idle'}
}
$raw=[IO.File]::ReadAllText($file)
$cfg=$raw | ConvertFrom-Json -AsHashtable
$after=$raw
foreach ($n in $old.Keys) {
  if ($cfg.services[$n].image -cne $old[$n] -or (D @('inspect','--format','{{.Image}}',$containers[$n])) -cne $old[$n]) {throw "Live baseline changed: $n"}
  if ($new[$n] -notmatch '^sha256:[0-9a-f]{64}$' -or (D @('image','inspect','--format','{{.Id}}',$new[$n])) -cne $new[$n]) {throw "Candidate missing: $n"}
  if ([regex]::Matches($raw,$old[$n]).Count -ne 1) {throw "Ambiguous image: $n"}
  $after=$after.Replace($old[$n],$new[$n])
}
if ($NewVolume -eq $OldVolume -or $NewVolume -notmatch '^[A-Za-z0-9_.-]+$' -or $OldVolume -notmatch '^[A-Za-z0-9_.-]+$') {throw 'Invalid volume pair'}
$mount=(D @('inspect','--format','{{json .Mounts}}','ai-gateway-harness')|ConvertFrom-Json) | Where-Object Destination -eq '/workspace/services/krea-ultra'
if ($mount.Type -ne 'volume' -or $mount.Name -cne $OldVolume -or [regex]::Matches($raw,[regex]::Escape('"'+$OldVolume+'"')).Count -ne 1) {throw 'Editable source changed'}
$null=D @('volume','inspect','--format','{{.Name}}',$NewVolume)
if ((D @('ps','--filter',"volume=$NewVolume",'-q'))) {throw 'New volume already in use'}
$after=$after.Replace('"'+$OldVolume+'"','"'+$NewVolume+'"')
$cfgNew=$after | ConvertFrom-Json -AsHashtable
$alias=($cfg.services.harness.volumes | Where-Object { $_ -like '*:/workspace/services/krea-ultra' }).Split(':')[0]
if ($cfg.volumes[$alias].name -ne $OldVolume -or $cfgNew.volumes[$alias].name -ne $NewVolume -or !$cfgNew.volumes[$alias].external) {throw 'Unexpected volume alias'}
$other=@('ai-gateway-postgres','ai-gateway-harness-users','ai-gateway-harness-retention','ai-gateway-harness-egress','comfyui-nginx')
function Others {D (@('inspect','--format','{{.Id}} {{.State.StartedAt}}')+$other)}
$otherBefore=Others
CheckIdle
if (!$Execute){'Preflight passed. Production unchanged.';return}
$sourceCheck=Join-Path $PSScriptRoot '../integrations/harness-ultra/artifacts/native-relay-candidate-559e1146/verify-editable-source.ps1'
& $sourceCheck
if (!$?) { throw 'Editable source verification failed' }
$backup=Join-Path $base ('backups/native-relay-'+[datetime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff')+'.yml')
$tmp=Join-Path $base ('override-native-relay-'+[guid]::NewGuid()+'.tmp')
[IO.File]::Copy($file,$tmp)
Set-Acl -LiteralPath $tmp -AclObject (Get-Acl -LiteralPath $file)
[IO.File]::WriteAllText($tmp,$after,[Text.UTF8Encoding]::new($false))
if ([IO.File]::ReadAllText($file) -cne $raw) {throw 'Concurrent compose edit'}
[IO.File]::Replace($tmp,$file,$backup)
$compose=@('compose','--project-directory',$base)
$up=@('up','-d','--no-deps','--pull','never','--wait','--wait-timeout','150','app','krea-ultra','harness')
try {
  $null=D ($compose+@('config','-q'))
  CheckIdle
  $null=D ($compose+$up)
  foreach ($n in $new.Keys) {
    if ((D @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$containers[$n])) -cne "$($new[$n]) healthy") {throw "Container unhealthy: $n"}
  }
  if ((Others) -cne $otherBefore) {throw 'Another container changed'}
  "All three candidates healthy. Original compose: $backup"
} catch {
  if ([IO.File]::ReadAllText($file) -cne $after) {throw 'Concurrent operator edit; refusing to overwrite compose on rollback'}
  Copy-Item -LiteralPath $backup -Destination $file -Force
  $null=D ($compose+$up)
  throw
}
