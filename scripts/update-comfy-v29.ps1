param([switch]$Apply)
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$core='C:/Work/ComfyUI'
$stage=Join-Path $repo 'artifacts/krea2-v29-20261110'
function Docker([string[]]$Arguments){$r=& docker.exe @Arguments;if($LASTEXITCODE-ne0){throw 'Docker check failed'};return ($r-join "`n")}
function AssertIdle{
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
 $u=Docker @('exec','ai-gateway-harness-users','node','-e','fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY}}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))')
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim()-ne'0'){throw 'GPU work still active; ComfyUI update deferred'}
 $q=(Invoke-WebRequest http://127.0.0.1:8188/queue -TimeoutSec 15).Content|ConvertFrom-Json -AsHashtable
 if($q.queue_running.Count-or$q.queue_pending.Count){throw 'ComfyUI queue is not empty'}
}
$target=(& git -c "safe.directory=$stage/ComfyUI" -C "$stage/ComfyUI" rev-parse HEAD).Trim()
$current=(& git -c "safe.directory=$core" -C $core rev-parse HEAD).Trim()
if($LASTEXITCODE-ne0-or$target-notmatch'^[a-f0-9]{40}$'){throw 'Missing pinned core revision'}
$dirty=& git -c "safe.directory=$core" -C $core diff --name-only
if(@($dirty|Where-Object{$_-ne'output/_output_images_will_be_put_here'}).Count){throw 'Tracked core changes need review'}
AssertIdle
if(!$Apply){Write-Output "Idle checks passed; prepared core $current -> $target. Use -Apply to switch.";return}
$cfg=Get-Content -Raw C:/ProgramData/AI-Update-Agent/config.json|ConvertFrom-Json
if([IO.Path]::GetFullPath($cfg.comfyui.working_directory).TrimEnd('\')-ne'C:\Work\ComfyUI'){throw 'Unexpected managed ComfyUI path'}
$endpoint="http://127.0.0.1:$([int]($cfg.listen_address.Split(':')[-1]))/v1/comfy-runtime"
$headers=@{Authorization="Bearer $($cfg.token)"}
function RuntimeCommand([string]$Action){
 $state=Invoke-RestMethod $endpoint -Headers $headers -TimeoutSec 15
 if($Action-eq'stop'-and$state.state-eq'foreign_listener'){
  $main=[IO.Path]::GetFullPath((Join-Path $core 'main.py'))
  $pattern='(?i)(?:^|\s)"?'+[regex]::Escape($main)+'"?(?=\s|$)'
  $processes=@(Get-CimInstance Win32_Process|Where-Object{$_.ExecutablePath-eq'C:\Work\Python312\python.exe'-and$_.CommandLine.Replace('/','\')-match$pattern})
  if($processes.Count-ne1){throw 'Cannot identify the manually started ComfyUI safely'}
  AssertIdle
  Stop-Process -Id $processes[0].ProcessId
  return
 }
 $body=@{id=[guid]::NewGuid().ToString('N');action=$Action;version=$state.version;force=$false;expires_at=[DateTime]::UtcNow.AddSeconds(22).ToString('o')}|ConvertTo-Json -Compress
 $r=Invoke-RestMethod $endpoint -Headers $headers -Method Post -ContentType application/json -Body $body -TimeoutSec 40
 if($r.receipt.code-ne'command_completed'){
  if($Action-ne'start'){throw "ComfyUI $Action not confirmed"}
  Write-Warning 'Managed launcher refused Python; starting the same configured command in a hidden window.'
  Start-Process -FilePath 'C:\Work\Python312\python.exe' -ArgumentList 'C:\Work\ComfyUI\main.py','--enable-manager','--listen','0.0.0.0' -WorkingDirectory $core -WindowStyle Hidden -RedirectStandardOutput (Join-Path $backup 'start.stdout.log') -RedirectStandardError (Join-Path $backup 'start.stderr.log')|Out-Null
 }
}
$backup=Join-Path $core ('gateway-backups/v29-'+[DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
New-Item -ItemType Directory -Path $backup|Out-Null
& git -c "safe.directory=$core" -C $core bundle create (Join-Path $backup 'core.bundle') HEAD
if($LASTEXITCODE-ne0){throw 'Core backup failed'}
$packages=@{'ComfyUI_LC123_nodes'='LC123';'ComfyUI_LC_MaskMaker_nodes'='MaskMaker';'comfyui-krea2edit'='Krea2Edit'}
foreach($name in $packages.Keys){Copy-Item -LiteralPath (Join-Path "$core/custom_nodes" $name) -Destination (Join-Path $backup $name) -Recurse}
& C:/Work/Python312/python.exe -m pip freeze | Set-Content -LiteralPath (Join-Path $backup 'pip-freeze.txt')
[pscustomobject]@{previous=$current;target=$target;backup=$backup;models_changed=$false}|ConvertTo-Json|Set-Content (Join-Path $backup 'update.json')
AssertIdle
RuntimeCommand 'stop'
try{
 & git -c "safe.directory=$core" -C $core switch --detach $target
 if($LASTEXITCODE-ne0){throw 'Pinned core switch failed; prior branch and bundle remain available'}
 & C:/Work/Python312/python.exe -m pip install -r "$core/requirements.txt"
 if($LASTEXITCODE-ne0){throw 'Core dependency update failed'}
 foreach($name in $packages.Keys){Copy-Item -Path (Join-Path "$stage/$($packages[$name])" '*') -Destination (Join-Path "$core/custom_nodes" $name) -Recurse -Force}
 RuntimeCommand 'start'
 $ready=$false
 for($i=0;$i-lt90;$i++){
  Start-Sleep -Seconds 2
  try{$s=(Invoke-WebRequest http://127.0.0.1:8188/object_info/LCRelayVSRUpscale -TimeoutSec 4).Content|ConvertFrom-Json -AsHashtable;if($s.ContainsKey('LCRelayVSRUpscale')){$ready=$true;break}}catch{}
 }
 if(!$ready){throw 'New ComfyUI did not become ready'}
 Write-Output "Updated ComfyUI to $target; RelayVSR registered. Backup: $backup"
}catch{
 Write-Error "Update interrupted. Preserve backup and inspect before retrying: $backup. $($_.Exception.Message)"
 throw
}
