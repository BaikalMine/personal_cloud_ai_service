param([string]$ReleaseName='20261016-ultra-handoff-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
function Docker([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE -ne 0){throw 'Docker failed.'};return $r}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim()-ne'0'){throw 'Active GPU work; update deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $check=@'
import sqlite3
print(sqlite3.connect('/data/jobs.sqlite3').execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
 if((Docker @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',$check)).Trim()-ne'0'){throw 'Active Ultra job; update deferred.'}
}
Idle
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $repo "artifacts/production-release-$ReleaseName/build.json") -Raw|ConvertFrom-Json
if($settings.services.harness.image-ne$build.baseline){throw 'Harness baseline changed.'}
if((Docker @('image','inspect','--format','{{.Id}}',$build.harness)).Trim()-ne$build.id){throw 'Image changed.'}
$unchanged=@{}
foreach($name in @('ai-access-gateway','ai-gateway-harness-ultra')){$unchanged[$name]=(Docker @('inspect','--format','{{.Id}}',$name)).Trim()}
$backup=Join-Path $root "backups/$ReleaseName"
if(Test-Path -LiteralPath $backup){throw 'Backup exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services.harness.image=$build.harness
Idle
try{
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 $healthy=$false
 for($i=0;$i-lt 60;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim()-eq'healthy'){$healthy=$true;break};Start-Sleep -Seconds 2}
 if(!$healthy){throw 'Harness did not become healthy.'}
 foreach($name in $unchanged.Keys){if((Docker @('inspect','--format','{{.Id}}',$name)).Trim()-ne$unchanged[$name]){throw 'Unrelated service changed.'}}
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 throw
}
'Harness updated; Gateway, Ultra data, ComfyUI and mining configuration unchanged.'
