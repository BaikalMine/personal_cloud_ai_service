param(
 [string]$JobID='ea5d2f33-5e0b-4c0a-a074-e637d1b48232',
 [string]$Baseline='20261016-harness-ultra-r2',
 [string]$ReleaseName='20261016-harness-ultra-r3',
 [string]$BackupName='20261016-harness-ultra-idle-fix'
)
$ErrorActionPreference='Stop'
if($JobID-notmatch'^[a-f0-9-]{36}$' -or $Baseline-notmatch'^[a-z0-9-]+$' -or $ReleaseName-notmatch'^[a-z0-9-]+$' -or $BackupName-notmatch'^[a-z0-9-]+$'){throw 'Invalid update identifiers.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
$job=$JobID
function Docker([string[]]$arguments){$r=& docker.exe @arguments;if($LASTEXITCODE-ne 0){throw 'Docker failed'};return $r}
function AssertOwnFinalizingOnly {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state IN ('held','uncertain') AND kind='harness_ultra' AND job_key='$job' AND phase='running')::text||'|'||(SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))::text||'|'||(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')::text;"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '1|1|0'){throw 'Unexpected GPU activity; update deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $vars=@{}
 Get-Content -LiteralPath (Join-Path $root '.env')|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$vars[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
 $auth=[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($vars.COMFYUI_UPSTREAM_USERNAME+':'+$vars.COMFYUI_UPSTREAM_PASSWORD))
 $headers=@{Authorization='Basic '+$auth}
 $url=$vars.COMFYUI_UPSTREAM.TrimEnd('/')
 $history=Invoke-RestMethod -Uri "$url/history/$job" -Headers $headers -TimeoutSec 10
 if(!$history.$job.status.completed -and $history.$job.status.status_str-ne'error'){throw 'Own generation is not finished.'}
 $queue=Invoke-RestMethod -Uri "$url/queue" -Headers $headers -TimeoutSec 10
 if(@($queue.queue_running).Count+@($queue.queue_pending).Count -ne 0){throw 'ComfyUI is active.'}
}
AssertOwnFinalizingOnly
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne "ai-gateway-ready:$Baseline"){throw 'Baseline changed.'}
$backup=Join-Path $root "backups/$BackupName"
if(Test-Path -LiteralPath $backup){throw 'Backup exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services.app.image="ai-gateway-ready:$ReleaseName"
AssertOwnFinalizingOnly
[IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
$null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
for($i=0;$i-lt 60;$i++){
 if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim()-eq'healthy'){'Idle-profile fix deployed; only the owned terminal verification job was retained.';exit 0}
 Start-Sleep -Seconds 2
}
throw 'Gateway readiness failed; persisted GPU reservation was not cleared.'
