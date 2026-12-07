param([ValidateSet('QA','Candidate','Baseline')][string]$Mode = 'QA', [switch]$Recreate)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = Join-Path (Split-Path $repo -Parent) 'Story Writing 2.0 QA'
$workspace = Join-Path $root 'Stories'
$skill = Join-Path $root 'Skill/story-writing-v2'
$inbox = Join-Path $repo 'artifacts/story-m1-inbox'
$source = Join-Path $inbox 'B-v2-r3/story-writing-v2'
$container = 'ai-gateway-harness-story-m1-local'
$volume = 'ai-gateway-story-m1-local-profile'
$network = 'ai-access-gateway_harness-private'
$localNetwork = 'ai-gateway-story-m1-local-web'
$tag = 'local/harness-story-m1:rc4-qa-scoped'
$image = 'sha256:bdc5b6aeae8c2ec96444ea81ad52bb962d4c4f49b3406eb276c375fb2cdec6cb'
$dshHome = '/story-m1-qa/dsh'
$flag = 'isolated-v2'
if ($Mode -eq 'Candidate') {
  $tag = 'local/harness-story-m1:admin-v2-candidate'
  $image = 'sha256:3748402f08e5159076b0ba0e40773cf3c5f5ab4aa1e5d2a2892011803281314d'
  $dshHome = '/data/dsh'
  $flag = 'admin-v2'
} elseif ($Mode -eq 'Baseline') {
  $tag = 'local/harness-chat-memory-neighbors:qa'
  $image = 'sha256:518308115c2dd60ec7425831a95bbd4e8c004c92906bd31bef69d24f6ee5c194'
  $dshHome = '/data/dsh'
  $flag = 'off'
}
$skillSha = '0d6983a7012136dcb459ec3686b6b526feb0be40a1040fca83e70dc06106d45f'
$modelId = 'huihui_ai/gemma-4-abliterated:31b'
$port = 3190
$origin = "http://127.0.0.1:$port"

function Assert-SkillTree($directory) {
  $manifest = Get-Content -LiteralPath (Join-Path $inbox 'B-preserved-transfer.json') -Raw -Encoding utf8 | ConvertFrom-Json -AsHashtable
  $files = @(Get-ChildItem -LiteralPath $directory -Recurse -File -Force)
  if ($files.Count -ne 19 -or $manifest.source_sha256.Count -ne 19) { throw 'Wrong R3 file count.' }
  if (@($files | Where-Object { $_.Attributes -band [IO.FileAttributes]::ReparsePoint }).Count) { throw 'Unexpected R3 file link.' }
  $originals = 0
  foreach ($name in $manifest.source_sha256.Keys) {
    if ($name -cnotmatch '^story-writing/[A-Za-z0-9./_-]+$' -or $name.Split('/') -contains '..') { throw 'Invalid R3 manifest path.' }
    $rel = $name.Substring('story-writing/'.Length)
    $expected = if ($rel -ceq 'SKILL.md') { $skillSha } elseif ($manifest.updates.Contains($name)) {
      [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($manifest.updates[$name]))).ToLowerInvariant()
    } else { $manifest.source_sha256[$name] }
    if ((Get-FileHash -LiteralPath (Join-Path $directory $rel)).Hash.ToLowerInvariant() -cne $expected) { throw "R3 hash mismatch: $rel" }
    if ($rel.StartsWith('assets/source-original/')) { $originals++ }
  }
  if ($originals -ne 6) { throw 'Wrong R3 originals count.' }
}

$pinned = & docker image inspect --format '{{.Id}}' $tag
if ($LASTEXITCODE -ne 0 -or $pinned -cne $image) { throw 'The verified local M1 image is unavailable.' }
Assert-SkillTree $source
New-Item -ItemType Directory -Path $workspace,(Split-Path $skill -Parent) -Force | Out-Null
if (-not (Test-Path -LiteralPath $skill)) { Copy-Item -LiteralPath $source -Destination $skill -Recurse }
Assert-SkillTree $skill

$existing = & docker container inspect --format '{{.Image}}|{{index .Config.Labels "ai-gateway.story-m1-profile"}}' $container 2>$null
$exists = $LASTEXITCODE -eq 0
if ($exists -and $Recreate) {
  if ($existing -cnotmatch '^sha256:[a-f0-9]{64}\|local-only$') { throw 'The reserved test container name is already in use.' }
  & docker stop --time 10 $container | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not stop the Story QA container.' }
  & docker rm $container | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not replace the Story QA container.' }
  $exists = $false
}
if ($exists) {
  if ($existing -cne "$image|local-only") { throw 'Use -Recreate to change the Story QA image.' }
  & docker start $container | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not start the Story QA container.' }
} else {
  $probe = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,$port)
  try { $probe.Start() } finally { $probe.Stop() }
  $netLabel = & docker network inspect --format '{{index .Labels "ai-gateway.story-m1-profile"}}|{{index .Options "com.docker.network.bridge.enable_ip_masquerade"}}' $localNetwork 2>$null
  if ($LASTEXITCODE -ne 0) {
    & docker network create --driver bridge --opt 'com.docker.network.bridge.enable_ip_masquerade=false' --opt 'com.docker.network.bridge.enable_icc=false' --label 'ai-gateway.story-m1-profile=local-only' $localNetwork | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Could not create the Story QA local web network.' }
  } elseif ($netLabel -cne 'local-only|false') { throw 'The reserved local web network name is already in use.' }
  $networkIpam = & docker network inspect --format '{{json .IPAM.Config}}' $localNetwork | ConvertFrom-Json
  $ipv4 = @($networkIpam | Where-Object { $_.Gateway -match '^\d+\.\d+\.\d+\.1$' -and [int]$_.Subnet.Split('/')[1] -le 28 })
  if ($LASTEXITCODE -ne 0 -or $ipv4.Count -ne 1) { throw 'Unexpected address range for the dedicated local web network.' }
  $bindIp = $ipv4[0].Gateway -replace '\.1$','.12'
  $volumeLabel = & docker volume inspect --format '{{index .Labels "ai-gateway.story-m1-profile"}}' $volume 2>$null
  if ($LASTEXITCODE -ne 0) {
    & docker volume create --label 'ai-gateway.story-m1-profile=local-only' $volume | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Could not create the Story QA profile volume.' }
  } elseif ($volumeLabel -ne 'local-only') { throw 'The reserved volume name is already in use.' }
  $profileMount = "type=volume,source=$volume,target=$dshHome"
  $setup = 'mkdir -p "$1/skills/story-writing-v2"; chmod 700 "$1"; chown 1000:1000 "$1/skills/story-writing-v2" "$1/skills" "$1"'
  & docker run --rm --network none --read-only --user '0:0' --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --cap-add FOWNER --mount $profileMount --entrypoint /bin/sh $image -ec $setup -- $dshHome
  if ($LASTEXITCODE -ne 0) { throw 'Could not initialize the Story QA volume.' }
  $transport = & docker inspect --format '{{json .Config.Env}}' ai-gateway-harness | ConvertFrom-Json
  if ($LASTEXITCODE -ne 0) { throw 'The authorized Gateway route is unavailable.' }
  function Read-HarnessSetting($name) {
    $found = @($transport | Where-Object { $_.StartsWith("$name=") })
    if ($found.Count -ne 1) { throw "Missing Gateway setting: $name" }
    $found[0].Substring($name.Length + 1)
  }
  $route = Read-HarnessSetting 'HARNESS_MODEL_URL'
  if ($route -cne 'http://gateway-harness:8090/internal/harness/v1') { throw 'Unexpected Gateway route.' }
  $models = @(ConvertFrom-Json (Read-HarnessSetting 'HARNESS_MODELS') | Where-Object { $_.id -ceq $modelId })
  if ($models.Count -ne 1) { throw 'Gemma 31B is unavailable in the authorized Gateway catalog.' }
  $private = @{ HARNESS_BOOTSTRAP_KEY = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant();
    HARNESS_MODEL_KEY = (Read-HarnessSetting 'HARNESS_MODEL_KEY'); HARNESS_MODELS = (ConvertTo-Json -InputObject $models -Depth 20 -Compress) }
  $previous = @{}
  try {
    foreach ($name in $private.Keys) {
      $previous[$name] = [Environment]::GetEnvironmentVariable($name,'Process')
      [Environment]::SetEnvironmentVariable($name,$private[$name],'Process')
    }
    $arguments = @('run','--detach','--name',$container,'--label','ai-gateway.story-m1-profile=local-only','--init',
      '--network',$localNetwork,'--ip',$bindIp,'--publish',"127.0.0.1:${port}:3080",'--user','1000:1000','--read-only','--cap-drop','ALL',
      '--security-opt','no-new-privileges:true','--pids-limit','128','--memory','2g','--cpus','2','--restart','unless-stopped',
      '--log-opt','max-size=10m','--log-opt','max-file=3','--tmpfs','/tmp:rw,exec,nosuid,nodev,size=256m,uid=1000,gid=1000',
      '--mount',$profileMount,'--mount',"type=bind,source=$workspace,target=/workspace",
      '-e',"DSH_HOME=$dshHome",'-e','HARNESS_WORKSPACE=/workspace','-e',"HARNESS_STORY_M1=$flag",
      '-e',"HARNESS_PUBLIC_URL=$origin/",'-e',"HARNESS_BIND_HOST=$bindIp",'-e',"HARNESS_MODEL_URL=$route",'-e','HARNESS_TASK_RETENTION=true',
      '-e','HARNESS_PYTHON_ENV=false','-e','HARNESS_PRIVATE_DIAGNOSTICS=false')
    if ($dshHome -ne '/data/dsh') { $arguments += @('--tmpfs','/data:rw,noexec,nosuid,nodev,size=64m,uid=1000,gid=1000') }
    if ($Mode -ne 'Baseline') { $arguments += @('--mount',"type=bind,source=$skill,target=$dshHome/skills/story-writing-v2,readonly") }
    foreach ($name in $private.Keys) { $arguments += @('-e',$name) }
    & docker @arguments $image | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Story QA container could not be created.' }
    & docker network connect $network $container | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Story QA container could not join the authorized Gateway network.' }
  } finally {
    foreach ($name in $previous.Keys) { [Environment]::SetEnvironmentVariable($name,$previous[$name],'Process') }
  }
}

$check = 'fetch(`http://${process.env.HARNESS_BIND_HOST}:3082/healthz`,{signal:AbortSignal.timeout(1500)}).then(r=>process.exit(r.ok?0:1),()=>process.exit(1))'
for ($attempt = 1; $attempt -le 20; $attempt++) {
  & docker exec $container node -e $check 2>$null
  if ($LASTEXITCODE -eq 0) {
    try {
      $web = Invoke-WebRequest -Uri "$origin/" -TimeoutSec 2 -SkipHttpErrorCheck -MaximumRedirection 0
      if ($web.StatusCode -ge 200 -and $web.StatusCode -lt 500) {
        [pscustomobject]@{ url="$origin/"; container=$container; profileVolume=$volume; workspace=$workspace; model=$modelId; image=$image; mode=$Mode; skillMounted=($Mode -ne 'Baseline') } | ConvertTo-Json -Compress
        exit 0
      }
    } catch { }
  }
  Start-Sleep -Seconds 1
}
throw 'Story QA profile did not become ready; inspect only the test container logs.'
