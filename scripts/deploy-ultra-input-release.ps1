param([string]$ReleaseName='20261016-ultra-input-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
function Docker([string[]]$arguments){$result=& docker.exe @arguments;if($LASTEXITCODE -ne 0){throw 'Docker operation failed.'};return $result}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'Active GPU work; update deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $check=@'
import sqlite3
print(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
 if((Docker @('exec','ai-gateway-harness-ultra','python','-c',$check)).Trim() -ne '0'){throw 'Active Ultra job; update deferred.'}
}
Idle
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)"){throw 'Production baseline changed.'}
if((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.image_id){throw 'Candidate identity changed.'}
$ids=@{}
foreach($name in @('ai-gateway-harness','ai-gateway-harness-ultra')){$ids[$name]=(Docker @('inspect','--format','{{.Id}}',$name)).Trim()}
$backup=Join-Path $root "backups/$ReleaseName"
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$envHash=(Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$settings.services.app.image=$build.image
Idle
try{
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 $healthy=$false
 for($i=0;$i -lt 60;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy'){$healthy=$true;break};Start-Sleep -Seconds 2}
 if(!$healthy){throw 'Gateway did not become healthy.'}
 foreach($name in $ids.Keys){if((Docker @('inspect','--format','{{.Id}}',$name)).Trim() -ne $ids[$name]){throw 'Unrelated container changed.'}}
 if((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash){throw 'Environment changed.'}
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 throw
}
'Ultra numeric-input fix deployed. Harness, Ultra, ComfyUI, mining and native workers were not restarted.'
