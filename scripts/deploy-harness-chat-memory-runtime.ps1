param(
    [Parameter(Mandatory)][ValidatePattern('^sha256:[0-9a-f]{64}$')][string]$AdminImage,
    [Parameter(Mandatory)][ValidatePattern('^sha256:[0-9a-f]{64}$')][string]$UsersImage,
    [ValidatePattern('^sha256:[0-9a-f]{64}$')][string]$PreviousAdminImage = 'sha256:87180b8d976016213ad0263d33779d977f615dd22357789177bf7f503822836c',
    [ValidatePattern('^sha256:[0-9a-f]{64}$')][string]$PreviousUsersImage = 'sha256:7b94abfbad604a6be62baf4f9ce1e1b457dfa67f0f465617581a76e8c712a290'
)
$ErrorActionPreference = 'Stop'
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$base = [ordered]@{
    harness=$PreviousAdminImage
    'harness-users'=$PreviousUsersImage
}
$next = @{harness=$AdminImage;'harness-users'=$UsersImage}
$containers = @{harness='ai-gateway-harness';'harness-users'='ai-gateway-harness-users'}
$idle = Get-Content -Raw -LiteralPath (Join-Path $PSScriptRoot '../integrations/harness/tools/idle-check.mjs')
function Docker([string[]]$arguments) {
    $out = & docker.exe @arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
    return ($out -join "`n")
}
function AssertIdle {
    $null = Docker @('exec',$containers.harness,'node','--input-type=module','-e',$idle)
    $probe = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");process.exit((await r.json()).running===0?0:2)}).catch(()=>process.exit(1))'
    $null = Docker @('exec',$containers.'harness-users','node','-e',$probe)
    $sql = "SELECT (SELECT count(*) FROM gpu_executor_permits WHERE state IN ('reserved','running')) + (SELECT count(*) FROM quick_generation_mining_leases);"
    if ((Docker @('exec','ai-gateway-postgres','sh','-c',('psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At -c "' + $sql + '"'))).Trim() -ne '0') {
        throw 'GPU admission or mining lease is active.'
    }
}
function Apply {
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--no-build','--pull','never','harness','harness-users')
}
function Healthy {
    $deadline = (Get-Date).AddSeconds(90)
    do {
        $states = (Docker @('inspect','--format','{{.Name}} {{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"
        if ($states.Count -eq 2 -and @($states | Where-Object { $_ -match ' healthy$' }).Count -eq 2) { return }
        Start-Sleep -Seconds 2
    } while ((Get-Date) -lt $deadline)
    throw 'Harness did not become healthy.'
}

$original = [IO.File]::ReadAllText($file)
$config = $original | ConvertFrom-Json -Depth 100
if ($config.services.app.environment.HARNESS_MODEL_UPSTREAM -ne 'http://host.docker.internal:8197') {
    throw 'The verified upstream repair is missing.'
}
$updated = $original
foreach ($service in $base.Keys) {
    if ($config.services.$service.image -ne $base[$service] -or
        (Docker @('inspect',$containers[$service],'--format','{{.Image}}')).Trim() -ne $base[$service] -or
        (Docker @('image','inspect',$next[$service],'--format','{{.Id}}')).Trim() -ne $next[$service]) {
        throw "Tested baseline or candidate changed for $service."
    }
    $anchor = '"' + $base[$service] + '"'
    if ([regex]::Matches($updated,[regex]::Escape($anchor)).Count -ne 1) { throw "Ambiguous image reference: $service." }
    $updated = $updated.Replace($anchor,('"' + $next[$service] + '"'))
}
AssertIdle
$backup = Join-Path $root ('backups/chat-memory-runtime-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
$saved = Join-Path $backup 'docker-compose.override.yml'
Copy-Item -LiteralPath $file -Destination $saved
$applied = $false
try {
    [IO.File]::WriteAllText($file,$updated,[Text.UTF8Encoding]::new($false))
    $resolved = (Docker @('compose','--project-directory',$root,'config','--format','json')) | ConvertFrom-Json -Depth 100
    foreach ($service in $base.Keys) {
        if ($resolved.services.$service.image -ne $next[$service]) { throw "Unexpected resolved image for $service." }
    }
    AssertIdle
    $applied = $true
    Apply
    Healthy
    foreach ($service in $base.Keys) {
        if ((Docker @('inspect',$containers[$service],'--format','{{.Image}}')).Trim() -ne $next[$service]) {
            throw "Wrong deployed image for $service."
        }
    }
    "Chat memory deployed to both Harness services. Backup: $saved"
} catch {
    Copy-Item -LiteralPath $saved -Destination $file -Force
    if ($applied) { Apply; Healthy }
    throw
}
