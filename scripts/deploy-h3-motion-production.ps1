param([Parameter(Mandatory)][string]$Snapshot,[switch]$Rollback,[switch]$Compatibility,[switch]$VideoRTX)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$override = Join-Path $root 'docker-compose.override.yml'
$work = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
if ($VideoRTX -and $Compatibility) { throw 'Select one release.' }
$releaseName = if ($VideoRTX) { 'production-release-video-rtx-r2' } elseif ($Compatibility) { 'production-release-compat' } else { 'production-release-r3' }
$receiptPrefix = if ($VideoRTX -or $Compatibility) { $releaseName } else { 'production-release' }
$release = Get-Content -Raw -LiteralPath (Join-Path $work "$releaseName/release.json") | ConvertFrom-Json
$backup = (Resolve-Path -LiteralPath $Snapshot).Path
$backupRoot = (Resolve-Path -LiteralPath (Join-Path $root 'backups')).Path.TrimEnd('\') + '\'
if (!$backup.StartsWith($backupRoot,[StringComparison]::OrdinalIgnoreCase)) { throw 'Snapshot is outside the production backup directory.' }
$manifest = Get-Content -Raw -LiteralPath (Join-Path $backup 'snapshot.json') | ConvertFrom-Json -AsHashtable
if ($manifest.image -cne $release.previous_id -or $manifest.image -notmatch '^sha256:[a-f0-9]{64}$' -or $release.id -notmatch '^sha256:[a-f0-9]{64}$') { throw 'Unpinned Gateway image.' }
$oldOverride = Join-Path $backup 'docker-compose.override.yml'

function Docker([string[]]$arguments) {
    $output = & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
    return $output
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
    if ((Docker @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$sql)).Trim() -ne '0') { throw 'Active Gateway work.' }
    $comfy = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 5
    if ($comfy.queue_running.Count -or $comfy.queue_pending.Count) { throw 'Active ComfyUI work.' }
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
    $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
    $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
}
function Set-Override([byte[]]$bytes) {
    $temp = Join-Path $root ('h3-compose-' + [Guid]::NewGuid().ToString('N') + '.tmp')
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
    $deadline = [DateTimeOffset]::UtcNow.AddSeconds(110)
    do {
        $state = Docker @('inspect','--format','{{.Image}} {{.State.Health.Status}}','ai-access-gateway')
        if ($state -ceq "$image healthy") {
            $response = Invoke-WebRequest 'http://127.0.0.1:8090/healthz' -TimeoutSec 4 -SkipHttpErrorCheck
            if ($response.StatusCode -eq 200) { return }
        }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $deadline)
    throw 'Gateway did not become healthy on the expected image.'
}

function Assert-VideoRTXAssets {
    $client = @{
        'generate.js' = 'video_interpolation_engine'
        'generation-video.js' = '4_700_000'
        'generation-studio.js' = 'get sourceSize()'
    }
    foreach ($file in $client.Keys) {
        $r = Invoke-WebRequest "http://127.0.0.1:8090/static/$file" -TimeoutSec 5
        $body = if ($r.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($r.Content) } else { [string]$r.Content }
        if ($r.StatusCode -ne 200 -or !$body.Contains($client[$file])) { throw "Production asset $file is missing the expected release content." }
    }
}

if ((Get-FileHash -LiteralPath $oldOverride).Hash -ine $manifest.sha256.'docker-compose.override.yml') { throw 'Rollback configuration checksum mismatch.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$manifest.image)).Trim() -cne $manifest.image) { throw 'Rollback image is unavailable locally.' }
$before = (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim()
$oldBytes = [IO.File]::ReadAllBytes($oldOverride)
if ($Rollback) {
    if ($before -cne $release.id) { throw 'Current image is not the expected H3 release.' }
    Assert-Idle
    Set-Override $oldBytes
    Restart-Gateway $manifest.image
    "Rolled back to $($manifest.image) without modifying PostgreSQL."
    return
}
$expected = $manifest.image
if ($Compatibility) {
    $previous = Get-Content -Raw -LiteralPath (Join-Path $work 'production-release-r3/release.json') | ConvertFrom-Json
    $expected = $previous.id
    $original = [Text.Encoding]::UTF8.GetString($oldBytes) | ConvertFrom-Json -AsHashtable
    $original.services.app.image = $expected
    $actual = Get-Content -Raw -LiteralPath $override | ConvertFrom-Json -AsHashtable
    if (($actual | ConvertTo-Json -Depth 100 -Compress) -cne ($original | ConvertTo-Json -Depth 100 -Compress)) { throw 'The production override changed beyond the previous H3 release.' }
}
if ($before -cne $expected) { throw 'Production Gateway changed since release preparation.' }
$configNames = if ($Compatibility) { @('.env','docker-compose.yml') } else { @('.env','docker-compose.yml','docker-compose.override.yml') }
foreach ($name in $configNames) {
    if ((Get-FileHash -LiteralPath (Join-Path $root $name)).Hash -ine $manifest.sha256[$name]) { throw "Production configuration changed: $name." }
}
$schema = Get-Content -Raw -LiteralPath (Join-Path $work "$receiptPrefix-schema.result.json") | ConvertFrom-Json
$preflight = Get-Content -Raw -LiteralPath (Join-Path $work "$receiptPrefix-preflight.result.json") | ConvertFrom-Json
$expectedCases = if ($VideoRTX) { 11 } else { 4 }
if (!$schema.identical -or !$preflight.workspaces_isolated -or $preflight.cases.Count -ne $expectedCases -or $preflight.gpu_jobs -ne 0 -or $schema.binary_sha256 -cne $release.binary_sha256 -or $preflight.binary_sha256 -cne $release.binary_sha256 -or ($VideoRTX -and !$release.linux_tests)) { throw 'Missing successful receipts for this exact binary.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$release.image)).Trim() -cne $release.id) { throw 'Candidate image changed.' }
$cfg = Get-Content -Raw -LiteralPath $override | ConvertFrom-Json -AsHashtable
if ($cfg.services.app.image -cne $expected) { throw 'Gateway override changed.' }
$cfg.services.app.image = $release.id
$next = [Text.UTF8Encoding]::new($false).GetBytes(($cfg | ConvertTo-Json -Depth 100))
Assert-Idle
$minerBefore = if ($VideoRTX) { @(Get-Process -Name 'SRBMiner-MULTI' -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id):$($_.StartTime.ToFileTimeUtc())" }) }
Set-Override $next
try {
    Restart-Gateway $release.id
    if ($VideoRTX) { Assert-VideoRTXAssets }
} catch {
    $failure = $_
    Set-Override $oldBytes
    Restart-Gateway $manifest.image
    throw $failure
}
"Production Gateway healthy on $($release.id). Only the app container was recreated."
if ($VideoRTX) {
    $minerAfter = @(Get-Process -Name 'SRBMiner-MULTI' -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id):$($_.StartTime.ToFileTimeUtc())" })
    $sameMiner = ($minerBefore -join ',') -ceq ($minerAfter -join ',')
    "Miner process unchanged: $sameMiner (before=$(@($minerBefore).Count), after=$($minerAfter.Count))."
}
