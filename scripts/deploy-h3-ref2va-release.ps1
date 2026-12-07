param([string]$RollbackSnapshot, [switch]$VideoSpoolFix, [switch]$VideoTailFix, [switch]$PhotoMotion, [switch]$BFSVideo, [switch]$BFSSizeProfiles)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$qa = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
if (@($VideoSpoolFix,$VideoTailFix,$PhotoMotion,$BFSVideo,$BFSSizeProfiles).Where({$_}).Count -gt 1) { throw 'Select exactly one release.' }
$videoFix = $VideoSpoolFix -or $VideoTailFix
$releaseName = if ($VideoTailFix) { 'assistant-video-tail-qa-r1' } elseif ($VideoSpoolFix) { 'assistant-video-spool-qa-r1' } else { 'production-release-h3-ref2va-geometry-r2' }
$backupLabel = if ($BFSSizeProfiles) { 'bfs-size' } elseif ($BFSVideo) { 'bfs-video' } elseif ($PhotoMotion) { 'minimax-photo-motion' } elseif ($VideoTailFix) { 'assistant-video-tail' } elseif ($VideoSpoolFix) { 'assistant-video-spool' } else { 'h3-ref2va' }
$release = if ($BFSSizeProfiles) { Join-Path $repo 'artifacts/bfs-size-release-20261128-r1' }
    elseif ($BFSVideo) { Join-Path $repo 'artifacts/bfs-video-release-20261126-r1' }
    elseif ($PhotoMotion) { Join-Path $repo 'artifacts/photo-motion-release-20261126-r1' }
    else { Join-Path $qa $releaseName }
$override = Join-Path $root 'docker-compose.override.yml'
$candidate = Get-Content -LiteralPath (Join-Path $release 'release.json') -Raw | ConvertFrom-Json -AsHashtable
$backupRoot = (Resolve-Path -LiteralPath (Join-Path $root 'backups')).Path.TrimEnd('\') + '\'

function Docker([string[]]$arguments) {
    $result = & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
    return $result
}

function Assert-Idle {
    $sql = @'
SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))
     + (SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')
     + (SELECT count(*) FROM quick_generation_mining_leases)
     + (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))
     + (SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))
     + (SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))
     + (SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));
'@
    $count = Docker @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$sql)
    if ($count.Trim() -ne '0') { throw "Gateway jobs or reservations are active ($($count.Trim())); not restarting." }
    $queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 5
    if ($queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'ComfyUI has active work; not restarting the Gateway.' }
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw))
    $users = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
    $null = Docker @('exec','ai-gateway-harness-users','node','-e',$users)
}

function Set-Override([byte[]]$bytes) {
    $temp = Join-Path $root ('h3-ref2va-' + [guid]::NewGuid().ToString('N') + '.tmp')
    try {
        [IO.File]::WriteAllBytes($temp,$bytes)
        [IO.File]::Replace($temp,$override,[NullString]::Value)
    } finally {
        if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
    }
}

function Restart-Gateway([string]$id) {
    $null = Docker @('compose','--project-directory',$root,'config','-q')
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--no-build','--pull','never','app')
    $until = [DateTimeOffset]::UtcNow.AddSeconds(110)
    do {
        if ((Docker @('inspect','--format','{{.Image}} {{.State.Health.Status}}','ai-access-gateway')) -ceq "$id healthy") {
            try {
                if ((Invoke-WebRequest 'http://127.0.0.1:8090/healthz' -TimeoutSec 4).StatusCode -eq 200) { return }
            } catch {}
        }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $until)
    throw 'Gateway did not become healthy on the expected image.'
}

function MinerIdentity {
    @(Get-Process -Name 'SRBMiner-MULTI' -ErrorAction SilentlyContinue | Sort-Object Id | ForEach-Object { "$($_.Id):$($_.StartTime.ToFileTimeUtc())" }) -join ','
}
function ComfyIdentity {
    @(Get-NetTCPConnection -LocalPort 8188 -State Listen | Select-Object -ExpandProperty OwningProcess -Unique | Sort-Object |
        ForEach-Object { $p = Get-Process -Id $_; "$($p.Id):$($p.StartTime.ToFileTimeUtc())" }) -join ','
}

function Confirm-BFSWeights {
    $limit = [DateTimeOffset]::UtcNow.AddSeconds(25)
    do {
        $info = Invoke-RestMethod 'http://127.0.0.1:8188/object_info/LoraLoaderModelOnly' -NoProxy -TimeoutSec 5
        $choices = @($info.LoraLoaderModelOnly.input.required.lora_name[0] | ForEach-Object { ($_ -replace '/', '\') })
        if (@($bfsNames | Where-Object { $choices -cnotcontains "BFS\$_" }).Count -eq 0) { return }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $limit)
    throw 'ComfyUI did not discover the pinned BFS video LoRAs.'
}

function Remove-BFSLinks([string[]]$names) {
    foreach ($name in $names) {
        if ($name -cnotin $bfsNames) { throw 'Unexpected BFS rollback filename.' }
        $path = Join-Path $bfsLoraDir $name
        if (Test-Path -LiteralPath $path) {
            if ((Get-FileHash -LiteralPath $path).Hash -ine $bfsPins[$name].sha256) { throw 'BFS weight changed after installation; not removing it.' }
            Remove-Item -LiteralPath $path
        }
    }
    if ((Test-Path -LiteralPath $bfsLoraDir) -and !@(Get-ChildItem -LiteralPath $bfsLoraDir -Force).Count) {
        Remove-Item -LiteralPath $bfsLoraDir
    }
}

if ($BFSVideo) {
    $bfsQA = Join-Path $repo 'artifacts/qa/private-backup/bfs-h3-video'
    $bfsLoraDir = Join-Path (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/models/loras').Path 'BFS'
    $bfsNames = @('minimax_h3_character_swap_v1.1_ref2va_fro.safetensors','minimax_h3_motion_transfer_v1.0_ref2va.safetensors','minimax_h3_dmd_ref2va_8step_turbo_pruned.safetensors')
    $bfsPins = @{}
    foreach ($pin in (Get-Content -LiteralPath (Join-Path $bfsQA 'weights.json') -Raw | ConvertFrom-Json)) {
        if ($pin.name -cnotin $bfsNames -or $pin.sha256 -notmatch '^[a-f0-9]{64}$' -or $bfsPins.ContainsKey($pin.name)) {
            throw 'Unexpected pinned BFS video asset.'
        }
        $bfsPins.Add($pin.name,$pin)
    }
    if ($bfsPins.Count -ne $bfsNames.Count) { throw 'Missing pinned BFS video assets.' }
    if (!$RollbackSnapshot) {
        if (Test-Path -LiteralPath $bfsLoraDir) { throw 'An existing BFS install was not modified.' }
        foreach ($name in $bfsNames) {
            $path = Join-Path (Join-Path $bfsQA 'weights') $name
            if ((Get-Item -LiteralPath $path).Length -ne $bfsPins[$name].bytes -or
                (Get-FileHash -LiteralPath $path).Hash -ine $bfsPins[$name].sha256) { throw "BFS video asset failed integrity verification: $name." }
        }
    }
}

$featureTest = if ($BFSSizeProfiles) { $candidate.bfs_size_profiles_only -eq $true -and $candidate.ui_unit -eq $true }
elseif ($BFSVideo) {
    if ($RollbackSnapshot) { $candidate.bfs_video_only -eq $true } else {
        $smoke = Get-Content -LiteralPath (Join-Path $release 'preflight.json') -Raw | ConvertFrom-Json
        $bfsRuns = Get-Content -LiteralPath (Join-Path $bfsQA 'h3-motion-preflight-56fa774356-gpu/gateway-gpu-receipt.json') -Raw | ConvertFrom-Json
        $ab = Get-Content -LiteralPath (Join-Path $bfsQA 'h3-motion-preflight-e65ee581da-gpu/gateway-gpu-receipt.json') -Raw | ConvertFrom-Json
        $tail = Get-Content -LiteralPath (Join-Path $bfsQA 'h3-motion-preflight-5cef67861c-gpu/gateway-gpu-receipt.json') -Raw | ConvertFrom-Json
        $candidate.bfs_video_only -and $smoke.ui_verified -and $smoke.real_comfy_schema -and $smoke.draft_preserves_bfs -and
            $smoke.binary_sha256 -ceq $candidate.binary_sha256 -and $smoke.gpu_jobs -eq 0 -and
            ($smoke.cases -join ',') -ceq 'legacy-no-bfs-fields,off-false,character-false,character-true,motion-false,motion-true' -and
            (@($bfsRuns.cases | Where-Object {$_.state -ceq 'completed' -and $_.frames -eq 528}).Count -eq 2) -and
            (@($ab.cases | Where-Object {$_.state -ceq 'completed' -and $_.frames -eq 528}).Count -eq 2) -and
            (@($tail.cases | Where-Object {$_.state -ceq 'completed' -and $_.frames -eq 240}).Count -eq 1) -and
            $bfsRuns.miner_restored -and $ab.miner_restored -and $tail.miner_restored
    }
} elseif ($PhotoMotion) {
    if ($RollbackSnapshot) { $candidate.photo_motion_schema -eq $true } else {
        $checks = Join-Path $release 'checks'
        $gpu = Get-Content -LiteralPath (Join-Path $checks 'gpu-result.json') -Raw | ConvertFrom-Json
        $preflight = Get-Content -LiteralPath (Join-Path $checks 'preflight.json') -Raw | ConvertFrom-Json
        $sameGraphs = -not @(foreach ($name in @('single.json','parts.json')) {
            if ((Get-FileHash -LiteralPath (Join-Path $checks $name)).Hash -ine $candidate.graphs[$name]) { $name }
        }).Count
        $candidate.photo_motion_schema -and $sameGraphs -and $gpu.miner_restored -and $preflight.gpu_jobs -eq 0 -and
            $preflight.binary_sha256 -ceq $candidate.binary_sha256 -and ($preflight.cases -join ',') -ceq 'false,true' -and
            (@($gpu.cases | Where-Object {$_.frames -eq 288} | ForEach-Object mode | Sort-Object) -join ',') -ceq 'parts,single' -and
            (Get-FileHash -LiteralPath (Join-Path $checks 'object-info.json')).Hash -ieq $candidate.schema_sha256
    }
} elseif ($VideoTailFix) { $candidate.video_tail_test -eq $true } elseif ($VideoSpoolFix) { $candidate.video_spool_test -eq $true } else {
    $candidate.live_schema_test -and (Get-FileHash -LiteralPath (Join-Path $qa 'h3-release-live-object-info.json')).Hash -ieq $candidate.schema_sha256
}
if (!$candidate.linux_tests -or !$featureTest -or $candidate.id -notmatch '^sha256:[a-f0-9]{64}$' -or
    (Docker @('image','inspect','--format','{{.Id}}',$candidate.image)).Trim() -cne $candidate.id -or
    (Docker @('image','inspect','--format','{{.Id}}',$candidate.previous_id)).Trim() -cne $candidate.previous_id -or
    (Get-FileHash -LiteralPath (Join-Path $release 'image/gateway')).Hash -ine $candidate.binary_sha256) { throw 'Invalid release receipt.' }
$current = (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim()

if ($RollbackSnapshot) {
    $backup = (Resolve-Path -LiteralPath $RollbackSnapshot).Path
    if (!$backup.StartsWith($backupRoot,[StringComparison]::OrdinalIgnoreCase)) { throw 'Unexpected rollback location.' }
    $record = Get-Content -LiteralPath (Join-Path $backup 'snapshot.json') -Raw | ConvertFrom-Json -AsHashtable
    $previousOverride = Join-Path $backup 'docker-compose.override.yml'
    if ($current -cne $candidate.id -or $record.previous_id -cne $candidate.previous_id -or $record.next_id -cne $candidate.id -or
        (Get-FileHash -LiteralPath $previousOverride).Hash -ine $record.previous_override -or
        (Get-FileHash -LiteralPath $override).Hash -ine $record.next_override) { throw 'Running release or configuration changed; manual inspection required.' }
    Assert-Idle
    Set-Override ([IO.File]::ReadAllBytes($previousOverride))
    Restart-Gateway $record.previous_id
    if ($BFSVideo) { Remove-BFSLinks $record.bfs_loras }
    "Rolled back to $($record.previous_id)."
    return
}

if ($current -cne $candidate.previous_id) { throw 'Production no longer matches the baseline.' }
Assert-Idle
$before = [IO.File]::ReadAllBytes($override)
$encoding = [Text.UTF8Encoding]::new($false,$true)
$original = $encoding.GetString($before)
$cfg = $original.TrimStart([char]0xFEFF) | ConvertFrom-Json -AsHashtable
if ($cfg.services.app.image -cne $current -or !$cfg.services.app.env_file.Count -or
    [regex]::Matches($original,[regex]::Escape($current)).Count -ne 1) { throw 'Unexpected production override.' }
$next = $encoding.GetBytes($original.Replace($current,$candidate.id))
$hash = { param([byte[]]$value) [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($value)) }
$backup = Join-Path $backupRoot ((Get-Date -Format 'yyyyMMdd-HHmmss-fff') + '-' + $backupLabel)
New-Item -ItemType Directory -Path $backup | Out-Null
$previousOverride = Join-Path $backup 'docker-compose.override.yml'
Copy-Item -LiteralPath $override -Destination $previousOverride
$record = @{previous_id=$current; next_id=$candidate.id; previous_override=(&$hash $before); next_override=(&$hash $next)}
if ($BFSVideo) { $record.bfs_loras = $bfsNames }
if ((Get-FileHash -LiteralPath $previousOverride).Hash -ine $record.previous_override) { throw 'Override changed while taking the snapshot.' }
$record | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $backup 'snapshot.json') -Encoding utf8NoBOM
$minerBefore = MinerIdentity
$comfyBefore = ComfyIdentity
if (!$comfyBefore) { throw 'Unable to identify the existing ComfyUI listener.' }
$tracked = @('ai-gateway-harness','ai-gateway-harness-users','ai-gateway-postgres')
$services = @('inspect','--format','{{.Id}} {{.State.StartedAt}}') + $tracked
$servicesBefore = @(Docker $services)
Assert-Idle
if ((Get-FileHash -LiteralPath $override).Hash -ine $record.previous_override -or
    (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $record.previous_id) { throw 'Production changed during the idle check.' }

$changed = $false
$installedBFS = @()
$createdBFS = $false
try {
    if ($BFSVideo) {
        if (Test-Path -LiteralPath $bfsLoraDir) { throw 'A concurrent BFS installation was not modified.' }
        $null = New-Item -ItemType Directory -Path $bfsLoraDir
        $createdBFS = $true
        foreach ($name in $bfsNames) {
            $path = Join-Path (Join-Path $bfsQA 'weights') $name
            $null = New-Item -ItemType HardLink -Path (Join-Path $bfsLoraDir $name) -Target $path
            $installedBFS += $name
        }
        Confirm-BFSWeights
        Assert-Idle
        if ((Get-FileHash -LiteralPath $override).Hash -ine $record.previous_override -or
            (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $record.previous_id) {
            throw 'Production changed while checking BFS weights.'
        }
    }
    Set-Override $next
    $changed = $true
    Restart-Gateway $candidate.id
    $asset = Invoke-WebRequest 'http://127.0.0.1:8090/static/generate.js' -TimeoutSec 8
    $body = if ($asset.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($asset.Content) } else { [string]$asset.Content }
    if (!$body.Contains('aiHubUsesGeometry') -or !$body.Contains('milliseconds_per_step') -or
        ($PhotoMotion -and !$body.Contains('video_photo_motion_parts')) -or
        ($BFSVideo -and (!$body.Contains('video_bfs_mode') -or !$body.Contains('video_bfs_turbo')))) { throw 'The Gateway is serving unexpected generation assets.' }
    if ($BFSSizeProfiles) {
        $static = Invoke-WebRequest 'http://127.0.0.1:8090/static/generation-video.js' -TimeoutSec 8
        $calculator = if ($static.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($static.Content) } else { [string]$static.Content }
        if (!$body.Contains('video_bfs_canvas') -or !$calculator.Contains('"bfs_native"') -or !$calculator.Contains('"bfs_planner"')) {
            throw 'Production is not serving the tested BFS calculator.'
        }
        if ((Invoke-WebRequest 'https://ai.neurodock.ru/login' -TimeoutSec 12).StatusCode -ne 200) {
            throw 'Public Gateway login failed the HTTPS smoke test.'
        }
    }
    $probe = @'
set +x
basic=$(printf '%s:%s' "$COMFYUI_UPSTREAM_USERNAME" "$COMFYUI_UPSTREAM_PASSWORD" | base64 | tr -d '\r\n')
test "$(wget -T 5 -q -O - --header "Authorization: Basic $basic" --header "X-AI-Gateway-Progress-Key: $COMFYUI_GENERATION_PROGRESS_TOKEN" "${COMFYUI_UPSTREAM%/}/ai-gateway/generation/progress?prompt_id=abcdef01")" = null
'@
    $null = Docker @('exec','ai-access-gateway','sh','-euc',$probe)
    if ($videoFix -or $PhotoMotion -or $BFSVideo -or $BFSSizeProfiles) {
        $runningBinary = (Docker @('exec','ai-access-gateway','sha256sum','/app/gateway')) -split '\s+' | Select-Object -First 1
        if ($runningBinary -ine $candidate.binary_sha256) { throw 'The running Gateway executable does not match the tested build.' }
        $null = Docker @('exec','ai-access-gateway','sh','-euc','case "$MEDIA_SPOOL_DIR" in /tmp|/tmp/*|"") exit 1;; esac; test -d "$MEDIA_SPOOL_DIR" && test -w "$MEDIA_SPOOL_DIR"')
    }
} catch {
    $failure = $_
    if ($changed) {
        Assert-Idle
        Set-Override ([IO.File]::ReadAllBytes($previousOverride))
        Restart-Gateway $record.previous_id
        'Previous Gateway image restored after the failed smoke check.'
    }
    if ($createdBFS) { Remove-BFSLinks $installedBFS }
    throw $failure
}

$result = @{
    image=$candidate.id; backup=$backup; telemetry=$true; miner_running_before=($minerBefore -ne '');
    miner_unchanged=($minerBefore -ceq (MinerIdentity)); comfy_unchanged=($comfyBefore -ceq (ComfyIdentity));
    harness_and_db_unchanged=(-not @(Compare-Object $servicesBefore @(Docker $services) -CaseSensitive).Count)
}
if ($videoFix) { $result.video_spool_verified = $true }
if ($BFSVideo) { $result.bfs_video_verified = $true }
if ($BFSSizeProfiles) { $result.bfs_size_profiles_verified = $true }
$result | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $backup 'deployment.json') -Encoding utf8NoBOM
$result | ConvertTo-Json -Compress
