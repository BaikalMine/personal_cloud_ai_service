param([Parameter(Mandatory)][string]$Snapshot,[switch]$Rollback)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$comfy = 'C:/Work/ComfyUI'
$release = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124/production-release-stage-progress-r1'
$override = Join-Path $root 'docker-compose.override.yml'
$backupPath = (Resolve-Path -LiteralPath (Join-Path $root 'backups')).Path.TrimEnd('\') + '\'
$backup = (Resolve-Path -LiteralPath $Snapshot).Path
if (!$backup.StartsWith($backupPath, [StringComparison]::OrdinalIgnoreCase)) { throw 'Unexpected snapshot location.' }
$snapshotRecord = Get-Content -LiteralPath (Join-Path $backup 'snapshot.json') -Raw | ConvertFrom-Json -AsHashtable
$candidate = Get-Content -LiteralPath (Join-Path $release 'release.json') -Raw | ConvertFrom-Json -AsHashtable
$oldOverride = Join-Path $backup 'docker-compose.override.yml'
$envFile = Join-Path $backup 'stage-progress.env'
$nativeName = 'gateway_generation_progress'
$nodes = (Resolve-Path -LiteralPath (Join-Path $comfy 'custom_nodes')).Path
$nativeBackups = (Resolve-Path -LiteralPath (Join-Path $comfy 'gateway-backups')).Path
if ($nodes -ine 'C:\Work\ComfyUI\custom_nodes' -or $nativeBackups -ine 'C:\Work\ComfyUI\gateway-backups') { throw 'Unexpected ComfyUI directories.' }
$target = Join-Path $nodes $nativeName
$staging = Join-Path $nativeBackups ((Split-Path $backup -Leaf) + '-observer')
$removed = Join-Path $nativeBackups ((Split-Path $backup -Leaf) + '-observer-rollback')

function Docker([string[]]$arguments) {
    $output = & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
    return $output
}

function Assert-Idle([switch]$SkipComfy) {
    $sql = @'
SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))
     + (SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')
     + (SELECT count(*) FROM quick_generation_mining_leases)
     + (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))
     + (SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))
     + (SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))
     + (SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));
'@
    $busy = Docker @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$sql)
    if ($busy.Trim() -ne '0') { throw 'Gateway work is active; no service restart.' }
    if (!$SkipComfy) {
        $queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 5
        if ($queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'ComfyUI work is active; no service restart.' }
    }
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
    $userCheck = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
    $null = Docker @('exec','ai-gateway-harness-users','node','-e',$userCheck)
}

$agent = Get-Content -LiteralPath 'C:/ProgramData/AI-Update-Agent/config.json' -Raw | ConvertFrom-Json
if ([IO.Path]::GetFullPath($agent.comfyui.working_directory).TrimEnd('\') -ine 'C:\Work\ComfyUI') { throw 'The update agent points to another ComfyUI.' }
$agentEndpoint = "http://127.0.0.1:$([int]($agent.listen_address.Split(':')[-1]))/v1/comfy-runtime"
$agentHeaders = @{ Authorization="Bearer $($agent.token)" }
function Get-ComfyRuntime { Invoke-RestMethod $agentEndpoint -Headers $agentHeaders -TimeoutSec 8 }
function Restart-Comfy([switch]$Recovery) {
    $runtime = Get-ComfyRuntime
    if (!$Recovery -and (!$runtime.ready -or !$runtime.running)) { throw 'ComfyUI is not ready for managed restart.' }
    $action = if (!$runtime.running -and $Recovery) { 'start' } else { 'restart' }
    $request = @{id=[guid]::NewGuid().ToString('N');action=$action;version=$runtime.version;force=$false;expires_at=[DateTime]::UtcNow.AddSeconds(20).ToString('o')} | ConvertTo-Json -Compress
    $result = Invoke-RestMethod $agentEndpoint -Method Post -Headers $agentHeaders -ContentType 'application/json' -Body $request -TimeoutSec 35
    if ($result.receipt.code -ne 'command_completed') { throw 'The update agent did not confirm the ComfyUI command.' }
    $until = [DateTimeOffset]::UtcNow.AddMinutes(3)
    do {
        $result = Get-ComfyRuntime
        if ($result.running -and $result.ready) { return }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $until)
    throw 'ComfyUI did not become ready.'
}

function Set-Override([byte[]]$bytes) {
    $temp = Join-Path $root ('stage-progress-' + [guid]::NewGuid().ToString('N') + '.tmp')
    try {
        [IO.File]::WriteAllBytes($temp,$bytes)
        [IO.File]::Replace($temp,$override,[NullString]::Value)
    } finally {
        if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
    }
}
function Restart-Gateway([string]$image) {
    $null = Docker @('compose','--project-directory',$root,'config','-q')
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--no-build','--pull','never','app')
    $until = [DateTimeOffset]::UtcNow.AddSeconds(110)
    do {
        if ((Docker @('inspect','--format','{{.Image}} {{.State.Health.Status}}','ai-access-gateway')) -ceq "$image healthy") {
            try {
                if ((Invoke-WebRequest 'http://127.0.0.1:8090/healthz' -TimeoutSec 4).StatusCode -eq 200) { return }
            } catch {}
        }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $until)
    throw 'Gateway did not become healthy on the expected image.'
}

function Remove-ObserverFromComfy {
    if ((Resolve-Path -LiteralPath $target).Path -ine (Join-Path $nodes $nativeName) -or (Test-Path -LiteralPath $removed)) {
        throw 'Unexpected observer path; refusing to move it.'
    }
    Move-Item -LiteralPath $target -Destination $removed
}

if (!$candidate.linux_tests -or $snapshotRecord.image -cne $candidate.previous_id -or $candidate.id -notmatch '^sha256:[a-f0-9]{64}$' -or
    (Get-FileHash -LiteralPath $oldOverride).Hash -ine $snapshotRecord.sha256.'docker-compose.override.yml' -or
    (Docker @('image','inspect','--format','{{.Id}}',$snapshotRecord.image)).Trim() -cne $snapshotRecord.image -or
    (Docker @('image','inspect','--format','{{.Id}}',$candidate.image)).Trim() -cne $candidate.id -or
    (Get-FileHash -LiteralPath (Join-Path $release 'image/gateway')).Hash -ine $candidate.binary_sha256) { throw 'Invalid release or snapshot.' }
$current = (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim()
if ($Rollback) {
    if ($current -cne $candidate.id -or !(Test-Path -LiteralPath $target -PathType Container)) { throw 'This deployment is not currently installed.' }
    Assert-Idle
    Set-Override ([IO.File]::ReadAllBytes($oldOverride))
    Restart-Gateway $snapshotRecord.image
    Assert-Idle
    Remove-ObserverFromComfy
    Restart-Comfy
    'Previous Gateway image and ComfyUI extensions restored.'
    return
}
if ($current -cne $snapshotRecord.image -or @($target,$staging,$removed,$envFile | Where-Object { Test-Path -LiteralPath $_ }).Count) { throw 'Production or observer paths changed since preparation.' }
foreach ($file in @('.env','docker-compose.yml','docker-compose.override.yml')) {
    if ((Get-FileHash -LiteralPath (Join-Path $root $file)).Hash -ine $snapshotRecord.sha256[$file]) { throw "Production config changed: $file." }
}
$cfg = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json -AsHashtable
if ($cfg.services.app.image -cne $current -or $cfg.services.app.Contains('env_file')) { throw 'Unexpected existing app override.' }
foreach ($file in @('__init__.py','generation_progress.py')) {
    if ((Get-FileHash -LiteralPath (Join-Path $release "native/$file")).Hash -ine $candidate.native_sha256[$file]) { throw 'Observer source checksum mismatch.' }
}

function MinerIdentity {
    @(Get-Process -Name 'SRBMiner-MULTI' -ErrorAction SilentlyContinue | Sort-Object Id | ForEach-Object { "$($_.Id):$($_.StartTime.ToFileTimeUtc())" }) -join ','
}
$miner = MinerIdentity
$critical = @('ai-gateway-harness','ai-gateway-harness-users','ai-gateway-postgres')
$criticalBefore = @(Docker (@('inspect','--format','{{.Id}} {{.State.StartedAt}}') + $critical))
Assert-Idle
$nativeMoved = $false
$comfyTouched = $false
$gatewayTouched = $false
try {
    $token = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    New-Item -ItemType Directory -Path $staging | Out-Null
    Copy-Item -LiteralPath (Join-Path $release 'native/__init__.py'),(Join-Path $release 'native/generation_progress.py') -Destination $staging
    $tokenFile = Join-Path $staging 'progress.key'
    New-Item -ItemType File -Path $tokenFile,$envFile | Out-Null
    $privateAcl = Get-Acl -LiteralPath (Join-Path $root '.env')
    Set-Acl -LiteralPath $tokenFile -AclObject $privateAcl
    Set-Acl -LiteralPath $envFile -AclObject $privateAcl
    [IO.File]::WriteAllText($tokenFile, "$token`n")
    [IO.File]::WriteAllText($envFile, "COMFYUI_GENERATION_PROGRESS_TOKEN=$token`n")
    Move-Item -LiteralPath $staging -Destination $target
    $nativeMoved = $true
    Assert-Idle
    $comfyTouched = $true
    Restart-Comfy
    $url = 'http://127.0.0.1:8188/ai-gateway/generation/progress?prompt_id=abcdef01'
    $open = Invoke-WebRequest $url -TimeoutSec 8 -SkipHttpErrorCheck
    $private = Invoke-WebRequest $url -TimeoutSec 8 -Headers @{'X-AI-Gateway-Progress-Key'=$token}
    $privateBody = if ($private.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($private.Content) } else { [string]$private.Content }
    if ($open.StatusCode -ne 404 -or $private.StatusCode -ne 200 -or $privateBody.Trim() -ne 'null') {
        throw 'ComfyUI telemetry observer did not pass the private route smoke test.'
    }
    'ComfyUI ready; only the authenticated telemetry route is available.'
    Assert-Idle
    $cfg.services.app.image = $candidate.id
    $cfg.services.app.env_file = @($envFile.Replace('\','/'))
    $next = [Text.UTF8Encoding]::new($false).GetBytes(($cfg | ConvertTo-Json -Depth 100))
    Set-Override $next
    $gatewayTouched = $true
    Restart-Gateway $candidate.id
    $asset = Invoke-WebRequest 'http://127.0.0.1:8090/static/generate.js' -TimeoutSec 8
    $body = if ($asset.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($asset.Content) } else { [string]$asset.Content }
    if (!$body.Contains('milliseconds_per_step') -or !$body.Contains('stage_progress')) { throw 'Gateway served an unexpected generation client.' }
    $probe = @'
set +x
basic=$(printf '%s:%s' "$COMFYUI_UPSTREAM_USERNAME" "$COMFYUI_UPSTREAM_PASSWORD" | base64 | tr -d '\r\n')
test "$(wget -T 5 -q -O - --header "Authorization: Basic $basic" --header "X-AI-Gateway-Progress-Key: $COMFYUI_GENERATION_PROGRESS_TOKEN" "${COMFYUI_UPSTREAM%/}/ai-gateway/generation/progress?prompt_id=abcdef01")" = null
'@
    $null = Docker @('exec','ai-access-gateway','sh','-euc',$probe)
} catch {
    $errorBeforeRollback = $_
    if ($gatewayTouched -or $nativeMoved) {
        if ($comfyTouched -and !(Get-ComfyRuntime).ready) { Assert-Idle -SkipComfy } else { Assert-Idle }
        if ($gatewayTouched) {
            Set-Override ([IO.File]::ReadAllBytes($oldOverride))
            Restart-Gateway $snapshotRecord.image
        }
        if ($nativeMoved) { Remove-ObserverFromComfy }
        if ($comfyTouched) { Restart-Comfy -Recovery }
    }
    throw $errorBeforeRollback
}
$harnessAndDBUnchanged = -not @(Compare-Object $criticalBefore @(Docker (@('inspect','--format','{{.Id}} {{.State.StartedAt}}') + $critical)) -CaseSensitive).Count
$minerUnchanged = $miner -ceq (MinerIdentity)
@{image=$candidate.id; backup=$backup; miner_unchanged=$minerUnchanged; existing_services_unchanged=$harnessAndDBUnchanged; telemetry_route_verified=$true} |
    ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $backup 'stage-progress-deployment.json') -Encoding utf8NoBOM
"Gateway healthy on $($candidate.id); telemetry reachable through its actual ComfyUI upstream; miner unchanged=$minerUnchanged; Harness and DB unchanged=$harnessAndDBUnchanged."
