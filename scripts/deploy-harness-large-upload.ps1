$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
$name='20261027-harness-large-upload-r1'
$release=Join-Path $repo "artifacts/production-release-$name"
function Docker([string[]]$Arguments){$r=& docker.exe @Arguments;if($LASTEXITCODE -ne 0){throw "Docker operation failed: $($Arguments[0])"};return ($r -join "`n")}
function Idle{
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM model_install_jobs WHERE state IN ('queued','running','reconciling'));"
 if((Docker -Arguments @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'Active Gateway work; deployment deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker -Arguments @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $check='import sqlite3; print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
 if((Docker -Arguments @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',$check)).Trim() -ne '0'){throw 'Active Harness image task; deployment deferred.'}
 $queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
 if(@($queue.queue_running).Count -or @($queue.queue_pending).Count){throw 'ComfyUI has active work.'}
}
function Healthy([string]$container){
 $deadline=[DateTime]::UtcNow.AddMinutes(2)
 do{
  if((Docker -Arguments @('inspect','--format','{{.State.Health.Status}}',$container)).Trim() -eq 'healthy'){return}
  if([DateTime]::UtcNow -ge $deadline){throw "Readiness timed out: $container"}
  Start-Sleep -Seconds 2
 }while($true)
}
if(Test-Path (Join-Path $release 'deployment.json')){throw 'Release already deployed.'}
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)" -or $settings.services.harness.image -ne "ai-gateway-harness:$($build.harness_baseline)"){throw 'Production baseline changed.'}
foreach($tag in @($build.image,$build.harness)){if((Docker -Arguments @('image','inspect','--format','{{.Id}}',$tag)).Trim() -ne $build.ids[$tag]){throw 'Candidate identity changed.'}}
Idle
$others=@('ai-gateway-harness-ultra','ai-gateway-harness-egress','ai-gateway-postgres','ai-content-moderator','interminer-fleet','interminer-fleet-postgres','comfyui-nginx')
$otherBefore=Docker -Arguments (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}')+$others)
$nativeBefore=@(Get-CimInstance Win32_Process|Where-Object {$_.Name -match 'miner|ollama|rigel|inference-worker' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI')}|Select-Object ProcessId,Name,CreationDate)
$environmentHash=(Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$miningHash=(Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash
$backup=Join-Path $root "backups/$name"
if(Test-Path $backup){throw 'Backup exists.'}
$null=New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services.app.image=$build.image
$settings.services.harness.image=$build.harness
Idle
$changed=$false
try{
 $changed=$true
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker -Arguments @('compose','--project-directory',$root,'config','-q')
 $null=Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 Healthy 'ai-gateway-harness'
 $null=Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 Healthy 'ai-access-gateway'
 $status=(Invoke-WebRequest https://ai.neurodock.ru/readyz -TimeoutSec 30).StatusCode
 if($status -ne 200){throw 'Public readiness failed.'}
 if((Docker -Arguments (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}')+$others)) -cne $otherBefore){throw 'Unrelated service changed.'}
 foreach($old in $nativeBefore){$current=Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)";if(!$current -or $current.Name -ne $old.Name -or $current.CreationDate -ne $old.CreationDate){throw 'Native process changed.'}}
 if((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $environmentHash -or (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash -ne $miningHash){throw 'Unrelated configuration changed.'}
 [pscustomobject]@{images=@($build.image,$build.harness);deployedAt=[DateTime]::UtcNow.ToString('o');readinessHTTP=$status;otherServicesUnchanged=$true;nativeProcessesUnchanged=$true;volumesPreserved=$true}|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $release 'deployment.json') -Encoding utf8
}catch{
 if($changed){Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force;$null=Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','harness','app');Healthy 'ai-gateway-harness';Healthy 'ai-access-gateway'}
 throw
}
'Large file upload deployed; model, mining, Ultra and data volumes unchanged.'
