param([string]$ReleaseName='20261016-harness-images-r3')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent;$root='C:/ai-access-gateway'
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
 if((Docker @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',$check)).Trim() -ne '0'){throw 'Active Ultra job; update deferred.'}
}
function Healthy([string]$name){for($i=0;$i -lt 60;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy'){return};Start-Sleep -Seconds 2};throw "Not healthy: $name"}
Idle
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)" -or $settings.services.harness.image -ne "ai-gateway-harness:$($build.baseline)"){throw 'Production baseline changed.'}
foreach($image in @($build.image,$build.harness)){if((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne $build.ids[$image]){throw 'Candidate identity changed.'}}
$backup=Join-Path $root "backups/$ReleaseName"
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$envHash=(Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$nativeHash=(Get-FileHash -LiteralPath 'C:/ProgramData/AI-Inference-Worker/inference-worker.exe').Hash
$ultraIdentity=(Docker @('inspect','--format','{{.Id}}','ai-gateway-harness-ultra')).Trim()
$settings.services.app.image=$build.image;$settings.services.harness.image=$build.harness
Idle
$changed=$false
try{
 $changed=$true
 $null=Docker @('compose','--project-directory',$root,'stop','harness')
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 Healthy 'ai-access-gateway'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 Healthy 'ai-gateway-harness'
 if((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash -or (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Inference-Worker/inference-worker.exe').Hash -ne $nativeHash -or (Docker @('inspect','--format','{{.Id}}','ai-gateway-harness-ultra')).Trim() -ne $ultraIdentity){throw 'Unrelated service/configuration changed.'}
}catch{
 if($changed){Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force;$null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness')}
 throw
}
'Harness image delivery and faster preparation deployed. Ultra service, source edits, histories, native workers and mining preserved.'
