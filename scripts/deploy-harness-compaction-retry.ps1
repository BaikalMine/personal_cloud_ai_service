[CmdletBinding(DefaultParameterSetName='Deploy')]
param(
    [Parameter(Mandatory, ParameterSetName='Deploy')][string]$AdminImage,
    [Parameter(Mandatory, ParameterSetName='Deploy')][string]$UsersImage,
    [Parameter(ParameterSetName='Deploy')][switch]$Execute,
    [Parameter(Mandatory, ParameterSetName='Rollback')][string]$RestoreFrom
)

$ErrorActionPreference = 'Stop'
$base = 'C:/ai-access-gateway'
$override = Join-Path $base 'docker-compose.override.yml'
$backupRoot = Join-Path $base 'backups'
$compose = @('compose','--project-directory',$base,'-p','ai-access-gateway')
$roles = @('harness','harness-users')
$before = @{
    harness = 'sha256:9243612cede6232049cc44cdcc52b4d0ac2e5c64b4a86656f6c151aac11cce56'
    'harness-users' = 'sha256:92fd19a26264d8aebddd13f5fb3d23fc59fc0c0661aad3c955b318b8ab7a6eb0'
}
$next = @{harness=$AdminImage; 'harness-users'=$UsersImage}
$utf8 = [Text.UTF8Encoding]::new($false,$true)
$qa = Join-Path $PSScriptRoot '../integrations/harness/tools/verify-023-alpha3-compaction-retry.mjs'

function Docker([string[]]$argv) {
    $result = & docker.exe @argv
    if ($LASTEXITCODE) { throw "Docker $($argv[0]) failed ($LASTEXITCODE)." }
    return ($result -join "`n").Trim()
}

function Sha([byte[]]$bytes) { [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($bytes)) }
function Check-Path([string]$path) {
    if ((Get-Item -LiteralPath $path -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Unexpected reparse point in deployment path.' }
}

function Replace-Pins([byte[]]$bytes,[string]$expectedSha) {
    if ((Get-FileHash -LiteralPath $override).Hash -cne $expectedSha) { throw 'Compose override changed concurrently; refusing to overwrite it.' }
    $temp = Join-Path $base ('.harness-compaction-' + [guid]::NewGuid().ToString('N') + '.tmp')
    try {
        [IO.File]::WriteAllBytes($temp,$bytes)
        Set-Acl -LiteralPath $temp -AclObject (Get-Acl -LiteralPath $override)
        [IO.File]::Replace($temp,$override,[NullString]::Value)
    } finally { if ([IO.File]::Exists($temp)) { [IO.File]::Delete($temp) } }
}

function Public-Status {
    foreach ($path in '/', '/harness/') {
        $status = & curl.exe --disable --noproxy '*' -sS --connect-timeout 6 --max-time 12 -o NUL -w '%{http_code}' "https://ai.neurodock.ru$path"
        if ($LASTEXITCODE -or $status -notmatch '^[23]\d\d$') { throw "Unexpected public status ${path}: $status" }
        "$path=$status"
    }
}

function Assert-Idle {
    # Read aggregate work state only; do not call the session inventory APIs.
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));"
    $active = Docker @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$sql)
    if ($active -ne '0') { throw "Gateway work or GPU reservations are active ($active). No restart." }
    $check = 'import sqlite3;print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
    if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$check)) -ne '0') { throw 'Harness image jobs are active. No restart.' }
}

function Live-Image([string]$role) { Docker @('inspect','--format','{{.Image}}',"ai-gateway-$role") }
function Mounts([string]$role) {
    $ordered = @(Docker @('inspect','--format','{{json .Mounts}}',"ai-gateway-$role") | ConvertFrom-Json | Sort-Object Destination)
    ConvertTo-Json -InputObject $ordered -Depth 10 -Compress
}
function Other-Services {
    $ids = (Docker @('ps','-aq','--filter','label=com.docker.compose.project=ai-access-gateway')) -split "`n"
    $rows = (Docker (@('inspect','--format','{{index .Config.Labels "com.docker.compose.service"}} {{.Id}} {{.State.StartedAt}}') + $ids)) -split "`n"
    @($rows | Where-Object { ($_ -split ' ')[0] -notin $roles } | Sort-Object) -join "`n"
}
function Check-Image([string]$id) {
    if ($id -notmatch '^sha256:[0-9a-f]{64}$' -or (Docker @('image','inspect','--format','{{.Id}}',$id)) -cne $id) { throw 'Expected a local immutable image ID.' }
}

function Start-Role([string]$role,[string]$id,[string]$mounts) {
    $elapsed = [Diagnostics.Stopwatch]::StartNew()
    $null = Docker ($compose + @('up','-d','--no-deps','--no-build','--pull','never','--timeout','45',$role))
    while ((Docker @('inspect','--format','{{.State.Health.Status}}',"ai-gateway-$role")) -ne 'healthy') {
        if ($elapsed.Elapsed.TotalSeconds -gt 120) { throw "Harness $role did not become healthy." }
        Start-Sleep 2
    }
    if ((Live-Image $role) -cne $id -or (Mounts $role) -cne $mounts) { throw "Unexpected image or mount inventory for $role." }
    return [math]::Round($elapsed.Elapsed.TotalSeconds,1)
}

function Smoke([string]$role) {
    $check = 'const fs=require("node:fs"),c=require("node:crypto");const p="/opt/harness/node_modules/@deepseek-ai/dsh-compaction-basic/lib/index.js";console.log(c.createHash("sha256").update(fs.readFileSync(p)).digest("hex"))'
    if ((Docker @('exec',"ai-gateway-$role",'node','-e',$check)) -cne 'dd7cce4d8af234fdd28fb8d3a19e2fa6056216d8c3362bc790f631e4f5a038ee') { throw "Unexpected compaction bundle for $role." }
    $out = Get-Content -Raw -LiteralPath $qa | & docker.exe exec -i -w /opt/harness "ai-gateway-$role" /usr/bin/env -i PATH=/usr/local/bin:/usr/bin:/bin TMPDIR=/tmp node --input-type=module - patched
    if ($LASTEXITCODE -or @($out).Count -ne 7) { throw "Synthetic chat smoke failed for $role." }
    return $out | ForEach-Object { $_ | ConvertFrom-Json }
}

foreach ($path in $base,$override,$backupRoot) { Check-Path $path }
$original = [IO.File]::ReadAllBytes($override)
$originalSha = Sha $original
$config = $utf8.GetString($original) | ConvertFrom-Json -AsHashtable
$mounts = @{}
foreach ($role in $roles) { $mounts[$role] = Mounts $role; Check-Image $before[$role] }

if ($PSCmdlet.ParameterSetName -eq 'Rollback') {
    $snapshot = (Resolve-Path -LiteralPath $RestoreFrom).Path
    if ((Split-Path -Parent $snapshot) -ine (Resolve-Path -LiteralPath $backupRoot).Path -or (Split-Path -Leaf $snapshot) -notmatch '^harness-compaction-retry-[0-9TZ-]+$') { throw 'Rollback snapshot is outside the release backup directory.' }
    $snapshotOverride = Join-Path $snapshot 'docker-compose.override.before.yml'
    $snapshotReceipt = Join-Path $snapshot 'rollout.json'
    foreach ($path in $snapshot,$snapshotOverride,$snapshotReceipt) { Check-Path $path }
    $plan = Get-Content -Raw -LiteralPath $snapshotReceipt | ConvertFrom-Json -AsHashtable
    $saved = [IO.File]::ReadAllBytes($snapshotOverride)
    $savedConfig = $utf8.GetString($saved) | ConvertFrom-Json -AsHashtable
    if ((Sha $saved) -cne $plan.beforeSha -or $originalSha -cne $plan.afterSha) { throw 'Snapshot or live config differs from this rollout.' }
    foreach ($role in $roles) {
        if ($savedConfig.services[$role].image -cne $before[$role] -or (Live-Image $role) -cne $plan.next[$role]) { throw "Unexpected rollback image state for $role." }
    }
    Assert-Idle
    Replace-Pins $saved $originalSha
    foreach ($role in $roles) { [pscustomobject]@{role=$role; rollbackSeconds=(Start-Role $role $before[$role] $mounts[$role])} }
    Public-Status
    return
}

$newText = $utf8.GetString($original)
foreach ($role in $roles) {
    Check-Image $next[$role]
    if ($config.services[$role].image -cne $before[$role] -or (Live-Image $role) -cne $before[$role] -or [regex]::Matches($newText,[regex]::Escape($before[$role])).Count -ne 1) { throw "Baseline changed: $role." }
    if ((Docker @('image','inspect','--format','{{json .Config}}',$next[$role])) -cne (Docker @('image','inspect','--format','{{json .Config}}',$before[$role]))) { throw "Runtime config changed: $role." }
    $newText = $newText.Replace($before[$role],$next[$role])
}
$newBytes = $utf8.GetBytes($newText)
$null = Docker ($compose + @('config','-q'))
$publicBefore = @(Public-Status)
$otherBefore = Other-Services
Assert-Idle
if (!$Execute) { 'Preflight passed; no production changes. ' + ($publicBefore -join ', '); return }

$stamp = [datetime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ')
$backup = Join-Path $backupRoot "harness-compaction-retry-$stamp"
$null = New-Item -Path $backup -ItemType Directory
$backupOverride = Join-Path $backup 'docker-compose.override.before.yml'
[IO.File]::WriteAllBytes($backupOverride,$original)
Set-Acl -LiteralPath $backupOverride -AclObject (Get-Acl -LiteralPath $override)
if ((Get-FileHash -LiteralPath $backupOverride).Hash -cne $originalSha) { throw 'Rollback snapshot verification failed.' }
$plan = [ordered]@{ state='planned'; beforeSha=$originalSha; afterSha=(Sha $newBytes); before=$before; next=$next; publicBefore=$publicBefore; roles=[ordered]@{} }
$receipt = Join-Path $backup 'rollout.json'
function Write-Receipt { [IO.File]::WriteAllText($receipt,($plan | ConvertTo-Json -Depth 10),$utf8) }
Write-Receipt
$changed = $false
$started = @()
try {
    Assert-Idle
    Replace-Pins $newBytes $originalSha
    $changed = $true
    $null = Docker ($compose + @('config','-q'))
    foreach ($role in $roles) {
        Assert-Idle
        $started += $role
        $seconds = Start-Role $role $next[$role] $mounts[$role]
        $plan.roles[$role] = [ordered]@{readySeconds=$seconds; synthetic=@(Smoke $role)}
    }
    $plan.publicAfter = @(Public-Status)
    if (($plan.publicAfter -join ',') -cne ($publicBefore -join ',')) { throw 'Public status changed after the rollout.' }
    if ((Other-Services) -cne $otherBefore) { throw 'Another project container changed during the rollout.' }
    $plan.state = 'deployed'
    Write-Receipt
    "Deployed; receipt: $receipt"
    Get-Content -Raw -LiteralPath $receipt
} catch {
    $failure = $_
    if ($changed) { Replace-Pins $original $plan.afterSha }
    foreach ($role in $started) { $null = Start-Role $role $before[$role] $mounts[$role] }
    $plan.state = 'reverted'
    Write-Receipt
    throw "Rollout stopped; original pins restored. Receipt: $receipt. $($failure.Exception.Message)"
}
