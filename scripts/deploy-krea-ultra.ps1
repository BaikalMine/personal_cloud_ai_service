param(
 [string]$ReleaseName='20261013-krea-ultra-r1',
 [string]$BaselineImage='ai-gateway-ready:20261010-harness-retention-r1',
 [string]$BackupName='krea-ultra-20261013-r1'
)
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $BackupName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release path.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$override=Join-Path $root 'docker-compose.override.yml'
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$backup=Join-Path $root "backups/$BackupName"
function Docker([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE -ne 0){throw "Docker failed: $($a[0])"};return $r}
function AssertIdle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU jobs active; update deferred.'}
 $check=Get-Content (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
}
AssertIdle
$settings=Get-Content -LiteralPath $override -Raw|ConvertFrom-Json
if($settings.services.app.image -ne $BaselineImage){throw 'Gateway baseline changed.'}
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json
if((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id){throw 'Candidate image changed.'}
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
$harness=(Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim()
$null=New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
AssertIdle
$settings.services.app.image=$build.image
[IO.File]::WriteAllText($override,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
try {
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 $healthy=$false
 for($i=0;$i -lt 90;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy'){$healthy=$true;break};Start-Sleep -Seconds 2}
 if(!$healthy){throw 'Gateway readiness failed.'}
 if((Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim() -ne $harness){throw 'Unrelated Harness changed.'}
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 throw
}
"Gateway $ReleaseName deployed; Harness and native agents unchanged."
