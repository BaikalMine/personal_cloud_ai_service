$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway';$file=Join-Path $root 'docker-compose.override.yml'
$backup=Join-Path $root ('backups/harness-autocontinue-'+[DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$old=@{harness='ai-gateway-harness-admin:20261106-memory-ultra-r1';'harness-users'='ai-gateway-harness-users:20261106-memory-ultra-r1'}
$new=@{harness='ai-gateway-harness-admin:20261106-autocontinue-r1';'harness-users'='ai-gateway-harness-users:20261106-autocontinue-r1'}
$sha=@{harness='sha256:4a6057c0db4563634b1b4652bfca837a5d7de6421b33768924f62bdcec6f4cb3';'harness-users'='sha256:ba7f83a6a0a2ad1a5adf25634aaba0a41c2b0cad66b6d2d73b6c4f65a230929c'}
function Docker([string[]]$a){$o=& docker.exe @a;if($LASTEXITCODE -ne 0){throw "Docker failed: $($a[0])"};return ($o -join "`n")}
function Idle {
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
 $check='fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
 $null=Docker @('exec','ai-gateway-harness-users','node','-e',$check)
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU work active; update deferred.'}
}
function Healthy {
 $end=[DateTime]::UtcNow.AddMinutes(3)
 do{$s=(Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n";if(@($s|Where-Object {$_ -ne 'healthy'}).Count -eq 0){return};Start-Sleep -Seconds 3}while([DateTime]::UtcNow -lt $end)
 throw 'Harness readiness failed.'
}
$cfg=Get-Content -Raw -LiteralPath $file|ConvertFrom-Json -AsHashtable
foreach($name in $old.Keys){if($cfg.services[$name].image -ne $old[$name] -or (Docker @('inspect','--format','{{.Config.Image}}',"ai-gateway-$name")).Trim() -ne $old[$name]){throw "Unexpected baseline: $name"};if((Docker @('image','inspect','--format','{{.Id}}',$new[$name])).Trim() -ne $sha[$name]){throw "Candidate changed: $name"}}
Idle
$protected=Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')
$native=@(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|lolMiner' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI[\\/]main\.py') } | Select-Object ProcessId,Name,CreationDate)
$null=New-Item -ItemType Directory -Path $backup;Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root);Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
try{
 Idle
 foreach($name in $new.Keys){$cfg.services[$name].image=$new[$name]}
 [IO.File]::WriteAllText($file,($cfg|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
 Healthy
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/story-skill-production-check.mjs')))
 if((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')) -cne $protected){throw 'Protected service changed.'}
 foreach($oldProcess in $native){$p=Get-CimInstance Win32_Process -Filter "ProcessId=$($oldProcess.ProcessId)";if(!$p -or $p.Name -ne $oldProcess.Name -or $p.CreationDate -ne $oldProcess.CreationDate){throw 'Protected native process changed.'}}
 "Updated. Config backup: $backup"
}catch{
 $failure=$_
 try{Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force;$null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users');Healthy}catch{Write-Warning "Rollback requires attention: $_"}
 throw $failure
}
