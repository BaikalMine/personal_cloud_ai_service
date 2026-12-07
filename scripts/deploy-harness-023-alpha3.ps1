[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$AdminImage,
    [Parameter(Mandatory)][string]$UsersImage,
    [Parameter(Mandatory)][string]$BackupSha256,
    [switch]$Execute
)

$ErrorActionPreference = 'Stop'
$base = 'C:/ai-access-gateway'
$override = Join-Path $base 'docker-compose.override.yml'
$compose = @('compose','--project-directory',$base,'-p','ai-access-gateway')
$previous = [ordered]@{
    harness = 'sha256:3748402f08e5159076b0ba0e40773cf3c5f5ab4aa1e5d2a2892011803281314d'
    'harness-users' = 'sha256:4835014fb14ae29da0a29a312423dfe191cc9c786e4066c0417d21ebf688140e'
}
$next = @{harness=$AdminImage; 'harness-users'=$UsersImage}
$roles = @($previous.Keys)
$protected = @('ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention','ai-gateway-harness-egress')
$backup = Join-Path $base 'backups/harness-db-before-alpha3-20261201-134226'
$archive = Join-Path $backup 'harness-db.tar.gz'
$integration = (Resolve-Path (Join-Path $PSScriptRoot '../integrations/harness')).Path

function Docker([string[]]$argsList, [switch]$ReportFailure) {
    $result = & docker.exe @argsList
    if ($LASTEXITCODE) {
        $detail = if ($ReportFailure) { ': ' + ($result -join ' ') } else { '' }
        throw "Docker $($argsList[0]) failed ($LASTEXITCODE)$detail"
    }
    ($result -join "`n").Trim()
}

function Assert-Idle {
    $admin = Get-Content -Raw (Join-Path $integration 'tools/idle-check.mjs')
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$admin)
    $users = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok||(await r.json()).running!==0)process.exit(1)}).catch(()=>process.exit(1))'
    $null = Docker @('exec','ai-gateway-harness-users','node','-e',$users)
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));"
    if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)) -ne '0') {throw 'GPU jobs active'}
    $check = 'import sqlite3;print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
    if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$check)) -ne '0') {throw 'Image jobs active'}
}

function Mounts([string]$role) {
    $volumes = @(Docker @('inspect','--format','{{json .Mounts}}',"ai-gateway-$role") | ConvertFrom-Json | Sort-Object Destination)
    ConvertTo-Json -InputObject $volumes -Depth 10 -Compress
}

function Wait-Ready($images,[string]$version) {
    $until = [datetime]::UtcNow.AddMinutes(3)
    foreach ($role in $roles) {
        $container = "ai-gateway-$role"
        while ((Docker @('inspect','--format','{{.State.Health.Status}}',$container)) -ne 'healthy') {
            if ([datetime]::UtcNow -gt $until) {throw "Unhealthy: $role"}
            Start-Sleep 2
        }
        if ((Docker @('inspect','--format','{{.Image}}',$container)) -cne $images[$role]) {throw "Unexpected image: $role"}
        if ((Docker @('exec',$container,'node','-p','require("/opt/harness/node_modules/@deepseek-ai/dsh/package.json").version')) -cne $version) {throw "Unexpected package version: $role"}
        if ((Mounts $role) -cne $mounts[$role]) {throw "Mount inventory changed: $role"}
    }
}

function Public-Status {
    $ps = @('--disable','--noproxy','*','--silent','--show-error','--connect-timeout','6','--max-time','15','-o','NUL','-w','%{http_code}')
    $responses = foreach ($route in '/', '/harness/') {
        $status = & curl.exe @ps "https://ai.neurodock.ru$route"
        if ($LASTEXITCODE -or $status -notmatch '^[234]\d\d$' -or $status -in '404','410','429') {throw "Unexpected public status $route $status"}
        "$route=$status"
    }
    $responses -join ', '
}

function Replace-Pins([byte[]]$bytes,[string]$expectedSha) {
    if ((Get-FileHash -LiteralPath $override).Hash -cne $expectedSha) {throw 'Compose override changed concurrently'}
    $temp = Join-Path $base ('.harness-pins-' + [guid]::NewGuid().ToString('N') + '.tmp')
    $stream = [IO.File]::Open($temp,[IO.FileMode]::CreateNew)
    try { $stream.Write($bytes,0,$bytes.Length); $stream.Flush($true) } finally { $stream.Dispose() }
    try {
        Set-Acl -LiteralPath $temp -AclObject (Get-Acl -LiteralPath $override)
        [IO.File]::Replace($temp,$override,[NullString]::Value)
    } finally {
        if ([IO.File]::Exists($temp)) {[IO.File]::Delete($temp)}
    }
}

if ($BackupSha256 -notmatch '^[0-9a-f]{64}$') {throw 'Invalid verified backup SHA-256'}
foreach ($path in $base,(Split-Path $backup),$backup,$archive,$override) {
    if ((Get-Item -LiteralPath $path -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) {throw 'Unexpected link in deploy or backup path'}
}
if ((Get-FileHash -LiteralPath $archive).Hash -ine $BackupSha256) {throw 'Verified database backup SHA-256 mismatch'}
$encoding = [Text.UTF8Encoding]::new($false,$true)
$before = [IO.File]::ReadAllBytes($override)
$beforeSha = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($before))
$newText = $encoding.GetString($before)
$config = $newText | ConvertFrom-Json -AsHashtable
$mounts = @{}
foreach ($role in $roles) {
    if ($config.services[$role].image -cne $previous[$role] -or (Docker @('inspect','--format','{{.Image}}',"ai-gateway-$role")) -cne $previous[$role]) {throw "Baseline changed: $role"}
    if ($next[$role] -notmatch '^sha256:[0-9a-f]{64}$' -or (Docker @('image','inspect','--format','{{.Id}}',$next[$role])) -cne $next[$role]) {throw "Invalid local candidate: $role"}
    $mounts[$role] = Mounts $role
    $data = @($mounts[$role] | ConvertFrom-Json | Where-Object Destination -eq '/data')
    if ($data.Count -ne 1 -or $data[0].Type -cne 'volume' -or $data[0].Name -cne "ai-access-gateway_${role}-data") {throw "Unexpected data mount: $role"}
    if ([regex]::Matches($newText,[regex]::Escape($previous[$role])).Count -ne 1) {throw "Ambiguous image pin: $role"}
    $newText = $newText.Replace($previous[$role],$next[$role])
}
$after = $encoding.GetBytes($newText)
$afterSha = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($after))
$inspect = @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protected
$protectedBefore = Docker $inspect
$publicBefore = Public-Status
$null = Docker ($compose + @('config','-q'))
Assert-Idle
if (!$Execute) {"Preflight passed: $publicBefore. No service changes."; return}

$stopped = $false
$changed = $false
try {
    Assert-Idle
    $stopped = $true
    $null = Docker ($compose + @('stop','-t','60') + $roles)
    $proof = Docker @('run','--rm','--pull','never','--network','none','--read-only','--user','0:0',
        '--tmpfs','/tmp:rw,nosuid,nodev,size=2g',
        '--mount','type=volume,source=ai-access-gateway_harness-data,target=/admin,readonly,volume-nocopy',
        '--mount','type=volume,source=ai-access-gateway_harness-users-data,target=/users,readonly,volume-nocopy',
        '--mount',"type=bind,source=$backup,target=/backup",
        '--mount',"type=bind,source=$integration/tools/backup-db-only.py,target=/backup-db-only.py,readonly",
        '--entrypoint','python3',$previous.harness,'/backup-db-only.py','--replace-verified',$BackupSha256.ToLowerInvariant()) -ReportFailure
    $proof
    Replace-Pins $after $beforeSha
    $changed = $true
    $null = Docker ($compose + @('config','-q'))
    $null = Docker ($compose + @('up','-d','--no-deps','--pull','never') + $roles)
    Wait-Ready $next '0.2.3-alpha.3'
    if ((Docker $inspect) -cne $protectedBefore) {throw 'Protected container unexpectedly changed'}
    if ((Public-Status) -cne $publicBefore) {throw 'Public availability changed after upgrade'}
    'Both Harness services are healthy on 0.2.3-alpha.3. Public: ' + $publicBefore
} catch {
    $failure = $_
    if ($changed) {Replace-Pins $before $afterSha}
    if ($stopped) {
        $null = Docker ($compose + @('up','-d','--no-deps','--pull','never') + $roles)
        Wait-Ready $previous '0.2.2-rc.4'
        'Restored healthy rc.4 services with the original config; no database restore performed.'
    }
    throw $failure
}
