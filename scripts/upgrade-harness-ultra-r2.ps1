$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
$backup=Join-Path $root 'backups/20261016-harness-ultra-r2'
function Docker([string[]]$arguments){$r=& docker.exe @arguments;if($LASTEXITCODE -ne 0){throw 'Docker operation failed.'};return $r}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU work active.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $count=(Docker @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',"import sqlite3;print(sqlite3.connect('/data/jobs.sqlite3').execute('SELECT count(*) FROM jobs').fetchone()[0])")).Trim()
 if($count -ne '0'){throw 'Ultra already has jobs; upgrade requires reconciliation.'}
}
function Healthy($name){for($i=0;$i -lt 60;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy'){return};Start-Sleep -Seconds 2};throw "Not healthy: $name"}
Idle
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $repo 'artifacts/production-release-20261016-harness-ultra-r2/build.json') -Raw|ConvertFrom-Json
if($settings.services.app.image -ne 'ai-gateway-ready:20261016-harness-ultra-r1'){throw 'Unexpected baseline.'}
if(Test-Path -LiteralPath $backup){throw 'Backup exists.'}
if(Get-NetTCPConnection -State Listen -LocalPort 18097 -ErrorAction SilentlyContinue){throw 'Port 18097 is occupied.'}
$volume='ai-access-gateway_harness-ultra-source-r2'
if((Docker @('volume','ls','--filter',"name=^$volume$",'--format','{{.Name}}'))){throw 'Source volume exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$null=Docker @('volume','create',$volume)
$null=Docker @('run','--rm','--network','none','--user','0:0','-v',"${volume}:/seed",'--entrypoint','/bin/sh',$build.ultra,'-c','test -z "$(ls -A /seed)" && cp -a /app/. /seed/ && chown -R 1000:1000 /seed')
$settings.services.app.image=$build.image
$settings.services['krea-ultra'].image=$build.ultra
$settings.services['krea-ultra'].ports=@('127.0.0.1:18097:8097')
$settings.services['krea-ultra'].networks=@('harness-private','harness-ultra-ingress')
$settings.networks['harness-ultra-ingress']=@{internal=$false}
$settings.volumes['harness-ultra-source']=@{external=$true;name='ai-access-gateway_harness-ultra-source'}
$settings.volumes['harness-ultra-source-r2']=@{external=$true;name=$volume}
$settings.services.harness.volumes=@($settings.services.harness.volumes|Where-Object {$_ -ne 'harness-ultra-source:/workspace/services/krea-ultra'})+@('harness-ultra-source:/workspace/services/krea-ultra-previous:ro','harness-ultra-source-r2:/workspace/services/krea-ultra')
Idle
$null=Docker @('compose','--project-directory',$root,'stop','harness','krea-ultra')
try {
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 Healthy 'ai-access-gateway'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','krea-ultra','harness')
 Healthy 'ai-gateway-harness-ultra'
 Healthy 'ai-gateway-harness'
} catch {
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','krea-ultra','harness')
 throw
}
'Ultra r2 deployed; previous editable source preserved separately.'
