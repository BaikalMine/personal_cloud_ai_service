param([string]$ReleaseName='20261016-minimax-seams-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$source=Join-Path $release 'native/gateway_minimax_long'
$root='C:/Work/ComfyUI'
$target=Join-Path $root 'custom_nodes/gateway_minimax_long'
$backup=Join-Path $root "gateway-backups/$ReleaseName"
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json
function VerifyFiles($folder,$hashes){
 foreach($entry in $hashes.PSObject.Properties){
  if($entry.Name -notmatch '^(?:__init__\.py|LICENSE|UPSTREAM\.md|vendor/(?:__init__\.py|nodes\.py|timeline\.py|seams\.py))$'){throw 'Unexpected native source path.'}
  $file=Join-Path $folder $entry.Name
  if(!(Test-Path -LiteralPath $file) -or (Get-FileHash -LiteralPath $file).Hash -ne $entry.Value){throw 'Native source or installed baseline changed.'}
 }
}
function AssertIdle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 $count=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
 if($LASTEXITCODE -ne 0 -or "$count".Trim() -ne '0'){throw 'GPU work active; installation deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 & docker.exe exec ai-gateway-harness node --input-type=module -e $check
 if($LASTEXITCODE -ne 0){throw 'Harness is not idle.'}
}
function ComfyProcess {
 $listener=Get-NetTCPConnection -LocalPort 8188 -State Listen -ErrorAction SilentlyContinue|Select-Object -First 1
 if(!$listener){return $null}
 $process=Get-CimInstance Win32_Process -Filter "ProcessId=$($listener.OwningProcess)"
 if($process.ExecutablePath -ne 'C:\Work\Python312\python.exe' -or $process.CommandLine -notmatch 'C[:/\\]+Work[/\\]ComfyUI[/\\]main\.py'){throw 'Unexpected ComfyUI process.'}
 return $process
}
function StartComfy([string]$suffix){
 $stdout=Join-Path $backup "comfy.$suffix.stdout.log"
 $stderr=Join-Path $backup "comfy.$suffix.stderr.log"
 $code="Start-Process -FilePath 'C:/Work/Python312/python.exe' -ArgumentList @('-X','utf8','-X','faulthandler','C:/Work/ComfyUI/main.py','--enable-manager','--listen','0.0.0.0') -WorkingDirectory '$root' -WindowStyle Hidden -RedirectStandardOutput '$stdout' -RedirectStandardError '$stderr'"
 $encoded=[Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($code))
 $startup=([wmiclass]'Win32_ProcessStartup').CreateInstance()
 $startup.ShowWindow=0
 $created=([wmiclass]'Win32_Process').Create("powershell.exe -NoProfile -WindowStyle Hidden -EncodedCommand $encoded",$root,$startup)
 if($created.ReturnValue -ne 0){throw 'ComfyUI launcher failed.'}
}
VerifyFiles $source $build.native_hashes
VerifyFiles $target $build.native_baseline_hashes
AssertIdle
$process=ComfyProcess
if(!$process){throw 'ComfyUI is not running; refusing an unverified replacement.'}
$queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
if($queue.queue_running.Count -or $queue.queue_pending.Count){throw 'ComfyUI queue is not empty.'}
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
$null=New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $target -Destination (Join-Path $backup 'gateway_minimax_long') -Recurse
AssertIdle
Stop-Process -Id $process.ProcessId
Start-Sleep -Seconds 2
try {
 foreach($entry in $build.native_hashes.PSObject.Properties){Copy-Item -LiteralPath (Join-Path $source $entry.Name) -Destination (Join-Path $target $entry.Name) -Force}
 StartComfy 'new'
 $ready=$false
 for($i=0;$i -lt 90;$i++){
  Start-Sleep -Seconds 3
  try{
   $info=Invoke-RestMethod http://127.0.0.1:8188/object_info/MiniMaxH3LongReferenceSampler -TimeoutSec 5
   if($info.MiniMaxH3LongReferenceSampler.output_node -and $info.MiniMaxH3LongReferenceSampler.input.optional.transition_mode){$ready=$true;break}
  }catch{}
 }
 if(!$ready){throw 'Updated continuation node did not become ready.'}
}catch{
 $failure=$_
 AssertIdle
 $current=ComfyProcess
 if($current){
  $queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 5
  if($queue.queue_running.Count -or $queue.queue_pending.Count){throw 'Recovery deferred because new ComfyUI work started.'}
  Stop-Process -Id $current.ProcessId
  Start-Sleep -Seconds 2
 }
 foreach($entry in $build.native_baseline_hashes.PSObject.Properties){Copy-Item -LiteralPath (Join-Path (Join-Path $backup 'gateway_minimax_long') $entry.Name) -Destination (Join-Path $target $entry.Name) -Force}
 StartComfy 'rollback'
 throw $failure
}
"Exact visible-tail continuation and cinematic editing installed; mining and Harness untouched."
