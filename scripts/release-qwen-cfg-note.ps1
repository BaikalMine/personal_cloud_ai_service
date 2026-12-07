param([ValidateSet('qwen-note','krea-one-x')][string]$Kind='qwen-note')
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$name=if($Kind -eq 'krea-one-x'){'20261029-krea-one-x-r1'}else{'20261029-qwen-cfg-note-r1'}
$release=Join-Path $repo "artifacts/production-release-$name"
$source=Join-Path $release 'source'
$baseline=if($Kind -eq 'krea-one-x'){'20261029-qwen-cfg-note-r1'}else{'20261028-harness-users-r1'}
function Docker([string[]]$Arguments){$r=& docker.exe @Arguments;if($LASTEXITCODE){throw "Docker failed: $($Arguments[0])"};return ($r -join "`n")}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM model_install_jobs WHERE state IN ('queued','running','reconciling'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'Active Gateway work; no deployment'}
 $code=Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$code)
 $code='fetch("http://127.0.0.1:8098/control/idle",{headers:{Authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("unknown");let v=await r.json();if(v.running!==0)process.exitCode=2}).catch(()=>process.exitCode=1)'
 $null=Docker @('exec','ai-gateway-harness-users','node','-e',$code)
 $code='import sqlite3; print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
 if((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$code)).Trim() -ne '0'){throw 'Active image job; no deployment'}
 $queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
 if(@($queue.queue_running).Count -or @($queue.queue_pending).Count){throw 'ComfyUI is busy; no deployment'}
}
if(Test-Path (Join-Path $release 'deployment.json')){throw 'Already deployed'}
if(!(Test-Path $source)){
 $null=New-Item -ItemType Directory -Path $source
 Get-ChildItem -LiteralPath (Join-Path $repo "artifacts/production-release-$baseline/source") -Force|Where-Object Name -ne '.git'|Copy-Item -Destination $source -Recurse
}
$files=if($Kind -eq 'krea-one-x'){@('internal/gateway/workflow_krea_pro.go','internal/gateway/workflow_krea_pro_test.go','internal/gateway/templates/_generation_options.html')}else{@('internal/gateway/templates/_generation_sections.html')}
foreach($item in $files){Copy-Item -LiteralPath (Join-Path $repo $item) -Destination (Join-Path $source $item) -Force}
Push-Location $source
try {
 & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') test ./internal/gateway -run 'TestWorkflowManifest|TestQwen21|TestKreaPro' -count=1
 if($LASTEXITCODE){throw 'Gateway test failed'}
}finally{Pop-Location}
$revision=(& git.exe -c "safe.directory=$($repo.Replace('\','/'))" -C $repo rev-parse HEAD).Trim()
if($LASTEXITCODE -or $revision -notmatch '^[a-f0-9]{40}$'){throw 'Missing revision'}
$image="ai-gateway-ready:$name"
$null=Docker @('build','--pull=false','--target','gateway','-t',$image,'--build-arg',"BUILD_VERSION=$name",'--build-arg',"BUILD_REVISION=$revision",'--build-arg',"BUILD_BUILT_AT=$([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))",'--build-arg','BUILD_MODIFIED=true',$source)
$file=Join-Path $root 'docker-compose.override.yml'
$config=Get-Content -Raw $file|ConvertFrom-Json -AsHashtable
if($config.services.app.image -ne "ai-gateway-ready:$baseline"){throw 'Production baseline changed'}
Idle
$protected=@('ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-ultra','ai-gateway-harness-retention','ai-gateway-postgres','ai-gateway-harness-egress','ai-content-moderator','interminer-fleet','interminer-fleet-postgres','comfyui-nginx')
$before=Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}')+$protected)
$native=@(Get-CimInstance Win32_Process|Where-Object {$_.Name -match 'miner|ollama|rigel|inference-worker' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI')}|Select-Object ProcessId,Name,CreationDate)
$backup=Join-Path $root "backups/$name"
if(Test-Path $backup){throw 'Backup exists'}
$null=New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$config.services.app.image=$image
Idle
try {
 [IO.File]::WriteAllText($file,($config|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 $deadline=[DateTime]::UtcNow.AddMinutes(2)
 do{Start-Sleep -Seconds 2;$healthy=(Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim();if([DateTime]::UtcNow -gt $deadline){throw 'Gateway readiness timed out'}}while($healthy -ne 'healthy')
 if((Invoke-WebRequest https://ai.neurodock.ru/readyz -TimeoutSec 20).StatusCode -ne 200){throw 'Public readiness failed'}
 if((Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}')+$protected)) -cne $before){throw 'Other service changed'}
 foreach($old in $native){$current=Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)";if(!$current -or $current.Name -ne $old.Name -or $current.CreationDate -ne $old.CreationDate){throw 'Native process changed'}}
 [pscustomobject]@{image=$image;deployedAt=[DateTime]::UtcNow.ToString('o');protectedServicesUnchanged=$true;nativeProcessesUnchanged=$true}|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $release 'deployment.json') -Encoding utf8
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 throw
}
'Gateway workflow update deployed; mining, Harness and ComfyUI untouched.'
