[CmdletBinding()]
param([switch]$Execute,[Parameter(Mandatory)][string]$Receipt)
$ErrorActionPreference='Stop'
$base='C:/ai-access-gateway'; $file=Join-Path $base 'docker-compose.override.yml'
$old=@{harness='sha256:fa28dcb65900a047c758dd0f90edc32bcdfd6af87911ec8e7a774d0c6e0e142c';'harness-users'='sha256:391ddf439fb6a6a66f6fedc9dde653af1d53d61d4db548a9b417a7c8c58ed24a'}
$tested=Get-Content -Raw -LiteralPath $Receipt | ConvertFrom-Json -AsHashtable
foreach($name in 'migration','memory','mnemon','runtime','ui','tenant_isolation','rollback') {if ($tested.checks[$name] -isnot [bool] -or !$tested.checks[$name]){throw "Missing verified test: $name"}}
function D([string[]]$argsList){$result=& docker.exe @argsList; if($LASTEXITCODE){throw "Docker failed: $($argsList[0])"}; return ($result -join "`n").Trim()}
function Idle {
  $admin=Get-Content -Raw (Join-Path $PSScriptRoot '../integrations/harness/tools/idle-check.mjs')
  $null=D @('exec','ai-gateway-harness','node','--input-type=module','-e',$admin)
  $users='fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok||(await r.json()).running!==0)process.exit(1)}).catch(()=>process.exit(1))'
  $null=D @('exec','ai-gateway-harness-users','node','-e',$users)
  $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));"
  if((D @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)) -ne '0'){throw 'GPU jobs active; deployment deferred.'}
  $check='import sqlite3;print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
  if((D @('exec','ai-gateway-harness-ultra','python3','-c',$check)) -ne '0'){throw 'Image jobs active.'}
}
function Ready {
  foreach($n in $old.Keys){$until=[datetime]::UtcNow.AddMinutes(3);do{if((D @('inspect','--format','{{.State.Health.Status}}',"ai-gateway-$n")) -eq 'healthy'){break};if([datetime]::UtcNow -gt $until){throw "Unhealthy: $n"};Start-Sleep 2}while($true)}
}
function MountInventory($name){return ((D @('inspect','--format','{{json .Mounts}}',$name)|ConvertFrom-Json|Sort-Object Destination|Select-Object Name,Type,Destination,RW|ConvertTo-Json -Compress))}
$config=Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
$configHash=(Get-FileHash $file).Hash
$mounts=@{}; $volumes=@{}; $compose=@('compose','--project-directory',$base)
foreach($n in $old.Keys){
  if($config.services[$n].image -ne $old[$n] -or (D @('inspect','--format','{{.Image}}',"ai-gateway-$n")) -ne $old[$n]){throw "Baseline changed: $n"}
  $new=$tested.images[$n];if($new -notmatch '^sha256:[0-9a-f]{64}$' -or (D @('image','inspect','--format','{{.Id}}',$new)) -ne $new){throw 'Invalid candidate'}
  $mounts[$n]=MountInventory "ai-gateway-$n"
  foreach($m in ($mounts[$n]|ConvertFrom-Json)){if($m.Type -ne 'volume' -or $m.Name -notmatch '^ai-access-gateway_harness[-a-z0-9]+$'){throw 'Unrecognized mount'};$volumes[$m.Name]=$true}
}
if($volumes.Count -ne 5){throw 'Unexpected volume inventory'}
foreach($v in $volumes.Keys){foreach($c in ((D @('ps','--filter',"volume=$v",'--format','{{.Names}}')) -split "`n")){if($c -notin 'ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-retention'){throw 'Unexpected volume consumer'}}}
$protected=D @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')
if((D @('inspect','--format','{{.State.Status}}','ai-gateway-harness-retention')) -ne 'running'){throw 'Retention is not running'}
Idle
if(!$Execute){'Preflight passed. Production unchanged.';return}
$stamp=[datetime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff');$backup=Join-Path $base "backups/harness-rc4-$stamp"
$null=New-Item -ItemType Directory $backup;Set-Acl $backup (Get-Acl $base)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'original.yml');Copy-Item -LiteralPath $Receipt -Destination (Join-Path $backup 'tests.json')
$snap=@{};$stopped=$false;$paused=$false;$changed=$false
try {
  Idle
  $stopped=$true;$null=D ($compose+@('stop','-t','60','harness','harness-users'))
  $null=D @('pause','ai-gateway-harness-retention');$paused=$true
  foreach($v in $volumes.Keys){
    $s="$v-pre-rc4-$stamp";$null=D @('volume','create','--label','ai-gateway.backup=harness-rc4',$s)
    $null=D @('run','--rm','--network','none','--user','0','--mount',"type=volume,src=$v,dst=/original,readonly",'--mount',"type=volume,src=$s,dst=/snapshot",'--entrypoint','sh',$old.harness,'-ec','test -z "$(ls -A /snapshot)" && cp -a /original/. /snapshot/ 2>/dev/null')
    $verify=Get-Content -Raw (Join-Path $PSScriptRoot 'verify-harness-volume-copy.mjs')
    $null=D @('run','--rm','--network','none','--user','0','--mount',"type=volume,src=$v,dst=/original,readonly",'--mount',"type=volume,src=$s,dst=/snapshot,readonly",'--entrypoint','node',$old.harness,'--input-type=module','-e',$verify)
    $snap[$v]=$s;[IO.File]::WriteAllText((Join-Path $backup 'verified-volumes.json'),($snap|ConvertTo-Json))
  }
  if((Get-FileHash $file).Hash -ne $configHash){throw 'Compose config changed during backup'}
  foreach($n in $old.Keys){$config.services[$n].image=$tested.images[$n]}
  $temp=Join-Path $backup 'candidate.yml';[IO.File]::WriteAllText($temp,($config|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  Set-Acl $temp (Get-Acl $file);[IO.File]::Move($temp,$file,$true);$changed=$true;$null=D ($compose+@('config','-q'))
  $null=D ($compose+@('up','-d','--no-deps','harness','harness-users'));Ready
  foreach($n in $old.Keys){if((D @('inspect','--format','{{.Image}}',"ai-gateway-$n")) -ne $tested.images[$n] -or (MountInventory "ai-gateway-$n") -cne $mounts[$n]){throw 'Image or mounts differ'}
    if((D @('exec',"ai-gateway-$n",'node','-p','require("/opt/harness/node_modules/@deepseek-ai/dsh/package.json").version')) -ne '0.2.2-rc.4'){throw 'Wrong version'}
  }
  if((D @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')) -cne $protected){throw 'Protected service changed'}
  "Verified rc.4. Private backups: $backup"
} catch {
  $failure=$_;if($changed){Copy-Item -LiteralPath (Join-Path $backup 'original.yml') -Destination $file -Force}
  if($stopped){$null=D ($compose+@('up','-d','--no-deps','harness','harness-users'));Ready}
  throw $failure
} finally {if($paused){$null=D @('unpause','ai-gateway-harness-retention')}}
