$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$name='20261028-harness-users-r1'
$release=Join-Path $repo "artifacts/production-release-$name"
$file=Join-Path $root 'docker-compose.override.yml'
function Docker([string[]]$Arguments){$result=& docker.exe @Arguments;if($LASTEXITCODE){throw "Docker operation failed: $($Arguments[0])"};return ($result -join "`n")}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM model_install_jobs WHERE state IN ('queued','running','reconciling'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'Active Gateway work; deployment deferred'}
 $check=Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $check='import sqlite3; print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
 if((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$check)).Trim() -ne '0'){throw 'Active Harness image task; deployment deferred'}
 $queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
 if(@($queue.queue_running).Count -or @($queue.queue_pending).Count){throw 'ComfyUI has active work'}
}
function Healthy([string]$container){
 $deadline=[DateTime]::UtcNow.AddMinutes(2)
 do{
  if((Docker @('inspect','--format','{{.State.Health.Status}}',$container)).Trim() -eq 'healthy'){return}
  if([DateTime]::UtcNow -ge $deadline){throw "Readiness timed out: $container"}
  Start-Sleep -Seconds 2
 }while($true)
}
if(Test-Path (Join-Path $release 'deployment.json')){throw 'Release already deployed'}
$settings=Get-Content -Raw $file|ConvertFrom-Json -AsHashtable
$build=Get-Content -Raw (Join-Path $release 'build.json')|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)" -or $settings.services.ContainsKey('harness-users')){throw 'Production baseline changed'}
foreach($tag in @($build.image,$build.users,$build.rollback)){if((Docker @('image','inspect','--format','{{.Id}}',$tag)).Trim() -ne $build.ids[$tag]){throw 'Candidate image identity changed'}}
Idle
$protected=@('ai-gateway-harness','ai-gateway-harness-ultra','ai-gateway-harness-egress','ai-gateway-postgres','ai-content-moderator','interminer-fleet','interminer-fleet-postgres','comfyui-nginx')
$before=Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}')+$protected)
$nativeBefore=@(Get-CimInstance Win32_Process|Where-Object {$_.Name -match 'miner|ollama|rigel|inference-worker' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI')}|Select-Object ProcessId,Name,CreationDate)
$envHash=(Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$miningHash=(Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash
$backup=Join-Path $root "backups/$name"
if(Test-Path $backup){throw 'Backup already exists'}
$null=New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$dump="/tmp/$name.dump"
$null=Docker @('exec','ai-gateway-postgres','pg_dump','-U','ai_gateway','-d','ai_gateway','-Fc','-f',$dump)
$null=Docker @('exec','ai-gateway-postgres','pg_restore','-l',$dump)
$null=Docker @('cp',"ai-gateway-postgres:$dump",(Join-Path $backup 'pre-migration.dump'))
if((Get-Item (Join-Path $backup 'pre-migration.dump')).Length -lt 1024){throw 'Database backup incomplete'}
$keyFile=Join-Path $root 'secrets/harness-users.key'
if(Test-Path $keyFile){$key=([IO.File]::ReadAllText($keyFile)).Trim()}else{
 $key=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
 $stream=[IO.File]::Open($keyFile,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write,[IO.FileShare]::None)
 try{$bytes=[Text.Encoding]::ASCII.GetBytes($key);$stream.Write($bytes)}finally{$stream.Dispose()}
}
if($key -notmatch '^[a-f0-9]{64}$'){throw 'Invalid tenant controller credential'}
$settings.services.app.image=$build.image
$settings.services.app.environment.HARNESS_TENANT_URL='http://harness-users:8098'
$settings.services.app.environment.HARNESS_TENANT_KEY=$key
$settings.networks['harness-users-egress']=@{driver='bridge'}
$settings.volumes['harness-users-data']=@{}
$settings.volumes['harness-users-workspace']=@{}
$settings.services['harness-users']=@{
 image=$build.users;container_name='ai-gateway-harness-users';init=$true;restart='unless-stopped';user='0:0';read_only=$true
 environment=@{HARNESS_TENANT_KEY=$key;HARNESS_GATEWAY_URL='http://gateway-harness:8090';HARNESS_PUBLIC_URL=$settings.services.harness.environment.HARNESS_PUBLIC_URL;HARNESS_MODELS=$settings.services.harness.environment.HARNESS_MODELS;HARNESS_MAX_ACTIVE_USERS='16'}
 networks=@('harness-private','harness-users-egress');volumes=@('harness-users-data:/data','harness-users-workspace:/workspace')
 tmpfs=@('/tmp:rw,noexec,nosuid,nodev,size=512m');security_opt=@('no-new-privileges:true');cap_drop=@('ALL');cap_add=@('SETUID','SETGID','CHOWN','FOWNER','DAC_OVERRIDE','KILL','NET_ADMIN')
 mem_limit='6g';cpus=4;pids_limit=2048;stop_grace_period='30s'
 healthcheck=@{test=@('CMD','wget','-q','-O','/dev/null','http://127.0.0.1:8098/healthz');interval='15s';timeout='5s';retries=5;start_period='5s'}
 logging=@{driver='json-file';options=@{'max-size'='10m';'max-file'='3'}}
}
Idle
$changed=$false
try{
 $changed=$true
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-users')
 Healthy 'ai-gateway-harness-users'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 Healthy 'ai-access-gateway'
 $status=(Invoke-WebRequest https://ai.neurodock.ru/readyz -TimeoutSec 30).StatusCode
 if($status -ne 200){throw 'Public readiness failed'}
 if((Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}')+$protected)) -cne $before){throw 'Protected service identity changed'}
 foreach($old in $nativeBefore){$current=Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)";if(!$current -or $current.Name -ne $old.Name -or $current.CreationDate -ne $old.CreationDate){throw 'Native process changed'}}
 if((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash -or (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash -ne $miningHash){throw 'Unrelated configuration changed'}
 $schema=(Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c','SELECT max(version) FROM schema_migrations;')).Trim()
 if($schema -ne '103'){throw 'Unexpected production schema'}
 [pscustomobject]@{images=@($build.image,$build.users);deployedAt=[DateTime]::UtcNow.ToString('o');readinessHTTP=$status;schema=103;protectedServicesUnchanged=$true;nativeProcessesUnchanged=$true;dataVolumesPreserved=$true;uploadRetentionHours=24;backup=$backup}|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $release 'deployment.json') -Encoding utf8
}catch{
 if($changed){
  try{$null=Docker @('compose','--project-directory',$root,'stop','harness-users')}catch{}
  $original=Get-Content -Raw (Join-Path $backup 'docker-compose.override.yml')|ConvertFrom-Json -AsHashtable
  $original.services.app.image=$build.rollback
  [IO.File]::WriteAllText($file,($original|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app');Healthy 'ai-access-gateway'
 }
 throw
}
'User Harness deployed. Admin Harness, mining, ComfyUI and their data are unchanged.'
