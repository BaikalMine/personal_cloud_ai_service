$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway';$file=Join-Path $root 'docker-compose.override.yml'
$old='ai-gateway-harness-ultra:20261019-harness-moss-r1';$new='ai-gateway-harness-ultra:20261106-failure-status-r2'
function Docker([string[]]$a){$out=& docker.exe @a;if($LASTEXITCODE -ne 0){throw "Docker operation failed: $($a[0])"};return ($out -join "`n")}
$cfg=Get-Content -Raw -LiteralPath $file|ConvertFrom-Json -AsHashtable
if($cfg.services.'krea-ultra'.image -ne $old -or $cfg.services.'harness-ultra'.image -ne $new){throw 'Unexpected service configuration'}
if((Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-ultra')).Trim() -ne $old){throw 'Unexpected running service image'}
if((Docker @('inspect','--format','{{.State.Status}}','ai-access-gateway-harness-ultra-1')).Trim() -ne 'exited'){throw 'Unexpected extra service state'}
$sql="SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled');"
if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU work active; update deferred'}
$check='import sqlite3; c=sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True); print(c.execute("select count(*) from jobs where state not in (''completed'',''failed'',''cancelled'')").fetchone()[0])'
if((Docker @('exec','ai-gateway-harness-ultra','python','-c',$check)).Trim() -ne '0'){throw 'Image job active; update deferred'}
$miners=@(Get-CimInstance Win32_Process | Where-Object {$_.Name -match 'SRBMiner|onezerominer|rigel|lolMiner'} | Select-Object ProcessId,Name,CreationDate)
if(!$miners.Count){throw 'Mining not running; update deferred'}
$null=Docker @('compose','--project-directory',$root,'rm','-f','harness-ultra')
$cfg.services.Remove('harness-ultra');$cfg.services.'krea-ultra'.image=$new
try{
 [IO.File]::WriteAllText($file,($cfg|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','krea-ultra')
 $until=[DateTime]::UtcNow.AddMinutes(3)
 do{$s=(Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness-ultra')).Trim();if($s -eq 'healthy'){break};Start-Sleep -Seconds 3}while([DateTime]::UtcNow -lt $until)
 if($s -ne 'healthy' -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-ultra')).Trim() -ne $new){throw 'Service readiness failed'}
 foreach($m in $miners){$p=Get-CimInstance Win32_Process -Filter "ProcessId=$($m.ProcessId)";if(!$p -or $p.Name -ne $m.Name -or $p.CreationDate -ne $m.CreationDate){throw 'Miner changed'}}
 'Correct image service updated; mining unchanged.'
}catch{
 $failure=$_
 try{$cfg.services.'krea-ultra'.image=$old;[IO.File]::WriteAllText($file,($cfg|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false));$null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','krea-ultra')}catch{Write-Warning "Rollback needs attention: $_"}
 throw $failure
}
