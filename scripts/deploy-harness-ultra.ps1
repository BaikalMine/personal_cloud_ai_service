param([string]$ReleaseName='20261016-harness-ultra-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$override=Join-Path $root 'docker-compose.override.yml'
$backup=Join-Path $root "backups/$ReleaseName"
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
function Docker([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE -ne 0){throw "Docker failed: $($a[0])"};return $r}
function AssertIdle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU work is active; deployment deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
}
function WaitHealthy([string]$name){for($i=0;$i -lt 90;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy'){return};Start-Sleep -Seconds 2};throw "Readiness failed: $name"}
$settings=Get-Content -LiteralPath $override -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json
if($settings.services.app.image -ne 'ai-gateway-ready:20261016-service-retirement-r2' -or $settings.services.harness.image -ne 'ai-gateway-harness:0.2.1-alpha.2-agent-env-r1' -or $settings.services.Contains('krea-ultra')){throw 'Production baseline changed.'}
if((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id){throw 'Gateway candidate changed.'}
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
if((Docker @('ps','-a','--filter','name=^ai-gateway-harness-ultra$','--format','{{.Names}}'))){throw 'Ultra service already exists.'}
$sourceVolume='ai-access-gateway_harness-ultra-source'
if((Docker @('volume','ls','--filter',"name=^$sourceVolume$",'--format','{{.Name}}'))){throw 'Source volume already exists; preserve/review agent edits before updating.'}
AssertIdle
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
Set-Acl -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -AclObject (Get-Acl -LiteralPath $override)
$nativeHash=(Get-FileHash C:/ProgramData/AI-Inference-Worker/inference-worker.exe).Hash
$envHash=(Get-FileHash (Join-Path $root '.env')).Hash
$brokerKey=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$apiKey=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$settings.services.app.image=$build.image
$settings.services.app.environment.HARNESS_ULTRA_BROKER_KEY=$brokerKey
$settings.services.harness.image=$build.harness
$settings.services.harness.environment.HARNESS_ULTRA_URL='http://krea-ultra:8097/'
$settings.services.harness.environment.HARNESS_ULTRA_KEY=$apiKey
$settings.services.harness.environment.no_proxy+=',krea-ultra'
$settings.services.harness.volumes+=@('harness-ultra-source:/workspace/services/krea-ultra')
$settings.services['krea-ultra']=@{
 image=$build.ultra;container_name='ai-gateway-harness-ultra';init=$true;user='1000:1000';
 environment=@{ULTRA_API_KEY=$apiKey;ULTRA_BROKER_KEY=$brokerKey;ULTRA_BROKER_URL='http://gateway-harness:8090/internal/harness-ultra';ULTRA_DATA='/data'};
 networks=@('harness-private','harness-ultra-ingress');ports=@('127.0.0.1:18097:8097');volumes=@('harness-ultra-data:/data');read_only=$true;
 tmpfs=@('/tmp:rw,nosuid,nodev,size=64m,mode=1777');security_opt=@('no-new-privileges:true');cap_drop=@('ALL');
 mem_limit='1g';cpus=2;pids_limit=128;restart='unless-stopped';
 logging=@{driver='json-file';options=@{'max-size'='5m';'max-file'='2'}}
}
if(!$settings.Contains('volumes')){$settings.volumes=@{}}
$settings.volumes['harness-ultra-source']=@{external=$true;name=$sourceVolume}
$settings.volumes['harness-ultra-data']=@{}
if(!$settings.Contains('networks')){$settings.networks=@{}}
$settings.networks['harness-ultra-ingress']=@{internal=$false}
$changed=$false
try {
 AssertIdle
 $null=Docker @('volume','create',$sourceVolume)
 $null=Docker @('run','--rm','--network','none','--user','0:0','-v',"${sourceVolume}:/seed",'--entrypoint','/bin/sh',$build.ultra,'-c','test -z "$(ls -A /seed)" && cp -a /app/. /seed/ && chown -R 1000:1000 /seed')
 AssertIdle
 $null=Docker @('compose','--project-directory',$root,'stop','harness')
 $changed=$true
 [IO.File]::WriteAllText($override,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 WaitHealthy 'ai-access-gateway'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','krea-ultra')
 WaitHealthy 'ai-gateway-harness-ultra'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 WaitHealthy 'ai-gateway-harness'
 if((Get-FileHash C:/ProgramData/AI-Inference-Worker/inference-worker.exe).Hash -ne $nativeHash -or (Get-FileHash (Join-Path $root '.env')).Hash -ne $envHash){throw 'Unrelated native/environment configuration changed.'}
} catch {
 $failure=$_
 if($changed){
  $null=Docker @('compose','--project-directory',$root,'stop','harness','krea-ultra')
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
  $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness')
 }
 throw $failure
}
'Harness Ultra deployed; native workers, mining configuration and ordinary generation storage unchanged.'
