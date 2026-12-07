param([switch]$Execute,[string]$ReleaseName='20261016-service-retirement-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
$root=(Resolve-Path -LiteralPath 'C:/comfyui-proxy').Path
$compose=Join-Path $root 'docker-compose.yml'
$candidate=Join-Path $release 'comfy-only.compose.yml'
$plan=& C:/Work/Python312/python.exe (Join-Path $PSScriptRoot 'retire-openwebui-compose.py') $candidate
if($LASTEXITCODE -ne 0){throw 'Shared compose validation failed.'}
$plan=$plan|ConvertFrom-Json
& docker.exe compose --project-directory $root -f $candidate config --quiet
if($LASTEXITCODE -ne 0){throw 'Comfy-only compose is invalid.'}
$containers=@()
foreach($name in @('openwebui','openwebui-nginx')){
 $ids=@(& docker.exe ps -aq --filter "name=^/$name`$")
 if($ids.Count -eq 0){continue}
 if($ids.Count -ne 1){throw 'Ambiguous retired container.'}
 $id=$ids[0].Trim()
 $container=(& docker.exe inspect $id|ConvertFrom-Json)[0]
 if($container.Name -ne "/$name" -or $container.Config.Labels.'com.docker.compose.project' -ne 'comfyui-proxy' -or $container.Config.Labels.'com.docker.compose.service' -ne $name){throw 'Unexpected container identity.'}
 $containers+= $container
}
$volume='comfyui-proxy_openwebui-data'
$volumeExists=@(& docker.exe volume ls --format '{{.Name}}') -contains $volume
if($volumeExists){
 $metadata=(& docker.exe volume inspect $volume|ConvertFrom-Json)[0]
 if($metadata.Labels.'com.docker.compose.project' -ne 'comfyui-proxy' -or $metadata.Labels.'com.docker.compose.volume' -ne 'openwebui-data'){throw 'Unexpected volume identity.'}
}
$envPath=Join-Path $root '.env'
if(Test-Path -LiteralPath $envPath){
 foreach($line in Get-Content -LiteralPath $envPath){
  if($line -match '^\s*(#|$)'){continue}
  if($line -notmatch '^OPENWEBUI_[A-Z_]+=.*$'){throw 'The proxy environment contains unrelated settings; refusing its deletion.'}
 }
}
if(!$Execute){[pscustomobject]@{containers=@($containers.Name);volume=$volume;volume_exists=$volumeExists;retained_services=$plan.retained_services;dry_run=$true}|ConvertTo-Json -Depth 3;exit}
$app=(& docker.exe inspect ai-access-gateway|ConvertFrom-Json)[0]
if($app.Config.Image -ne "ai-gateway-ready:$ReleaseName" -or $app.State.Health.Status -ne 'healthy'){throw 'Deploy and verify the retirement Gateway first.'}
$active=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -v ON_ERROR_STOP=1 -c "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed');"
if($LASTEXITCODE -ne 0 -or "$active".Trim() -ne '0'){throw 'GPU work is active; retirement deferred.'}
if((Get-FileHash -LiteralPath $compose -Algorithm SHA256).Hash.ToLowerInvariant() -ne $plan.source_sha256){throw 'Shared compose changed after inspection.'}
Copy-Item -LiteralPath $candidate -Destination $compose -Force
$images=@($containers|Where-Object Name -eq '/openwebui'|Select-Object -ExpandProperty Image -Unique)
foreach($container in $containers){& docker.exe update --restart=no $container.Id;if($LASTEXITCODE -ne 0){throw 'Could not disable retired container restart.'}}
foreach($name in @('openwebui-nginx','openwebui')){
 $container=$containers|Where-Object Name -eq "/$name"
 if(!$container){continue}
 & docker.exe stop --time 30 $container.Id
 if($LASTEXITCODE -ne 0){throw 'Could not stop retired container.'}
 & docker.exe rm $container.Id
 if($LASTEXITCODE -ne 0){throw 'Could not remove retired container.'}
}
if($volumeExists){& docker.exe volume rm $volume;if($LASTEXITCODE -ne 0){throw 'Could not remove OpenWebUI chat volume.'}}
foreach($id in $images){
 $users=@(& docker.exe ps -aq --filter "ancestor=$id")
 if($users.Count -eq 0){& docker.exe image rm $id;if($LASTEXITCODE -ne 0){throw 'Could not remove unused OpenWebUI image.'}}
}
foreach($name in @('openwebui.conf','openwebui.htpasswd','firewall-openwebui-result.json','.env')){
 $file=Join-Path $root $name
 if(!(Test-Path -LiteralPath $file)){continue}
 $resolved=(Resolve-Path -LiteralPath $file).Path
 if(!(Split-Path $resolved -Parent).Equals($root,[StringComparison]::OrdinalIgnoreCase) -or (Get-Item -LiteralPath $resolved).PSIsContainer){throw 'Refusing deletion outside the inspected proxy directory.'}
 Remove-Item -LiteralPath $resolved
}
& docker.exe compose --project-directory $root -f $compose config --quiet
if($LASTEXITCODE -ne 0){throw 'Retained ComfyUI proxy configuration is invalid.'}
[pscustomobject]@{removed_containers=@($containers.Name);removed_chat_volume=$volume;remaining_services=$plan.retained_services;ollama_untouched=$true;comfyui_untouched=$true;mining_untouched=$true}|ConvertTo-Json -Depth 3|Tee-Object -FilePath (Join-Path $release 'openwebui-removal.json')
