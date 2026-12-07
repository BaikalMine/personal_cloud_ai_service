param([string]$Image = 'ai-gateway-harness:0.2.1-rc.5-build-r1')
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$name = 'codex-harness-rc5-live-probe'
$network = 'ai-access-gateway_harness-private'
$existing = @(& docker ps -aq --filter "name=^/$name$")
if ($LASTEXITCODE -ne 0 -or $existing.Count -ne 0) { throw 'Probe container already exists or cannot be checked.' }
$sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
$active = & docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if ($LASTEXITCODE -ne 0 -or "$active".Trim() -ne '0') { throw 'Gateway has active or unconfirmed GPU work.' }
$idle = Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
& docker exec ai-gateway-harness node --input-type=module -e $idle
if ($LASTEXITCODE -ne 0) { throw 'Admin Harness is not idle.' }
$envList = & docker inspect ai-gateway-harness --format '{{json .Config.Env}}' | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw 'Cannot read Harness environment.' }
$required = @('HARNESS_MODELS','HARNESS_MODEL_KEY','HARNESS_MODEL_URL','HARNESS_ULTRA_KEY','HARNESS_ULTRA_URL','HARNESS_TASK_RETENTION')
$envArgs = @()
foreach ($key in $required) {
  $matches = @($envList | Where-Object { $_.StartsWith("$key=") })
  if ($matches.Count -ne 1) { throw "Missing or duplicate setting $key" }
  $value = $matches[0].Substring($key.Length + 1)
  [Environment]::SetEnvironmentVariable($key, $value, 'Process')
  $envArgs += @('-e', $key)
}
$script = Join-Path $repo 'scripts/verify-harness-image-delivery.mjs'
& docker run --rm --name $name --label 'ai-gateway.rc5-live-probe=true' --network $network --read-only --cap-drop ALL --security-opt no-new-privileges:true --pids-limit 512 --memory 4g --tmpfs '/tmp:rw,exec,nosuid,nodev,size=1g,uid=1000,gid=1000' --tmpfs '/workspace:rw,exec,nosuid,nodev,size=2g,uid=1000,gid=1000' --tmpfs '/data:rw,nosuid,nodev,size=256m,uid=1000,gid=1000' --mount "type=bind,source=$script,target=/tmp/rc5-live-probe.mjs,readonly" @envArgs --entrypoint node $Image /tmp/rc5-live-probe.mjs
if ($LASTEXITCODE -ne 0) { throw 'Live Harness GPU and image delivery probe failed.' }
