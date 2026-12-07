param(
    [Parameter(Mandatory)][ValidatePattern('^sha256:[0-9a-f]{64}$')][string]$CandidateImage,
    [switch]$CheckOnly,
    [ValidatePattern('^sha256:[0-9a-f]{64}$')][string]$BaselineImage = 'sha256:5a10ab8cd8c50e69036c0b399d96f906c9c7d40fcb768c7da89d8b6d176fc1ba',
    [ValidatePattern('^[a-z0-9-]+$')][string]$ReleaseName = 'realix-design',
    [ValidatePattern('^verify-[a-z0-9-]+\.ps1$')][string]$Verifier = 'verify-realix-design-release.ps1',
    [hashtable]$EnvironmentPatch
)
$ErrorActionPreference = 'Stop'
$baseline = $BaselineImage
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$repo = Split-Path $PSScriptRoot -Parent
$date = (Get-Date -Format yyyyMMdd-HHmmssfff)
$backup = Join-Path $root "backups/gateway-$ReleaseName-$date"
$verifyPath = Join-Path $PSScriptRoot $Verifier
if (!(Test-Path -LiteralPath $verifyPath -PathType Leaf)) { throw 'Release verification script not found.' }
$idleCheck = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw

function Docker([string[]]$arguments) {
    $output = & docker.exe @arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
    return ($output -join "`n")
}
function AssertIdle {
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$idleCheck)
    $usersCheck = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();process.exit((await r.json()).running===0?0:2)}).catch(()=>process.exit(1))'
    $null = Docker @('exec','ai-gateway-harness-users','node','-e',$usersCheck)
    $ultraCheck = 'import sqlite3; db=sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True); print(db.execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
    if ((Docker @('exec','ai-gateway-harness-ultra','python3','-B','-c',$ultraCheck)).Trim() -ne '0') {
        throw 'Harness Ultra has an active job.'
    }
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state IN ('queued','preparing','caching','running','installing'));"
    if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-XqAt','-v','ON_ERROR_STOP=1','-c',$sql)).Trim() -ne '0') {
        throw 'Gateway has active jobs, leases, or admission permits.'
    }
    $queue = Invoke-RestMethod -Uri 'http://127.0.0.1:8188/queue' -TimeoutSec 6
    if (!$queue.PSObject.Properties['queue_running'] -or !$queue.PSObject.Properties['queue_pending'] -or
        $queue.queue_running.Count -ne 0 -or $queue.queue_pending.Count -ne 0) { throw 'ComfyUI is not confirmed idle.' }
    $training = Invoke-RestMethod -Uri 'http://127.0.0.1:8095/v1/activity' -Headers @{Authorization="Bearer $trainingToken"} -TimeoutSec 6
    if ($training.protocol_version -ne 1 -or $training.state -ne 'idle' -or $training.active_jobs -ne 0 -or
        $training.pending_submissions -ne 0 -or $training.unconfirmed_jobs -ne 0 -or $training.storage_cleanup_active) {
        throw 'Native training agent is not confirmed idle.'
    }
}
function WriteOverride([string]$document) {
    $temp = "$file.$ReleaseName-$date.tmp"
    $prior = Join-Path $backup ("replaced-" + [Guid]::NewGuid().ToString('N') + '.json')
    [IO.File]::WriteAllText($temp, $document, [Text.UTF8Encoding]::new($false))
    [IO.File]::Replace($temp, $file, $prior)
}
function StartGateway([bool]$recreate) {
    $arguments = @('compose','--project-directory',$root,'up','-d','--no-deps','--no-build','--pull','never')
    if ($recreate) { $arguments += '--force-recreate' }
    $null = Docker ($arguments + 'app')
}
function WaitGateway([string]$image) {
    $until = [DateTime]::UtcNow.AddSeconds(115)
    do {
        $state = (Docker @('inspect','--format','{{.Image}}|{{.State.Health.Status}}','ai-access-gateway')).Trim()
        if ($state -eq "$image|healthy") {
            try {
                if ((Invoke-WebRequest 'http://127.0.0.1:8090/healthz' -TimeoutSec 3).StatusCode -eq 200) { return }
            } catch {}
        }
        Start-Sleep -Seconds 2
    } while ([DateTime]::UtcNow -lt $until)
    throw 'Gateway did not become healthy on its expected image.'
}

$oldInspect = @(Docker @('inspect','ai-access-gateway') | ConvertFrom-Json)[0]
if ($oldInspect.Image -ne $baseline -or $oldInspect.Config.Labels.'com.docker.compose.service' -ne 'app' -or
    $oldInspect.Config.Labels.'com.docker.compose.project' -ne 'ai-access-gateway') { throw 'Production baseline identity changed.' }
$trainingEnv = $oldInspect.Config.Env | Where-Object { $_ -like 'LORA_TRAINING_AGENT_TOKEN=*' } | Select-Object -First 1
if (!$trainingEnv) { throw 'Native training activity probe is not configured.' }
$trainingToken = $trainingEnv.Substring($trainingEnv.IndexOf('=')+1)
$original = [IO.File]::ReadAllText($file)
$config = $original | ConvertFrom-Json -AsHashtable -Depth 100
if ($config.services.app.image -ne $baseline) { throw 'Compose pins differ from the tested release.' }
if ($CandidateImage -eq $baseline) {
    if (!$EnvironmentPatch.Count) { throw 'A configuration-only release requires a nonempty environment patch.' }
} else {
    $baseImage = @(Docker @('image','inspect',$baseline) | ConvertFrom-Json -AsHashtable)[0]
    $candidate = @(Docker @('image','inspect',$CandidateImage) | ConvertFrom-Json -AsHashtable)[0]
    $layers = $baseImage.RootFS.Layers
    if ($candidate.Id -ne $CandidateImage -or $candidate.RootFS.Layers.Count -ne ($layers.Count + 1) -or
        (($layers -join '|') -ne ($candidate.RootFS.Layers[0..($layers.Count-1)] -join '|')) -or
        (($candidate.Config | ConvertTo-Json -Depth 30 -Compress) -ne ($baseImage.Config | ConvertTo-Json -Depth 30 -Compress))) {
        throw 'Candidate does not match the installed runtime plus one binary layer.'
    }
}
if ($EnvironmentPatch.Count) {
    if ($config.services.app.environment -isnot [System.Collections.IDictionary]) { throw 'Expected Gateway environment mapping.' }
    foreach ($key in $EnvironmentPatch.Keys) {
        if ($key -notmatch '^[A-Z][A-Z0-9_]+$' -or $EnvironmentPatch[$key] -isnot [string]) { throw 'Invalid Gateway environment patch.' }
        $config.services.app.environment[$key] = $EnvironmentPatch[$key]
    }
}
$config.services.app.image = $CandidateImage
$next = $config | ConvertTo-Json -Depth 100
AssertIdle
if ([IO.File]::ReadAllText($file) -cne $original) { throw 'Compose configuration changed during preflight.' }
if ($CheckOnly) {
    Write-Output 'Candidate runtime, pins and idle checks passed. No changes applied.'
    return
}
New-Item -ItemType Directory -Path $backup | Out-Null
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
Write-Output 'All work queues are idle; restarting only Gateway.'
$changed = $false
try {
    $null = Docker @('compose','--project-directory',$root,'stop','app')
    AssertIdle
    if ([IO.File]::ReadAllText($file) -cne $original) { throw 'Compose configuration changed during the stop fence.' }
    WriteOverride $next
    $changed = $true
    StartGateway $true
    WaitGateway $CandidateImage
    & $verifyPath
    Write-Output "Gateway active and verified: $CandidateImage"
    Write-Output "Rollback configuration: $backup"
} catch {
    $failure = $_
    if ($changed) {
        WriteOverride $original
        StartGateway $true
    } else {
        StartGateway $false
    }
    WaitGateway $baseline
    throw "Baseline restored: $($failure.Exception.Message)"
}
