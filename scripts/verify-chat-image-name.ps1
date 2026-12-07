$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$dir=Join-Path $repo 'artifacts/harness-image-names-20261110'
& (Join-Path $repo 'scripts/update-comfy-v29.ps1')
$unit=Get-Content (Join-Path $dir 'unit-results.json') -Raw|ConvertFrom-Json -AsHashtable -DateKind String
foreach($image in $unit.images.Values){
 if($image.exit_code-ne0-or(Get-FileHash $image.log).Hash-ine$image.log_sha256){throw 'Unit test evidence changed'}
 $actual=(& docker.exe image inspect --format '{{.Id}}' $image.tag).Trim()
 if($LASTEXITCODE-ne0-or$actual-ne$image.id){throw 'Tested candidate image changed'}
}
$null=New-Item -ItemType Directory -Force (Join-Path $dir 'service-chat'),(Join-Path $dir 'workspace-chat')
$u=(& docker.exe inspect ai-gateway-harness-ultra|ConvertFrom-Json)[0]
$envs=@{};foreach($entry in $u.Config.Env){$key,$value=$entry.Split('=',2);$envs[$key]=$value}
$null=& docker.exe network create image-names-chat-test
if($LASTEXITCODE-ne0){throw 'Test network creation failed'}
$null=& docker.exe run -d --name image-names-chat-test-ultra --network ai-access-gateway_harness-private -e "ULTRA_API_KEY=$($envs.ULTRA_API_KEY)" -e "ULTRA_BROKER_KEY=$($envs.ULTRA_BROKER_KEY)" -e "ULTRA_BROKER_URL=$($envs.ULTRA_BROKER_URL)" -v "$dir/service-chat:/data" $unit.images['krea-ultra'].id
if($LASTEXITCODE-ne0){throw 'Test service start failed'}
$null=& docker.exe network connect --alias krea-ultra image-names-chat-test image-names-chat-test-ultra
if($LASTEXITCODE-ne0){throw 'Test network alias failed'}
$h=(& docker.exe inspect ai-gateway-harness|ConvertFrom-Json)[0]
$key=@($h.Config.Env|Where-Object{$_-like'HARNESS_ULTRA_KEY=*'})
$log=Join-Path $dir 'chat-title-command.log'
$output=& docker.exe run --rm --name image-names-chat-tool-probe --network image-names-chat-test --no-healthcheck -e $key[0] -e HARNESS_ULTRA_URL=http://krea-ultra:8097 -e HARNESS_TASK_RETENTION=false -e DSH_HOME=/tmp/image-names-chat-probe -e 'IMAGE_CHAT_TITLE=Test Chat Studio' -v "$dir/workspace-chat:/probe-output" -v "$repo/scripts/verify-krea-v29-harness-tool.mjs:/probe.mjs:ro" --entrypoint node $unit.images.harness.id /probe.mjs 2>&1
$code=$LASTEXITCODE
$output|ForEach-Object{"$_"}|Set-Content $log
if($code-ne0){throw 'Real chat-title probe failed; preserve test service for reconciliation and inspect its technical test log'}
$probe=Get-Content (Join-Path $dir 'workspace-chat/tool-receipt.json') -Raw|ConvertFrom-Json -AsHashtable -DateKind String
if(!$probe.passed-or$probe.naming_source-ne'session-title'-or!$probe.retrieval_reused_path-or$probe.job.parameters.output_name-cne$probe.expected_title_stem){throw 'Named PNG persistence/retrieval failed'}
$proof=@{naming_source=$probe.naming_source;expected_title_stem=$probe.expected_title_stem;actualjob=$probe.job;retrieval_reused_path=$probe.retrieval_reused_path;images=$unit.images;command=@{exit_code=$code;log=$log;log_sha256=(Get-FileHash $log).Hash}}
$proofPath=Join-Path $dir 'chat-title-probe.json'
$proof|ConvertTo-Json -Depth 35|Set-Content $proofPath
$receipt=@{release='20261110-image-names-r2';images=$unit.images;unit_results_sha256=(Get-FileHash (Join-Path $dir 'unit-results.json')).Hash;smoke=@{exit_code=$code;log=$proofPath;log_sha256=(Get-FileHash $proofPath).Hash};deployment_window=@{expires_at=[DateTime]::UtcNow.AddMinutes(50).ToString('o')}}
$receipt|ConvertTo-Json -Depth 15|Set-Content (Join-Path $dir 'test-receipt.json')
$null=& docker.exe stop image-names-chat-test-ultra
if($LASTEXITCODE-ne0){throw 'Test service did not stop'}
$null=& docker.exe rm image-names-chat-test-ultra
$null=& docker.exe network rm image-names-chat-test
@{job=$probe.job.id;file=$probe.job.files[0].file_name;retrieval_reused_path=$probe.retrieval_reused_path}|ConvertTo-Json
