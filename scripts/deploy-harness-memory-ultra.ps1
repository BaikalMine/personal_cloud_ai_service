$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'; $file=Join-Path $root 'docker-compose.override.yml'
$backup=Join-Path $root ('backups/harness-memory-ultra-'+[DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$old=@{harness='ai-gateway-harness-markdown:preview';'harness-users'='ai-gateway-harness-users-markdown:preview';'harness-ultra'='ai-gateway-harness-ultra:20261019-harness-moss-r1'}
$new=@{harness='ai-gateway-harness-admin:20261106-memory-ultra-r1';'harness-users'='ai-gateway-harness-users:20261106-memory-ultra-r1';'harness-ultra'='ai-gateway-harness-ultra:20261106-failure-status-r2'}
$sha=@{harness='sha256:78396b8f024f7e4436fab237f4ba74c52691a152c71db21545584573a463bb9a';'harness-users'='sha256:58e2dedb240ab1094be0648319f2c9669e7809b164e9bce180ac7aebcc09f1a2';'harness-ultra'='sha256:3e8c02bf75a9eea58a91857dcc7ca8bd8ef5ea8f59964e7c0860f6157a2711df'}
function Docker([string[]]$a){$out=& docker.exe @a;if($LASTEXITCODE -ne 0){throw "Docker operation failed: $($a[0])"};return ($out -join "`n")}
function Idle {
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
 $check='fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
 $null=Docker @('exec','ai-gateway-harness-users','node','-e',$check)
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU work active; update deferred.'}
 $sql2='import sqlite3; c=sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True); print(c.execute("select count(*) from jobs where state not in (''completed'',''failed'',''cancelled'')").fetchone()[0])'
 if((Docker @('exec','ai-gateway-harness-ultra','python','-c',$sql2)).Trim() -ne '0'){throw 'Image jobs active; update deferred.'}
}
function Healthy {
 $until=[DateTime]::UtcNow.AddMinutes(4)
 do{$s=(Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-ultra')) -split "`n";if(@($s|Where-Object {$_ -ne 'healthy'}).Count -eq 0){return};Start-Sleep -Seconds 3}while([DateTime]::UtcNow -lt $until)
 throw 'Harness readiness failed.'
}
$cfg=Get-Content -Raw -LiteralPath $file|ConvertFrom-Json -AsHashtable
foreach($name in $old.Keys){
 $entry=$cfg.services[$name]; if($entry -and $entry.image -and $entry.image -ne $old[$name]){throw "Unexpected override for $name"}
 if((Docker @('inspect','--format','{{.Config.Image}}',"ai-gateway-$name")).Trim() -ne $old[$name]){throw "Unexpected running image for $name"}
 if((Docker @('image','inspect','--format','{{.Id}}',$new[$name])).Trim() -ne $sha[$name]){throw "Candidate changed for $name"}
}
Idle
$protected=Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-retention')
$miners=@(Get-CimInstance Win32_Process | Where-Object {$_.Name -match 'SRBMiner|onezerominer|rigel|lolMiner'} | Select-Object ProcessId,Name,CreationDate)
if($miners.Count -eq 0){throw 'Mining process not found; update deferred.'}
$null=New-Item -ItemType Directory -Path $backup;Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
try{
 Idle
 foreach($name in $new.Keys){if(!$cfg.services.ContainsKey($name)){$cfg.services[$name]=@{}};$cfg.services[$name].image=$new[$name]}
 [IO.File]::WriteAllText($file,($cfg|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users','harness-ultra')
 Healthy
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/story-skill-production-check.mjs')))
 if((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-retention')) -cne $protected){throw 'Protected service changed.'}
 foreach($oldMiner in $miners){$p=Get-CimInstance Win32_Process -Filter "ProcessId=$($oldMiner.ProcessId)";if(!$p -or $p.Name -ne $oldMiner.Name -or $p.CreationDate -ne $oldMiner.CreationDate){throw 'Mining process changed.'}}
 "Updated; config backup: $backup"
}catch{
 $failure=$_
 try{Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force;$null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users','harness-ultra');Healthy}catch{Write-Warning "Rollback requires attention: $_"}
 throw $failure
}
