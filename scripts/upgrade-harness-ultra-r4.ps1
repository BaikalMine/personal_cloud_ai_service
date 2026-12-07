param([string]$ReleaseName='20261016-harness-ultra-r4',[string]$Baseline='20261016-harness-ultra-r3',[string]$SourceRevision='r4')
$ErrorActionPreference='Stop'
if($ReleaseName-notmatch'^[a-z0-9-]+$' -or $Baseline-notmatch'^[a-z0-9-]+$' -or $SourceRevision-notmatch'^r[0-9]+$'){throw 'Invalid update identifiers.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
function Docker([string[]]$arguments){$r=& docker.exe @arguments;if($LASTEXITCODE-ne 0){throw 'Docker failed'};return $r}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim()-ne'0'){throw 'GPU work active.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $python=@'
import sqlite3
print(sqlite3.connect('/data/jobs.sqlite3').execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
 if((Docker @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',$python)).Trim()-ne'0'){throw 'Ultra work active.'}
}
function Healthy($name){for($i=0;$i-lt 60;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim()-eq'healthy'){return};Start-Sleep -Seconds 2};throw "Not healthy: $name"}
Idle
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image-ne"ai-gateway-ready:$Baseline"){throw 'Baseline changed.'}
$build=Get-Content -LiteralPath (Join-Path $repo "artifacts/production-release-$ReleaseName/build.json") -Raw|ConvertFrom-Json
$backup=Join-Path $root "backups/$ReleaseName"
if(Test-Path -LiteralPath $backup){throw 'Backup exists.'}
$volume="ai-access-gateway_harness-ultra-source-$SourceRevision"
if((Docker @('volume','ls','--filter',"name=^$volume$",'--format','{{.Name}}'))){throw 'Source already exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$null=Docker @('volume','create',$volume)
$null=Docker @('run','--rm','--network','none','--user','0:0','-v',"${volume}:/seed",'--entrypoint','/bin/sh',$build.ultra,'-c','test -z "$(ls -A /seed)" && cp -a /app/. /seed/ && chown -R 1000:1000 /seed')
$settings.services.app.image=$build.image
$settings.services.harness.image=$build.harness
$settings.services['krea-ultra'].image=$build.ultra
if($build.history){
 $historyKey=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
 $settings.services.app.environment['HARNESS_ULTRA_HISTORY_URL']='http://krea-ultra:8097'
 $settings.services.app.environment['HARNESS_ULTRA_HISTORY_KEY']=$historyKey
 $settings.services['krea-ultra'].environment['ULTRA_HISTORY_KEY']=$historyKey
}
$settings.volumes["harness-ultra-source-$SourceRevision"]=@{external=$true;name=$volume}
$settings.services.harness.volumes=@($settings.services.harness.volumes|Where-Object {$_ -notlike 'harness-ultra-source*'})+@("harness-ultra-source-${SourceRevision}:/workspace/services/krea-ultra")
Idle
$null=Docker @('compose','--project-directory',$root,'stop','harness','krea-ultra')
try {
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 Healthy 'ai-access-gateway'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','krea-ultra')
 Healthy 'ai-gateway-harness'
 Healthy 'ai-gateway-harness-ultra'
} catch {
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness','krea-ultra')
 throw
}
"$ReleaseName deployed with previous source copies and all job data preserved."
