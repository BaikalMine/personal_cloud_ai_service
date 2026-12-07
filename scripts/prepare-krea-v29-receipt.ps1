$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$stage=Join-Path $repo 'artifacts/krea2-v29-20261110'
$record=Get-Content (Join-Path $stage 'recorded-checks/results.json') -Raw|ConvertFrom-Json -AsHashtable
foreach($command in $record.commands.Values){
 if($command.exit_code-ne0-or(Get-FileHash $command.log).Hash-ne$command.sha256){throw 'Verification log failed or changed'}
}
$go=@(Get-Content $record.commands.go.log|ForEach-Object{$_|ConvertFrom-Json -AsHashtable})
if(@($go|Where-Object{$_.Action-eq'fail'-or$_.Action-eq'skip'}).Count){throw 'Go suite failed or skipped a case'}
if(!@($go|Where-Object{$_.Action-eq'pass'-and$_.Test-eq'TestKreaProConditioningSwitchHasOnlySelectedModeInput'}).Count){throw 'Conditioning regression was not tested'}
$parity=Get-Content $record.commands.parity.log -Raw|ConvertFrom-Json -AsHashtable
if($parity.Count-ne9-or@($parity.Values|Where-Object{!$_.equal}).Count){throw 'Cross-language parity failed'}
$schema=@(Get-Content (Join-Path $stage 'service-stage-validation.json') -Raw|ConvertFrom-Json)
if($schema.Count-ne32-or@($schema|Where-Object{!$_.valid}).Count){throw 'CPU schema matrix failed'}
$unit=Get-Content $record.commands['krea-ultra'].log -Raw
if($unit-notmatch'Ran 64 tests'-or$unit-notmatch'(?m)^OK\s*$'){throw 'Final Linux service suite missing'}
foreach($name in @('harness','harness-users')){
 $tap=Get-Content $record.commands[$name].log -Raw
 if($tap-notmatch'(?m)^# fail 0\s*$'-or$tap-notmatch'(?m)^# pass [1-9][0-9]*\s*$'){throw "Harness tests failed: $name"}
}
$js=Get-Content $record.commands.javascript.log -Raw
if($js-notmatch'(?m)(#|ℹ) fail 0\s*$'){throw 'JavaScript test report failed'}
$live=Join-Path $stage 'live'
$jobs=@(Get-ChildItem $live -Filter '*.json'|Where-Object{$_.BaseName-match'^[a-f0-9-]{36}$'}|ForEach-Object{Get-Content $_.FullName -Raw|ConvertFrom-Json -AsHashtable})
$successful=@($jobs|Where-Object{$_.state-eq'completed'-and$_.outputs.Count-gt0})
if(!@($successful|Where-Object{$_.id-eq'447f9c68-4585-4d44-b006-9c1108641727'}).Count){throw 'Exact r4 broker live test missing'}
foreach($name in @('tool-output','tool-output-users')){
 $tool=Get-Content (Join-Path $live "$name/tool-receipt.json") -Raw|ConvertFrom-Json -AsHashtable
 if(!$tool.passed-or$tool.job.state-ne'completed'-or!$tool.job.automatically_presented-or$tool.questions-ne1){throw "Real tool test failed: $name"}
 foreach($file in $tool.job.files){
  $local=Join-Path (Join-Path $live $name) $file.path.Substring('/probe-output/'.Length)
  $bytes=[IO.File]::ReadAllBytes($local)
  if($bytes.Length-lt24-or[Convert]::ToHexString($bytes[0..7])-ne'89504E470D0A1A0A'){throw 'Missing generated PNG'}
 }
}
$build=Get-Content (Join-Path $repo 'artifacts/production-release-20261110-krea-v29-r4/build.json') -Raw|ConvertFrom-Json -AsHashtable
if(@($build.changed_files|Where-Object{$_.path-like'internal/database/*'}).Count){throw 'Rollback requires a database migration review'}
$pins=Get-Content (Join-Path $stage 'deployment-hash-report.json') -Raw|ConvertFrom-Json -AsHashtable
if(!$pins.pinned){throw 'Final source/image audit is not pinned'}
foreach($name in $record.images.Keys){
 $image=$record.images[$name]
 if($image.id-ne$pins.candidate_images[$name].id-or$image.tag-ne$pins.candidate_images[$name].tag){throw "Image audit/test mismatch: $name"}
 $actual=(& docker.exe image inspect --format '{{.Id}}' $image.tag).Trim()
 if($LASTEXITCODE-ne0-or$actual-ne$image.id){throw "Tested image changed: $name"}
 $null=& docker.exe image inspect $pins.baseline_images[$name].id
 if($LASTEXITCODE-ne0){throw 'Rollback image missing'}
}
$counts=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
if($LASTEXITCODE-ne0-or$counts.Trim()-ne'0'){throw 'GPU release is not confirmed'}
$queue=Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
if($queue.queue_running.Count-or$queue.queue_pending.Count){throw 'ComfyUI queue is not idle'}
$container=(& docker.exe inspect ai-access-gateway|ConvertFrom-Json)[0]
$envs=@{};foreach($entry in $container.Config.Env){$key,$value=$entry.Split('=',2);$envs[$key]=$value}
$url=$envs.MINING_AGENT_URL-replace'host.docker.internal','127.0.0.1'
$mining=Invoke-RestMethod "$url/v1/state?process_name=SRBMiner-MULTI.exe" -Headers @{Authorization="Bearer $($envs.MINING_AGENT_TOKEN)"} -TimeoutSec 10
if(!$mining.available-or!$mining.running){throw 'Mining recovery not confirmed'}
$backup='C:/Work/ComfyUI/gateway-backups/v29-20261110-061725'
if(!(Test-Path (Join-Path $backup 'core.bundle'))){throw 'ComfyUI rollback bundle missing'}
$checks=@{
 linux_unit=($record.commands['krea-ultra'].exit_code-eq0)
 go_python_parity=($parity.Count-eq9)
 cpu_schema_matrix=($schema.Count-eq32)
 gpu_vosr=(@($successful|Where-Object{$_.parameters.active_blocks.id-contains'4046'}).Count-gt0)
 gpu_relay_2x=(@($successful|Where-Object{$_.parameters.active_blocks.id-contains'4150'-and$_.outputs[0].width-eq1024}).Count-gt0)
 gpu_relay_4x=(@($successful|Where-Object{$_.parameters.active_blocks.id-contains'4150'-and$_.outputs[0].width-eq2048}).Count-gt0)
 admin_tool=($record.commands.harness.exit_code-eq0)
 users_tool=($record.commands['harness-users'].exit_code-eq0)
 gpu_release=($counts.Trim()-eq'0'-and$mining.running)
 reference_bypass=(@($go|Where-Object{$_.Action-eq'pass'-and$_.Test-eq'TestKreaProConditioningSwitchHasOnlySelectedModeInput'}).Count-gt0)
 rollback_compatible=($build.baseline-eq'20261106-lora-catalog-r1'-and(Test-Path (Join-Path $backup 'core.bundle')))
}
if(@($checks.Values|Where-Object{$_-ne$true}).Count){throw 'One or more derived release checks failed'}
$receipt=@{release=$pins.release;images=$record.images;checks=$checks;live_tests=@{passed=($successful.Count-ge6);completed_at=[DateTime]::UtcNow.ToString('o');accepted_jobs=@($successful|ForEach-Object{@{id=$_.id;elapsed_seconds=$_.elapsed_seconds;outputs=$_.outputs}});exact_r4_broker_job='447f9c68-4585-4d44-b006-9c1108641727'};evidence=@{commands=$record.commands;cpu_matrix_sha256=(Get-FileHash (Join-Path $stage 'service-stage-validation.json')).Hash;gateway_build_sha256=(Get-FileHash (Join-Path $repo 'artifacts/production-release-20261110-krea-v29-r4/build.json')).Hash;mining_recovered=$mining.running};deployment_window=@{expires_at=[DateTime]::UtcNow.AddMinutes(50).ToString('o')}}
$mergePath=Join-Path $stage 'reviewed-source-merge.json'
if(Test-Path $mergePath){$receipt.source_merge=Get-Content $mergePath -Raw|ConvertFrom-Json -AsHashtable}
$receipt|ConvertTo-Json -Depth 35|Set-Content (Join-Path $stage 'live-test-receipt.json')
'Evidence-derived release receipt prepared; deployment not performed.'
