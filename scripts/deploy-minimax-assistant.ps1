param([string]$ReleaseName='20261016-minimax-assistant-r1',[string]$BaselineName='20261016-minimax-long-r2',[string]$BaselineWorkerHash='AF61C4414EFD695FFE38A3414B4470010B2B79D0EEFE84F7E0BB092E20782AE7')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BaselineName -notmatch '^[a-z0-9-]+$' -or $BaselineWorkerHash -notmatch '^[A-Fa-f0-9]{64}$'){throw 'Invalid release baseline.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$native='C:/ProgramData/AI-Inference-Worker'
$task='AI Access Gateway Inference Worker'
$exe=Join-Path $native 'inference-worker.exe'
$override=Join-Path $root 'docker-compose.override.yml'
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$backup=Join-Path $root "backups/$ReleaseName"
$candidate=Join-Path $release 'inference-worker.exe'
function Docker([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE -ne 0){throw "Docker failed: $($a[0])"};return $r}
function AssertIdle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU jobs active; update deferred.'}
 $check=Get-Content (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
}
function StopWorker {
 Stop-ScheduledTask -TaskName $task
 for($i=0;$i -lt 50;$i++){
  if(!(Get-Process -Name inference-worker -ErrorAction SilentlyContinue)){return}
  Start-Sleep -Milliseconds 200
 }
 throw 'Worker did not stop; no force termination performed.'
}
function WaitWorker {
 for($i=0;$i -lt 60;$i++){
  try{$s=Invoke-RestMethod 'http://192.168.1.86:8096/healthz' -TimeoutSec 2;if($s.ready -and $s.owned -and $s.ollama_admission){return}}catch{}
  Start-Sleep -Milliseconds 500
 }
 throw 'Worker readiness failed.'
}
function WaitApp {
 for($i=0;$i -lt 90;$i++){
  if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy'){return}
  Start-Sleep -Seconds 2
 }
 throw 'Gateway readiness failed.'
}
AssertIdle
$settings=Get-Content -LiteralPath $override -Raw|ConvertFrom-Json
if($settings.services.app.image -ne "ai-gateway-ready:$BaselineName"){throw 'Gateway baseline changed.'}
if((Get-FileHash -LiteralPath $exe).Hash -ne $BaselineWorkerHash){throw 'Worker baseline changed.'}
$scheduled=Get-ScheduledTask -TaskName $task
if(@($scheduled.Actions).Count -ne 1 -or $scheduled.Actions.Execute.Replace('\','/') -ne $exe.Replace('\','/')){throw 'Unexpected worker task.'}
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json
if((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id -or (Get-FileHash -LiteralPath $candidate).Hash -ne $build.worker_hash){throw 'Candidate changed.'}
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
$harness=(Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim()
$protected=@(Get-CimInstance Win32_Process|Where-Object{$_.Name -match 'miner|rigel|t-rex' -or $_.Name -in @('python.exe','mining-agent.exe')}|Select-Object ProcessId,CreationDate)
$configHash=(Get-FileHash -LiteralPath (Join-Path $native 'config.json')).Hash
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
Copy-Item -LiteralPath $exe -Destination (Join-Path $backup 'inference-worker.exe')
$changed=$false
$workerChanged=$false
try {
 AssertIdle
 $null=Docker @('compose','--project-directory',$root,'stop','app')
 $changed=$true
 AssertIdle
 StopWorker
 $workerChanged=$true
 Copy-Item -LiteralPath $candidate -Destination $exe -Force
 Start-ScheduledTask -TaskName $task
 WaitWorker
 $settings.services.app.image=$build.image
 [IO.File]::WriteAllText($override,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 WaitApp
}catch{
 $failure=$_
 if($changed){
  if($workerChanged){
   StopWorker
   Copy-Item -LiteralPath (Join-Path $backup 'inference-worker.exe') -Destination $exe -Force
   Start-ScheduledTask -TaskName $task
   WaitWorker
  }
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
  $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
  WaitApp
 }
 throw $failure
}
if((Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim() -ne $harness -or (Get-FileHash -LiteralPath (Join-Path $native 'config.json')).Hash -ne $configHash){throw 'Unrelated configuration or Harness changed.'}
$now=@(Get-CimInstance Win32_Process|Select-Object ProcessId,CreationDate)
foreach($p in $protected){if(!($now|Where-Object{$_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate})){throw 'Unrelated host process changed.'}}
"Gateway $ReleaseName and assistant worker deployed; mining and ComfyUI processes preserved."
