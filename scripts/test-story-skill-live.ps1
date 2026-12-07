param(
  [ValidateSet('gemma','qwen')][string]$Model,
  [ValidateSet('T02','T06','T08','T11a','T11b','T11c','T11d','T12a','T12b')][string]$Case,
  [ValidateSet('A1','B-v2','B-v2-r2','B-v2-r3')][string]$Arm,
  [switch]$DryRun,
  [switch]$Scripted,
  [switch]$WebSmoke,
  [switch]$WidenCompaction,
  [switch]$AdminProfile,
  [ValidateSet('1536','8192')][string]$CompactionBudget = '1536',
  [ValidateSet('6144','16384')][string]$GenerationBudget = '6144',
  [ValidatePattern('^(local/harness-story-m1:rc4-qa|sha256:[a-f0-9]{64})$')][string]$QaImage = 'local/harness-story-m1:rc4-qa'
)
$ErrorActionPreference = 'Stop'
if (-not $Model -or -not $Case -or -not $Arm) { throw 'Specify -Model, -Case and -Arm.' }
if ($WebSmoke -and ($DryRun -or $Scripted -or $Case -ne 'T12a' -or $Arm -eq 'A1')) { throw 'Web smoke requires T12a with the V2 skill.' }
if ($WidenCompaction -and ($WebSmoke -or $Case -notin @('T12a','T12b'))) { throw 'Widened compaction is only for SDK T12 cases.' }
if ($AdminProfile -and -not ($Scripted -or $WebSmoke)) { throw 'Admin profile composition tests must be offline.' }
if ($GenerationBudget -eq '16384' -and ($Case -notlike 'T11*' -or $Model -ne 'qwen')) { throw 'The 16384 generation cap is for the Qwen T11 control only.' }
$root = Split-Path $PSScriptRoot -Parent
$inbox = Join-Path $root 'artifacts/story-m1-inbox'
$runtime = Join-Path $root 'integrations/harness'
$name = 'codex-story-qa-' + ([Guid]::NewGuid().ToString('N').Substring(0,12))
$modelId = if ($Model -eq 'gemma') { 'huihui_ai/gemma-4-abliterated:31b' } else { 'huihui_ai/Qwen3.8-abliterated:27b-q6_K' }
$skillRoot = Join-Path $inbox $Arm
if (-not (Test-Path -LiteralPath $skillRoot -PathType Container)) { throw 'Verified skill source is missing.' }
$image = & docker inspect --format '{{.Config.Image}}' ai-gateway-harness
if ($LASTEXITCODE -ne 0 -or $image -ne 'sha256:518308115c2dd60ec7425831a95bbd4e8c004c92906bd31bef69d24f6ee5c194') {
  throw 'The audited Harness image is not running; verify compatibility before QA.'
}
$usesM1Build = $Case -in @('T12a','T12b')
if ($usesM1Build) {
  $image = & docker image inspect --format '{{.Id}}' $QaImage
  if ($LASTEXITCODE -ne 0 -or $image -notmatch '^sha256:[a-f0-9]{64}$') { throw 'Build the isolated Story M1 image first.' }
  $label = & docker image inspect --format '{{index .Config.Labels "ai-gateway.story-m1-opt-in"}}' $image
  $expectedLabel = if ($AdminProfile) {'admin-v2'} else {'qa-only'}
  if ($LASTEXITCODE -ne 0 -or $label -ne $expectedLabel) { throw 'Unexpected Story M1 image label.' }
}
$network = 'none'
$keys=@('HARNESS_MODELS','HARNESS_MODEL_URL','HARNESS_MODEL_KEY','HARNESS_TASK_RETENTION','STORY_QA_ISOLATED','STORY_QA_DRY_RUN','HARNESS_STORY_M1','HARNESS_WORKSPACE','DSH_HOME','STORY_QA_SCRIPTED','STORY_QA_COMPACTION_BUDGET','STORY_QA_WIDE_COMPACTION','STORY_QA_GENERATION_BUDGET')
$prior = @{}
foreach ($key in $keys) { $prior[$key] = [Environment]::GetEnvironmentVariable($key,'Process') }
try {
  if ($DryRun -or $Scripted -or $WebSmoke) {
    $env:HARNESS_MODELS = ConvertTo-Json -Compress -InputObject @(@{id=$modelId;name=$Model})
    $env:HARNESS_MODEL_URL = 'http://127.0.0.1:1/v1'
    $env:HARNESS_MODEL_KEY = 'offline-fixture'
  } else {
    $idle = Get-Content -Raw (Join-Path $runtime 'tools/idle-check.mjs')
    & docker exec ai-gateway-harness node --input-type=module -e $idle
    if ($LASTEXITCODE -ne 0) { throw 'Admin Harness is active or its idle status could not be confirmed. No model job was submitted.' }
    $tenantIdle = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");process.exit((await r.json()).running===0?0:2)}).catch(()=>process.exit(1))'
    & docker exec ai-gateway-harness-users node --input-type=module -e $tenantIdle
    if ($LASTEXITCODE -ne 0) { throw 'User Harness is active or its idle status could not be confirmed. No model job was submitted.' }
    $network = 'ai-access-gateway_harness-private'
    $values = & docker inspect ai-gateway-harness --format '{{json .Config.Env}}' | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Model transport configuration is unavailable.' }
    foreach ($key in $keys[0..2]) {
      $match = @($values | Where-Object { $_.StartsWith("$key=") })
      if ($match.Count -ne 1) { throw "Model transport setting is missing: $key" }
      [Environment]::SetEnvironmentVariable($key,$match[0].Substring($key.Length+1),'Process')
    }
    if ($env:HARNESS_MODEL_URL -ne 'http://gateway-harness:8090/internal/harness/v1') { throw 'Unexpected Gateway route.' }
  }
  $env:HARNESS_TASK_RETENTION = $(if ($WebSmoke) { 'false' } else { 'true' })
  $env:STORY_QA_ISOLATED = 'true'
  $env:STORY_QA_DRY_RUN = $(if ($DryRun) { 'true' } else { 'false' })
  $env:STORY_QA_SCRIPTED = $(if ($Scripted) { 'true' } else { 'false' })
  $env:STORY_QA_COMPACTION_BUDGET = $CompactionBudget
  $env:STORY_QA_WIDE_COMPACTION = $(if ($WidenCompaction) { 'true' } else { 'false' })
  $env:STORY_QA_GENERATION_BUDGET = $GenerationBudget
  $env:HARNESS_STORY_M1 = $(if ($usesM1Build -and $Arm -ne 'A1') { if ($AdminProfile) {'admin-v2'} else {'isolated-v2'} } else { 'off' })
  $env:HARNESS_WORKSPACE = '/workspace'
  $env:DSH_HOME = $(if ($AdminProfile) {'/data/dsh'} else {'/story-m1-qa/dsh'})
  $args = @('run','--rm','--name',$name,'--label','ai-gateway.story-qa=true','--network',$network,
    '--read-only','--cap-drop','ALL','--security-opt','no-new-privileges:true','--pids-limit','128',
    '--tmpfs','/workspace:rw,nosuid,nodev,size=32m,uid=1000,gid=1000',
    '--tmpfs','/story-m1-qa:rw,nosuid,nodev,size=64m,uid=1000,gid=1000',
    '--mount',"type=bind,source=$skillRoot,target=/qa-skills,readonly",
    '--mount',"type=bind,source=$(Join-Path $inbox 'fixtures-preserved/cases.json'),target=/qa-fixtures/cases.json,readonly",
    '--mount',"type=bind,source=$(Join-Path $runtime 'tools/story-skill-live.mjs'),target=/qa-tools/story-skill-live.mjs,readonly")
  foreach ($tool in @('task-lease.mjs','gpu-handoff.mjs','compaction-calls.mjs')) {
    $args += @('--mount',"type=bind,source=$(Join-Path $runtime "ui/$tool"),target=/qa-tools/$tool,readonly")
  }
  if ($usesM1Build) { $args += @('--mount',"type=bind,source=$(Join-Path $inbox 'fixtures-preserved/t12.json'),target=/qa-fixtures/t12.json,readonly") }
  if ($WidenCompaction) { $args += @('--mount',"type=bind,source=$(Join-Path $inbox 'fixtures-preserved/t12-background.md'),target=/qa-fixtures/t12-background.md,readonly") }
  foreach ($key in $keys) { $args += @('-e',$key) }
  if ($AdminProfile) { $args += @('--tmpfs','/data:rw,nosuid,nodev,size=128m,uid=1000,gid=1000') }
  if ($WebSmoke) {
    $args += @('--tmpfs','/tmp:rw,exec,nosuid,nodev,mode=1777,size=128m',
      '--mount',"type=bind,source=$(Join-Path $inbox 'A1/story-writing'),target=/qa-a1/story-writing,readonly",
      '--mount',"type=bind,source=$(Join-Path $runtime 'tools/story-m1-web-smoke.mjs'),target=/qa-tools/story-m1-web-smoke.mjs,readonly")
    & docker @args --entrypoint node $image /qa-tools/story-m1-web-smoke.mjs
  } else {
    $args += @('--tmpfs','/tmp:rw,nosuid,nodev,size=128m,uid=1000,gid=1000')
    & docker @args --entrypoint node $image /qa-tools/story-skill-live.mjs $Case $Arm $modelId
  }
  if ($LASTEXITCODE -ne 0) { throw "Isolated Story QA exited with $LASTEXITCODE." }
} finally {
  foreach ($key in $keys) { [Environment]::SetEnvironmentVariable($key,$prior[$key],'Process') }
}
